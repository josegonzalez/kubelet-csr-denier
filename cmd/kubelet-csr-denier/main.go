// Command kubelet-csr-denier denies kubelet serving CSRs that have been
// pending too long, so the kubelet files a new one right away.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/josegonzalez/kubelet-csr-denier/internal/config"
	"github.com/josegonzalez/kubelet-csr-denier/internal/denier"
)

// staleAfter is how many intervals may pass without a successful pass before
// /healthz reports unhealthy.
const staleAfter = 5

// Overridden in tests.
var (
	exit         = os.Exit
	newClientset = func(kubeconfig string) (kubernetes.Interface, error) {
		var (
			cfg *rest.Config
			err error
		)
		if kubeconfig == "" {
			cfg, err = rest.InClusterConfig()
		} else {
			cfg, err = clientcmd.BuildConfigFromFlags("", kubeconfig)
		}
		if err != nil {
			return nil, fmt.Errorf("building kube config: %w", err)
		}
		return kubernetes.NewForConfig(cfg)
	}
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr)
	stop()
	exit(code)
}

func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	cfg, err := config.Parse(args, getenv, stderr)
	if errors.Is(err, config.ErrHelp) {
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}

	logger := newLogger(stdout, cfg.LogFormat, cfg.LogLevel)

	client, err := newClientset(cfg.Kubeconfig)
	if err != nil {
		logger.Error("creating kubernetes client", "error", err)
		return 1
	}

	ln, err := net.Listen("tcp", cfg.ProbeAddr)
	if err != nil {
		logger.Error("listening for health probes", "error", err)
		return 1
	}

	d := &denier.Denier{
		Client:       client,
		MinAge:       cfg.MinAge,
		NodeSelector: cfg.NodeSelector,
		DryRun:       cfg.DryRun,
		Logger:       logger,
	}

	srv := &http.Server{
		Handler:           probeHandler(d.LastSuccess, time.Now, time.Now(), cfg.Interval*staleAfter),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() { _ = srv.Serve(ln) }()

	selector := ""
	if cfg.NodeSelector != nil {
		selector = cfg.NodeSelector.String()
	}
	logger.Info("starting",
		"interval", cfg.Interval.String(),
		"minAge", cfg.MinAge.String(),
		"nodeSelector", selector,
		"dryRun", cfg.DryRun,
		"probeAddr", ln.Addr().String(),
	)

	d.Run(ctx, cfg.Interval)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	logger.Info("stopped")
	return 0
}

// newLogger returns a logger writing logfmt or JSON to w.
func newLogger(w io.Writer, format string, level slog.Level) *slog.Logger {
	opts := &slog.HandlerOptions{Level: level}
	if format == "json" {
		return slog.New(slog.NewJSONHandler(w, opts))
	}
	return slog.New(slog.NewTextHandler(w, opts))
}

// probeHandler serves /healthz and /readyz.
//
// /healthz reports healthy while the last successful pass, or the start time
// if there has been none, is within maxAge.
//
// /readyz reports ready once a pass has succeeded.
func probeHandler(lastSuccess, now func() time.Time, started time.Time, maxAge time.Duration) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		last := lastSuccess()
		if last.IsZero() {
			last = started
		}
		if age := now().Sub(last); age > maxAge {
			http.Error(w, fmt.Sprintf("no successful pass in %s", age.Round(time.Second)), http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		if lastSuccess().IsZero() {
			http.Error(w, "no successful pass yet", http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, "ok\n")
	})
	return mux
}
