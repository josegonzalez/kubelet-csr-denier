# Design

## The problem

With `serverTLSBootstrap` enabled, the kubelet asks for its serving certificate
through a `kubernetes.io/kubelet-serving` CSR. The CSR lists the node's
addresses as they were when it was filed. Some approvers, such as the one built
into EKS, only approve the CSR if those addresses still belong to the instance.

If a node's public IP changes after the kubelet files the CSR, the approver
never approves it. One way this happens is when
[kubeip](https://github.com/doitintl/kubeip) attaches a static IP to a node a
few seconds after it boots. The kubelet then waits 15 minutes before giving up
and filing a new CSR. That wait is `certificateWaitTimeout` in client-go's
certificate manager and can't be configured. Until it's over, the node has no
serving certificate, so:

- `kubectl logs`, `exec` and `port-forward` fail with
  `remote error: tls: internal error`
- anything that talks to the kubelet API, such as monitoring agents, fails

## The fix

A denied CSR ends the kubelet's wait right away: client-go returns
`certificate signing request is denied` as soon as it sees the condition. The
kubelet then files a new CSR built from the node's current addresses, and the
approver approves it. The denier denies CSRs that are stuck, so the node gets a
certificate once its new address shows up on the Node object, not 15 minutes
later.

It never approves anything. Approval is left to the cluster's own approver, so
nothing is approved that the approver could not verify.

## The rule

On every pass, a CSR is denied when all of these are true:

- its signer is `kubernetes.io/kubelet-serving`
- it has no `Approved`, `Denied` or `Failed` condition
- its requester is a node (`system:node:<name>`)
- it has been pending for at least `--min-age`
- if `--node-selector` is set, the node exists and matches it

The denial uses the reason `StaleKubeletServingCSR`. Denied CSRs are garbage
collected by Kubernetes after an hour.

The rule uses age, not a comparison of addresses. A CSR filed before the Node
object shows the new address still matches the (stale) Node, but the approver
still won't approve it. Denying by age keeps the kubelet retrying until a CSR
with the right addresses goes through.

## Errors

A pass keeps going past errors on individual CSRs and logs them joined. A pass
with any error does not count as successful for `/healthz` and `/readyz`.
