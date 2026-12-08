package config

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/labels"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestParseDefaults(t *testing.T) {
	cfg, err := Parse(nil, env(nil), &bytes.Buffer{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.Interval != 15*time.Second {
		t.Errorf("Interval = %v, want 15s", cfg.Interval)
	}
	if cfg.MinAge != 60*time.Second {
		t.Errorf("MinAge = %v, want 60s", cfg.MinAge)
	}
	if cfg.NodeSelector != nil {
		t.Errorf("NodeSelector = %v, want nil", cfg.NodeSelector)
	}
	if cfg.DryRun {
		t.Error("DryRun = true, want false")
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Errorf("LogLevel = %v, want info", cfg.LogLevel)
	}
	if cfg.LogFormat != "logfmt" {
		t.Errorf("LogFormat = %q, want logfmt", cfg.LogFormat)
	}
	if cfg.ProbeAddr != ":8081" {
		t.Errorf("ProbeAddr = %q, want :8081", cfg.ProbeAddr)
	}
	if cfg.Kubeconfig != "" {
		t.Errorf("Kubeconfig = %q, want empty", cfg.Kubeconfig)
	}
}

func TestParseEnv(t *testing.T) {
	cfg, err := Parse(nil, env(map[string]string{
		"INTERVAL":                  "30s",
		"MIN_AGE":                   "2m",
		"NODE_SELECTOR":             "kubip_assigned",
		"DRY_RUN":                   "true",
		"LOG_LEVEL":                 "debug",
		"LOG_FORMAT":                "json",
		"HEALTH_PROBE_BIND_ADDRESS": ":9090",
		"KUBECONFIG":                "/tmp/kubeconfig",
	}), &bytes.Buffer{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.Interval != 30*time.Second {
		t.Errorf("Interval = %v, want 30s", cfg.Interval)
	}
	if cfg.MinAge != 2*time.Minute {
		t.Errorf("MinAge = %v, want 2m", cfg.MinAge)
	}
	if cfg.NodeSelector == nil || cfg.NodeSelector.String() != "kubip_assigned" {
		t.Errorf("NodeSelector = %v, want kubip_assigned", cfg.NodeSelector)
	}
	if !cfg.DryRun {
		t.Error("DryRun = false, want true")
	}
	if cfg.LogLevel != slog.LevelDebug {
		t.Errorf("LogLevel = %v, want debug", cfg.LogLevel)
	}
	if cfg.LogFormat != "json" {
		t.Errorf("LogFormat = %q, want json", cfg.LogFormat)
	}
	if cfg.ProbeAddr != ":9090" {
		t.Errorf("ProbeAddr = %q, want :9090", cfg.ProbeAddr)
	}
	if cfg.Kubeconfig != "/tmp/kubeconfig" {
		t.Errorf("Kubeconfig = %q, want /tmp/kubeconfig", cfg.Kubeconfig)
	}
}

func TestParseFlagsOverrideEnv(t *testing.T) {
	cfg, err := Parse([]string{
		"--interval", "5s",
		"--min-age", "90s",
		"--node-selector", "role in (edge),zone!=a",
		"--dry-run=false",
		"--log-level", "warn",
		"--log-format", "logfmt",
		"--health-probe-bind-address", "127.0.0.1:0",
		"--kubeconfig", "/flag/kubeconfig",
	}, env(map[string]string{
		"INTERVAL":                  "30s",
		"MIN_AGE":                   "2m",
		"NODE_SELECTOR":             "kubip_assigned",
		"DRY_RUN":                   "true",
		"LOG_LEVEL":                 "debug",
		"LOG_FORMAT":                "json",
		"HEALTH_PROBE_BIND_ADDRESS": ":9090",
		"KUBECONFIG":                "/env/kubeconfig",
	}), &bytes.Buffer{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.Interval != 5*time.Second {
		t.Errorf("Interval = %v, want 5s", cfg.Interval)
	}
	if cfg.MinAge != 90*time.Second {
		t.Errorf("MinAge = %v, want 90s", cfg.MinAge)
	}
	want := labels.Set{"role": "edge", "zone": "b"}
	if cfg.NodeSelector == nil || !cfg.NodeSelector.Matches(want) {
		t.Errorf("NodeSelector = %v, want it to match %v", cfg.NodeSelector, want)
	}
	if cfg.NodeSelector.Matches(labels.Set{"role": "edge", "zone": "a"}) {
		t.Errorf("NodeSelector = %v matched zone=a", cfg.NodeSelector)
	}
	if cfg.DryRun {
		t.Error("DryRun = true, want false")
	}
	if cfg.LogLevel != slog.LevelWarn {
		t.Errorf("LogLevel = %v, want warn", cfg.LogLevel)
	}
	if cfg.LogFormat != "logfmt" {
		t.Errorf("LogFormat = %q, want logfmt", cfg.LogFormat)
	}
	if cfg.ProbeAddr != "127.0.0.1:0" {
		t.Errorf("ProbeAddr = %q, want 127.0.0.1:0", cfg.ProbeAddr)
	}
	if cfg.Kubeconfig != "/flag/kubeconfig" {
		t.Errorf("Kubeconfig = %q, want /flag/kubeconfig", cfg.Kubeconfig)
	}
}

// A bare --dry-run must not swallow the next flag as its value.
func TestParseBareDryRunFollowedByFlag(t *testing.T) {
	cfg, err := Parse([]string{"--dry-run", "--log-level", "debug"}, env(nil), &bytes.Buffer{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !cfg.DryRun {
		t.Error("DryRun = false, want true")
	}
	if cfg.LogLevel != slog.LevelDebug {
		t.Errorf("LogLevel = %v, want debug", cfg.LogLevel)
	}
}

func TestParseBlankSelectorMeansAllNodes(t *testing.T) {
	cfg, err := Parse([]string{"--node-selector", "  "}, env(nil), &bytes.Buffer{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.NodeSelector != nil {
		t.Errorf("NodeSelector = %v, want nil", cfg.NodeSelector)
	}
}

func TestParseHelp(t *testing.T) {
	var out bytes.Buffer
	_, err := Parse([]string{"--help"}, env(nil), &out)
	if !errors.Is(err, ErrHelp) {
		t.Fatalf("Parse error = %v, want ErrHelp", err)
	}
	for _, f := range []string{"-interval", "-min-age", "-node-selector", "-dry-run", "-log-level", "-log-format", "-health-probe-bind-address", "-kubeconfig"} {
		if !strings.Contains(out.String(), f) {
			t.Errorf("usage does not mention %s: %s", f, out.String())
		}
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"unknown flag", []string{"--nope"}, nil, "flag provided but not defined"},
		{"extra args", []string{"extra", "args"}, nil, "unexpected arguments: extra args"},
		{"bad interval", []string{"--interval", "soon"}, nil, `invalid interval "soon"`},
		{"zero interval", []string{"--interval", "0s"}, nil, "interval must be greater than zero"},
		{"negative min-age", []string{"--min-age", "-1s"}, nil, "min-age must be greater than zero"},
		{"bad min-age env", nil, map[string]string{"MIN_AGE": "later"}, `invalid min-age "later"`},
		{"bad dry-run", []string{"--dry-run=maybe"}, nil, `invalid boolean value "maybe" for -dry-run`},
		{"bad dry-run env", nil, map[string]string{"DRY_RUN": "maybe"}, `invalid DRY_RUN "maybe"`},
		{"bad log-level", []string{"--log-level", "loud"}, nil, `invalid log-level "loud"`},
		{"bad log-format", []string{"--log-format", "xml"}, nil, `invalid log-format "xml"`},
		{"bad log-format env", nil, map[string]string{"LOG_FORMAT": "text"}, `invalid log-format "text"`},
		{"bad selector", []string{"--node-selector", "a=b=c"}, nil, `invalid node-selector "a=b=c"`},
		{"bad selector env", nil, map[string]string{"NODE_SELECTOR": "!!"}, `invalid node-selector "!!"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(tt.args, env(tt.env), &bytes.Buffer{})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Parse error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}
