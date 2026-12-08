package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
)

// syncBuffer is a bytes.Buffer safe for concurrent use.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func noEnv(string) string { return "" }

func stubClientset(t *testing.T, fn func(string) (kubernetes.Interface, error)) {
	t.Helper()
	orig := newClientset
	newClientset = fn
	t.Cleanup(func() { newClientset = orig })
}

func TestMain_ExitsWithRunCode(t *testing.T) {
	origExit, origArgs := exit, os.Args
	t.Cleanup(func() { exit, os.Args = origExit, origArgs })

	var code = -1
	exit = func(c int) { code = c }
	os.Args = []string{"kubelet-csr-denier", "--help"}

	// Usage goes to stderr; silence it.
	origStderr := os.Stderr
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = devNull
	t.Cleanup(func() { os.Stderr = origStderr; _ = devNull.Close() })

	main()
	if code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}
}

func TestRunHelp(t *testing.T) {
	var stderr bytes.Buffer
	if code := run(context.Background(), []string{"--help"}, noEnv, io.Discard, &stderr); code != 0 {
		t.Errorf("code = %d, want 0", code)
	}
	if !strings.Contains(stderr.String(), "-node-selector") {
		t.Errorf("usage missing from stderr: %s", stderr.String())
	}
}

func TestRunBadConfig(t *testing.T) {
	var stderr bytes.Buffer
	if code := run(context.Background(), []string{"--interval", "0s"}, noEnv, io.Discard, &stderr); code != 2 {
		t.Errorf("code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "interval must be greater than zero") {
		t.Errorf("stderr = %q, want the config error", stderr.String())
	}
}

func TestRunClientError(t *testing.T) {
	stubClientset(t, func(string) (kubernetes.Interface, error) { return nil, errors.New("no cluster") })
	var stdout bytes.Buffer
	if code := run(context.Background(), nil, noEnv, &stdout, io.Discard); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if !strings.Contains(stdout.String(), "no cluster") {
		t.Errorf("stdout = %q, want the client error", stdout.String())
	}
}

func TestRunListenError(t *testing.T) {
	stubClientset(t, func(string) (kubernetes.Interface, error) { return fake.NewClientset(), nil })
	var stdout bytes.Buffer
	code := run(context.Background(), []string{"--health-probe-bind-address", "not-an-address"}, noEnv, &stdout, io.Discard)
	if code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if !strings.Contains(stdout.String(), "listening for health probes") {
		t.Errorf("stdout = %q, want the listen error", stdout.String())
	}
}

func TestRunServesHealthAndStops(t *testing.T) {
	for _, tc := range []struct {
		name         string
		args         []string
		wantSelector string
	}{
		{"all nodes", nil, ""},
		{"with selector", []string{"--node-selector", "kubip_assigned"}, "kubip_assigned"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var gotKubeconfig string
			stubClientset(t, func(kubeconfig string) (kubernetes.Interface, error) {
				gotKubeconfig = kubeconfig
				return fake.NewClientset(), nil
			})

			stdout := &syncBuffer{}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			args := append([]string{"--log-format", "json", "--health-probe-bind-address", "127.0.0.1:0", "--interval", "10ms", "--kubeconfig", "/some/kubeconfig"}, tc.args...)
			done := make(chan int)
			go func() { done <- run(ctx, args, noEnv, stdout, io.Discard) }()

			start := waitForLog(t, stdout, "starting")
			if gotKubeconfig != "/some/kubeconfig" {
				t.Errorf("kubeconfig = %q, want /some/kubeconfig", gotKubeconfig)
			}
			if start["nodeSelector"] != tc.wantSelector {
				t.Errorf("logged nodeSelector = %v, want %q", start["nodeSelector"], tc.wantSelector)
			}

			base := "http://" + start["probeAddr"].(string)
			if code := getStatus(t, base+"/healthz"); code != http.StatusOK {
				t.Errorf("/healthz status = %d, want 200", code)
			}
			// /readyz turns 200 once the first pass (against the empty fake
			// cluster) has succeeded.
			deadline := time.Now().Add(10 * time.Second)
			for getStatus(t, base+"/readyz") != http.StatusOK {
				if time.Now().After(deadline) {
					t.Fatal("/readyz never returned 200")
				}
				time.Sleep(10 * time.Millisecond)
			}

			cancel()
			select {
			case code := <-done:
				if code != 0 {
					t.Errorf("code = %d, want 0", code)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("run did not return after cancel")
			}
			waitForLog(t, stdout, "stopped")
		})
	}
}

func getStatus(t *testing.T, url string) int {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestRunLogsLogfmtByDefault(t *testing.T) {
	stubClientset(t, func(string) (kubernetes.Interface, error) { return fake.NewClientset(), nil })
	stdout := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int)
	go func() {
		done <- run(ctx, []string{"--health-probe-bind-address", "127.0.0.1:0"}, noEnv, stdout, io.Discard)
	}()

	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(stdout.String(), "msg=starting") {
		if time.Now().After(deadline) {
			t.Fatalf("no logfmt starting line in: %s", stdout.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if code := <-done; code != 0 {
		t.Errorf("code = %d, want 0", code)
	}
}

// waitForLog waits for a JSON log line with the given msg and returns it.
func waitForLog(t *testing.T, buf *syncBuffer, msg string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		sc := bufio.NewScanner(strings.NewReader(buf.String()))
		for sc.Scan() {
			var line map[string]any
			if json.Unmarshal(sc.Bytes(), &line) == nil && line["msg"] == msg {
				return line
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no %q log line in: %s", msg, buf.String())
	return nil
}

func TestNewClientsetInClusterError(t *testing.T) {
	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	t.Setenv("KUBERNETES_SERVICE_PORT", "")
	if _, err := newClientset(""); err == nil || !strings.Contains(err.Error(), "building kube config") {
		t.Errorf("err = %v, want in-cluster config error", err)
	}
}

func TestNewClientsetKubeconfigError(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	if _, err := newClientset(missing); err == nil || !strings.Contains(err.Error(), "building kube config") {
		t.Errorf("err = %v, want kubeconfig error", err)
	}
}

func TestNewClientsetKubeconfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kubeconfig")
	const kubeconfig = `apiVersion: v1
kind: Config
clusters:
- name: c
  cluster:
    server: https://127.0.0.1:6443
contexts:
- name: c
  context:
    cluster: c
    user: u
current-context: c
users:
- name: u
  user:
    token: t
`
	if err := os.WriteFile(path, []byte(kubeconfig), 0o600); err != nil {
		t.Fatal(err)
	}
	client, err := newClientset(path)
	if err != nil {
		t.Fatalf("newClientset: %v", err)
	}
	if client == nil {
		t.Fatal("client is nil")
	}
}

func TestProbeHandlerHealthz(t *testing.T) {
	started := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	maxAge := time.Minute
	tests := []struct {
		name        string
		lastSuccess time.Time
		now         time.Time
		want        int
	}{
		{"no pass yet, within grace", time.Time{}, started.Add(30 * time.Second), http.StatusOK},
		{"no pass yet, past grace", time.Time{}, started.Add(2 * time.Minute), http.StatusServiceUnavailable},
		{"recent pass", started.Add(5 * time.Minute), started.Add(5*time.Minute + 10*time.Second), http.StatusOK},
		{"stale pass", started.Add(5 * time.Minute), started.Add(7 * time.Minute), http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := probeHandler(
				func() time.Time { return tt.lastSuccess },
				func() time.Time { return tt.now },
				started,
				maxAge,
			)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d (body %q)", rec.Code, tt.want, rec.Body.String())
			}
		})
	}
}

func TestProbeHandlerReadyz(t *testing.T) {
	started := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	tests := []struct {
		name        string
		lastSuccess time.Time
		want        int
	}{
		{"no pass yet", time.Time{}, http.StatusServiceUnavailable},
		{"after a pass", started.Add(time.Minute), http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := probeHandler(
				func() time.Time { return tt.lastSuccess },
				func() time.Time { return started.Add(time.Hour) },
				started,
				time.Minute,
			)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d (body %q)", rec.Code, tt.want, rec.Body.String())
			}
		})
	}
}
