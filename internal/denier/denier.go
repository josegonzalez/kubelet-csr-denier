// Package denier denies kubelet serving CSRs that have been pending too long.
//
// A kubelet waits up to 15 minutes for its serving CSR to be approved before
// it gives up and files a new one. If the CSR can never be approved, for
// example because the node's public IP changed after the kubelet filed it,
// the node has no serving certificate for that whole time. Denying the CSR
// ends the kubelet's wait right away, so it files a new CSR built from the
// node's current addresses, which the cluster's approver can then approve.
package denier

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	certificatesv1 "k8s.io/api/certificates/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/kubernetes"
)

const (
	// Reason is set on the Denied condition of every CSR this package denies.
	Reason = "StaleKubeletServingCSR"

	nodeUserPrefix = "system:node:"
)

// Denier denies kubelet serving CSRs that have been pending longer than
// MinAge.
type Denier struct {
	Client kubernetes.Interface
	// MinAge is how long a CSR must have been pending before it is denied.
	MinAge time.Duration
	// NodeSelector limits denials to CSRs from nodes matching it. Nil means
	// every node, and nodes are not looked up.
	NodeSelector labels.Selector
	// DryRun logs the CSRs that would be denied without denying them.
	DryRun bool
	Logger *slog.Logger
	// Now returns the current time. Nil means time.Now.
	Now func() time.Time

	mu          sync.Mutex
	lastSuccess time.Time
}

// RunOnce lists CSRs and denies the stuck ones. It keeps going past errors on
// individual CSRs and returns them joined.
func (d *Denier) RunOnce(ctx context.Context) error {
	list, err := d.Client.CertificatesV1().CertificateSigningRequests().List(ctx, metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("listing CSRs: %w", err)
	}

	var errs []error
	for i := range list.Items {
		if err := d.handle(ctx, &list.Items[i]); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}

	d.mu.Lock()
	d.lastSuccess = d.now()
	d.mu.Unlock()
	return nil
}

// Run calls RunOnce every interval until ctx is done. Errors are logged, not
// returned.
func (d *Denier) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := d.RunOnce(ctx); err != nil {
			d.Logger.Error("pass failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// LastSuccess returns when the last pass finished without errors. It is the
// zero time if none has.
func (d *Denier) LastSuccess() time.Time {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.lastSuccess
}

func (d *Denier) handle(ctx context.Context, csr *certificatesv1.CertificateSigningRequest) error {
	if csr.Spec.SignerName != certificatesv1.KubeletServingSignerName || decided(csr) {
		return nil
	}

	nodeName, ok := strings.CutPrefix(csr.Spec.Username, nodeUserPrefix)
	if !ok || nodeName == "" {
		return nil
	}

	age := d.now().Sub(csr.CreationTimestamp.Time)
	if age < d.MinAge {
		return nil
	}

	log := d.Logger.With("csr", csr.Name, "node", nodeName, "age", age.Round(time.Second).String())

	if d.NodeSelector != nil {
		match, err := d.nodeMatches(ctx, nodeName)
		if err != nil {
			return err
		}
		if !match {
			log.Debug("skipping CSR from node that is missing or not matching the selector")
			return nil
		}
	}

	if d.DryRun {
		log.Info("would deny CSR (dry run)")
		return nil
	}

	csr = csr.DeepCopy()
	csr.Status.Conditions = append(csr.Status.Conditions, certificatesv1.CertificateSigningRequestCondition{
		Type:           certificatesv1.CertificateDenied,
		Status:         corev1.ConditionTrue,
		Reason:         Reason,
		Message:        fmt.Sprintf("kubelet serving CSR for node %s was still pending after %s; denied so the kubelet files a new one", nodeName, age.Round(time.Second)),
		LastUpdateTime: metav1.NewTime(d.now()),
	})
	if _, err := d.Client.CertificatesV1().CertificateSigningRequests().UpdateApproval(ctx, csr.Name, csr, metav1.UpdateOptions{}); err != nil {
		return fmt.Errorf("denying CSR %s: %w", csr.Name, err)
	}
	log.Info("denied CSR")
	return nil
}

// nodeMatches reports whether the node exists and matches the selector.
func (d *Denier) nodeMatches(ctx context.Context, name string) (bool, error) {
	node, err := d.Client.CoreV1().Nodes().Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("getting node %s: %w", name, err)
	}
	return d.NodeSelector.Matches(labels.Set(node.Labels)), nil
}

// decided reports whether the CSR has already been approved, denied or
// failed.
func decided(csr *certificatesv1.CertificateSigningRequest) bool {
	for _, c := range csr.Status.Conditions {
		switch c.Type {
		case certificatesv1.CertificateApproved, certificatesv1.CertificateDenied, certificatesv1.CertificateFailed:
			return true
		}
	}
	return false
}

func (d *Denier) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}
