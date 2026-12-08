//go:build e2e

package e2e

import (
	"os"
	"strings"
	"testing"
	"time"
)

var h *harness

func TestMain(m *testing.M) {
	// The cluster is created lazily by the first test's setup(); tear it down
	// once here, after the whole suite, so it survives across tests.
	code := m.Run()
	if h != nil {
		h.teardown()
	}
	os.Exit(code)
}

// setup brings up the cluster once for the suite.
func setup(t *testing.T) *harness {
	if h == nil {
		h = newHarness(t)
		h.up(t)
	}
	return h
}

// TestDeniesStuckCSRFromAnyNode installs with no node selector and confirms a
// kubelet serving CSR is left alone while younger than minAge, then denied.
func TestDeniesStuckCSRFromAnyNode(t *testing.T) {
	h := setup(t)
	h.installChart(t)

	h.createServingCSR(t, "e2e-any-node", "ghost-node")

	if reason := h.csrCondition(t, "e2e-any-node", "Denied"); reason != "" {
		t.Fatalf("CSR was denied before minAge (reason %q)", reason)
	}
	if !waitFor(t, 2*time.Minute, func() bool { return h.csrCondition(t, "e2e-any-node", "Denied") == deniedReason }) {
		t.Fatalf("expected CSR to be denied with reason %s", deniedReason)
	}
}

// TestSelectorOnlyDeniesMatchingNodes installs with a node selector and
// confirms a CSR from a matching node is denied while one from a node that
// does not exist is skipped.
func TestSelectorOnlyDeniesMatchingNodes(t *testing.T) {
	h := setup(t)
	h.installChart(t, "--set", "csrNodeSelector=kubernetes.io/os=linux")

	h.createServingCSR(t, "e2e-matching-node", h.nodeName())
	h.createServingCSR(t, "e2e-missing-node", "ghost-node")

	if !waitFor(t, 2*time.Minute, func() bool { return h.csrCondition(t, "e2e-matching-node", "Denied") == deniedReason }) {
		t.Fatalf("expected the matching node's CSR to be denied with reason %s", deniedReason)
	}
	// Both CSRs are now past minAge and several passes have run since the
	// matching one was denied, so the other must have been skipped.
	time.Sleep(10 * time.Second)
	if reason := h.csrCondition(t, "e2e-missing-node", "Denied"); reason != "" {
		t.Fatalf("CSR from a node that does not exist was denied (reason %q)", reason)
	}
}

// TestDryRunDeniesNothing installs in dry-run and confirms a stuck CSR stays
// pending.
func TestDryRunDeniesNothing(t *testing.T) {
	h := setup(t)
	h.installChart(t, "--set", "dryRun=true")

	h.createServingCSR(t, "e2e-dry-run", "ghost-node")

	// minAge is 5s and interval 2s; wait well past both.
	time.Sleep(20 * time.Second)
	if reason := h.csrCondition(t, "e2e-dry-run", "Denied"); reason != "" {
		t.Fatalf("CSR was denied in dry-run (reason %q)", reason)
	}
	logs := h.run(t, "kubectl", "-n", releaseNamespace, "logs", "deploy/"+releaseName+"-kubelet-csr-denier")
	if !strings.Contains(logs, "would deny CSR (dry run)") || !strings.Contains(logs, "e2e-dry-run") {
		t.Fatalf("expected a dry-run log line for the CSR, got:\n%s", logs)
	}
}
