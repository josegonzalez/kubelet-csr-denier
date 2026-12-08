package denier

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	certificatesv1 "k8s.io/api/certificates/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

var now = time.Date(2026, 12, 8, 3, 10, 0, 0, time.UTC)

type csrOpt func(*certificatesv1.CertificateSigningRequest)

func newCSR(name string, opts ...csrOpt) *certificatesv1.CertificateSigningRequest {
	csr := &certificatesv1.CertificateSigningRequest{
		ObjectMeta: metav1.ObjectMeta{
			Name:              name,
			CreationTimestamp: metav1.NewTime(now.Add(-2 * time.Minute)),
		},
		Spec: certificatesv1.CertificateSigningRequestSpec{
			SignerName: certificatesv1.KubeletServingSignerName,
			Username:   "system:node:node-a",
		},
	}
	for _, o := range opts {
		o(csr)
	}
	return csr
}

func withSigner(s string) csrOpt {
	return func(c *certificatesv1.CertificateSigningRequest) { c.Spec.SignerName = s }
}

func withUser(u string) csrOpt {
	return func(c *certificatesv1.CertificateSigningRequest) { c.Spec.Username = u }
}

func withAge(d time.Duration) csrOpt {
	return func(c *certificatesv1.CertificateSigningRequest) {
		c.CreationTimestamp = metav1.NewTime(now.Add(-d))
	}
}

func withCondition(t certificatesv1.RequestConditionType) csrOpt {
	return func(c *certificatesv1.CertificateSigningRequest) {
		c.Status.Conditions = append(c.Status.Conditions, certificatesv1.CertificateSigningRequestCondition{
			Type:   t,
			Status: corev1.ConditionTrue,
		})
	}
}

func newNode(name string, lbls map[string]string) *corev1.Node {
	return &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: name, Labels: lbls}}
}

func newDenier(t *testing.T, objs ...runtime.Object) (*Denier, *fake.Clientset, *bytes.Buffer) {
	t.Helper()
	client := fake.NewClientset(objs...)
	var buf bytes.Buffer
	d := &Denier{
		Client: client,
		MinAge: time.Minute,
		Logger: slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Now:    func() time.Time { return now },
	}
	return d, client, &buf
}

func mustSelector(t *testing.T, s string) labels.Selector {
	t.Helper()
	sel, err := labels.Parse(s)
	if err != nil {
		t.Fatalf("parsing selector %q: %v", s, err)
	}
	return sel
}

// deniedCSRs returns the names of CSRs with a Denied condition set by this
// package.
func deniedCSRs(t *testing.T, client *fake.Clientset) []string {
	t.Helper()
	list, err := client.CertificatesV1().CertificateSigningRequests().List(context.Background(), metav1.ListOptions{})
	if err != nil {
		t.Fatalf("listing CSRs: %v", err)
	}
	var names []string
	for _, csr := range list.Items {
		for _, c := range csr.Status.Conditions {
			if c.Type == certificatesv1.CertificateDenied && c.Reason == Reason {
				names = append(names, csr.Name)
			}
		}
	}
	return names
}

func nodeGets(client *fake.Clientset) int {
	n := 0
	for _, a := range client.Actions() {
		if a.GetVerb() == "get" && a.GetResource().Resource == "nodes" {
			n++
		}
	}
	return n
}

func TestRunOnceSkips(t *testing.T) {
	tests := []struct {
		name string
		csr  *certificatesv1.CertificateSigningRequest
	}{
		{"wrong signer", newCSR("c", withSigner(certificatesv1.KubeAPIServerClientKubeletSignerName))},
		{"already approved", newCSR("c", withCondition(certificatesv1.CertificateApproved))},
		{"already denied", newCSR("c", withCondition(certificatesv1.CertificateDenied))},
		{"already failed", newCSR("c", withCondition(certificatesv1.CertificateFailed))},
		{"non-node username", newCSR("c", withUser("system:serviceaccount:default:foo"))},
		{"empty node name", newCSR("c", withUser("system:node:"))},
		{"too young", newCSR("c", withAge(59*time.Second))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, client, _ := newDenier(t, tt.csr)
			if err := d.RunOnce(context.Background()); err != nil {
				t.Fatalf("RunOnce: %v", err)
			}
			if got := deniedCSRs(t, client); len(got) != 0 {
				t.Errorf("denied %v, want none", got)
			}
		})
	}
}

func TestRunOnceIgnoresUnrelatedConditions(t *testing.T) {
	d, client, _ := newDenier(t, newCSR("c", withCondition("SomethingElse")))
	if err := d.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if got := deniedCSRs(t, client); len(got) != 1 {
		t.Errorf("denied %v, want [c]", got)
	}
}

func TestRunOnceDeniesWithoutSelector(t *testing.T) {
	d, client, buf := newDenier(t,
		newCSR("stuck"),
		newCSR("exactly-min-age", withAge(time.Minute)),
		newCSR("fresh", withAge(10*time.Second)),
	)
	if err := d.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}

	got := deniedCSRs(t, client)
	if len(got) != 2 || got[0] != "exactly-min-age" || got[1] != "stuck" {
		t.Errorf("denied %v, want [exactly-min-age stuck]", got)
	}
	if n := nodeGets(client); n != 0 {
		t.Errorf("got %d node lookups, want 0 without a selector", n)
	}

	csr, err := client.CertificatesV1().CertificateSigningRequests().Get(context.Background(), "stuck", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("getting CSR: %v", err)
	}
	c := csr.Status.Conditions[0]
	if c.Status != corev1.ConditionTrue {
		t.Errorf("condition status = %q, want True", c.Status)
	}
	if !strings.Contains(c.Message, "node-a") || !strings.Contains(c.Message, "2m0s") {
		t.Errorf("condition message = %q, want node name and age", c.Message)
	}
	if !c.LastUpdateTime.Time.Equal(now) {
		t.Errorf("condition LastUpdateTime = %v, want %v", c.LastUpdateTime, now)
	}
	if !strings.Contains(buf.String(), `"msg":"denied CSR"`) {
		t.Errorf("log does not mention the denial: %s", buf.String())
	}
	if !d.LastSuccess().Equal(now) {
		t.Errorf("LastSuccess = %v, want %v", d.LastSuccess(), now)
	}
}

func TestRunOnceWithSelector(t *testing.T) {
	d, client, buf := newDenier(t,
		newNode("match", map[string]string{"example.com/public-ip": "true"}),
		newNode("other", map[string]string{"role": "worker"}),
		newCSR("from-match", withUser("system:node:match")),
		newCSR("from-other", withUser("system:node:other")),
		newCSR("from-missing", withUser("system:node:missing")),
	)
	d.NodeSelector = mustSelector(t, "example.com/public-ip")

	if err := d.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	got := deniedCSRs(t, client)
	if len(got) != 1 || got[0] != "from-match" {
		t.Errorf("denied %v, want [from-match]", got)
	}
	if n := nodeGets(client); n != 3 {
		t.Errorf("got %d node lookups, want 3", n)
	}
	if !strings.Contains(buf.String(), "not matching the selector") {
		t.Errorf("log does not mention the skipped node: %s", buf.String())
	}
}

func TestRunOnceDryRun(t *testing.T) {
	d, client, buf := newDenier(t, newCSR("stuck"))
	d.DryRun = true
	if err := d.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if got := deniedCSRs(t, client); len(got) != 0 {
		t.Errorf("denied %v in dry run, want none", got)
	}
	for _, a := range client.Actions() {
		if a.GetVerb() == "update" {
			t.Errorf("dry run made an update: %v", a)
		}
	}
	if !strings.Contains(buf.String(), "would deny CSR (dry run)") {
		t.Errorf("log does not mention the dry run: %s", buf.String())
	}
}

func TestRunOnceListError(t *testing.T) {
	d, client, _ := newDenier(t)
	client.PrependReactor("list", "certificatesigningrequests", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("boom")
	})
	err := d.RunOnce(context.Background())
	if err == nil || !strings.Contains(err.Error(), "listing CSRs: boom") {
		t.Fatalf("RunOnce error = %v, want listing error", err)
	}
	if !d.LastSuccess().IsZero() {
		t.Errorf("LastSuccess = %v, want zero after a failed pass", d.LastSuccess())
	}
}

func TestRunOnceNodeGetError(t *testing.T) {
	d, client, _ := newDenier(t, newCSR("c"))
	d.NodeSelector = mustSelector(t, "a=b")
	client.PrependReactor("get", "nodes", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("boom")
	})
	err := d.RunOnce(context.Background())
	if err == nil || !strings.Contains(err.Error(), "getting node node-a: boom") {
		t.Fatalf("RunOnce error = %v, want node error", err)
	}
	if got := deniedCSRs(t, client); len(got) != 0 {
		t.Errorf("denied %v, want none", got)
	}
}

func TestRunOnceUpdateApprovalErrorContinues(t *testing.T) {
	d, client, _ := newDenier(t, newCSR("a"), newCSR("b"))
	client.PrependReactor("update", "certificatesigningrequests", func(action k8stesting.Action) (bool, runtime.Object, error) {
		ua := action.(k8stesting.UpdateAction)
		if ua.GetSubresource() == "approval" && ua.GetObject().(*certificatesv1.CertificateSigningRequest).Name == "a" {
			return true, nil, errors.New("boom")
		}
		return false, nil, nil
	})
	err := d.RunOnce(context.Background())
	if err == nil || !strings.Contains(err.Error(), "denying CSR a: boom") {
		t.Fatalf("RunOnce error = %v, want approval error", err)
	}
	if got := deniedCSRs(t, client); len(got) != 1 || got[0] != "b" {
		t.Errorf("denied %v, want [b]", got)
	}
	if !d.LastSuccess().IsZero() {
		t.Errorf("LastSuccess = %v, want zero after a failed pass", d.LastSuccess())
	}
}

func TestRunOnceUsesApprovalSubresource(t *testing.T) {
	d, client, _ := newDenier(t, newCSR("c"))
	if err := d.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	var found bool
	for _, a := range client.Actions() {
		if a.GetVerb() == "update" {
			if a.GetSubresource() != "approval" {
				t.Errorf("update on subresource %q, want approval", a.GetSubresource())
			}
			found = true
		}
	}
	if !found {
		t.Error("no update action recorded")
	}
}

func TestRunStopsOnCancelAndLogsErrors(t *testing.T) {
	d, client, buf := newDenier(t)
	calls := make(chan struct{}, 10)
	client.PrependReactor("list", "certificatesigningrequests", func(k8stesting.Action) (bool, runtime.Object, error) {
		calls <- struct{}{}
		return true, nil, errors.New("boom")
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		d.Run(ctx, time.Millisecond)
		close(done)
	}()

	// Wait for at least two passes so the ticker path runs.
	<-calls
	<-calls
	cancel()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	if !strings.Contains(buf.String(), `"msg":"pass failed"`) {
		t.Errorf("log does not mention the failed pass: %s", buf.String())
	}
}

func TestNowDefaultsToTimeNow(t *testing.T) {
	d := &Denier{}
	before := time.Now()
	got := d.now()
	if got.Before(before) || got.After(time.Now()) {
		t.Errorf("now() = %v, want current time", got)
	}
}
