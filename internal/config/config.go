// Package config parses the command line flags and environment variables.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/labels"
)

// Config holds the settings for a run.
type Config struct {
	// Interval is how often pending CSRs are listed.
	Interval time.Duration
	// MinAge is how long a CSR must have been pending before it is denied.
	MinAge time.Duration
	// NodeSelector limits denials to CSRs from nodes matching it. Nil means
	// every node.
	NodeSelector labels.Selector
	// DryRun logs the CSRs that would be denied without denying them.
	DryRun bool
	// LogLevel is the minimum level that is logged.
	LogLevel slog.Level
	// LogFormat is "logfmt" or "json".
	LogFormat string
	// ProbeAddr is the address the /healthz and /readyz endpoints listen on.
	ProbeAddr string
	// Kubeconfig is the path to a kubeconfig file. Empty means in-cluster.
	Kubeconfig string
}

// ErrHelp is returned when -h or --help is passed.
var ErrHelp = flag.ErrHelp

// Parse reads the configuration from args, falling back to environment
// variables read through getenv and then to defaults. Usage and parse errors
// are written to output.
func Parse(args []string, getenv func(string) string, output io.Writer) (Config, error) {
	fs := flag.NewFlagSet("kubelet-csr-denier", flag.ContinueOnError)
	fs.SetOutput(output)

	dryRunDefault := false
	if v := getenv("DRY_RUN"); v != "" {
		var err error
		if dryRunDefault, err = strconv.ParseBool(v); err != nil {
			return Config{}, fmt.Errorf("invalid DRY_RUN %q: %w", v, err)
		}
	}

	interval := fs.String("interval", envOr(getenv, "INTERVAL", "15s"), "how often to list pending CSRs [$INTERVAL]")
	minAge := fs.String("min-age", envOr(getenv, "MIN_AGE", "60s"), "how long a CSR must be pending before it is denied [$MIN_AGE]")
	nodeSelector := fs.String("node-selector", getenv("NODE_SELECTOR"), "only deny CSRs from nodes matching this label selector; empty means every node [$NODE_SELECTOR]")
	dryRun := fs.Bool("dry-run", dryRunDefault, "log the CSRs that would be denied without denying them [$DRY_RUN]")
	logLevel := fs.String("log-level", envOr(getenv, "LOG_LEVEL", "info"), "log level: debug, info, warn or error [$LOG_LEVEL]")
	logFormat := fs.String("log-format", envOr(getenv, "LOG_FORMAT", "logfmt"), "log format: logfmt or json [$LOG_FORMAT]")
	probeAddr := fs.String("health-probe-bind-address", envOr(getenv, "HEALTH_PROBE_BIND_ADDRESS", ":8081"), "address for the /healthz and /readyz endpoints [$HEALTH_PROBE_BIND_ADDRESS]")
	kubeconfig := fs.String("kubeconfig", getenv("KUBECONFIG"), "path to a kubeconfig file; empty means in-cluster [$KUBECONFIG]")

	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}
	if fs.NArg() > 0 {
		return Config{}, fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}

	cfg := Config{
		DryRun:     *dryRun,
		LogFormat:  *logFormat,
		ProbeAddr:  *probeAddr,
		Kubeconfig: *kubeconfig,
	}

	var err error
	if cfg.Interval, err = positiveDuration("interval", *interval); err != nil {
		return Config{}, err
	}
	if cfg.MinAge, err = positiveDuration("min-age", *minAge); err != nil {
		return Config{}, err
	}
	if err := cfg.LogLevel.UnmarshalText([]byte(*logLevel)); err != nil {
		return Config{}, fmt.Errorf("invalid log-level %q: %w", *logLevel, err)
	}
	if cfg.LogFormat != "logfmt" && cfg.LogFormat != "json" {
		return Config{}, fmt.Errorf("invalid log-format %q: must be logfmt or json", cfg.LogFormat)
	}
	if strings.TrimSpace(*nodeSelector) != "" {
		if cfg.NodeSelector, err = labels.Parse(*nodeSelector); err != nil {
			return Config{}, fmt.Errorf("invalid node-selector %q: %w", *nodeSelector, err)
		}
	}

	return cfg, nil
}

func envOr(getenv func(string) string, key, fallback string) string {
	if v := getenv(key); v != "" {
		return v
	}
	return fallback
}

func positiveDuration(name, value string) (time.Duration, error) {
	d, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: %w", name, value, err)
	}
	if d <= 0 {
		return 0, errors.New(name + " must be greater than zero")
	}
	return d, nil
}
