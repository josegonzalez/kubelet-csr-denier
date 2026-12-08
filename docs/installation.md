# Installation

The denier installs via the Helm chart, published to the Helm repository at
`https://josediazgonzalez.com/kubelet-csr-denier`:

```sh
helm repo add kubelet-csr-denier https://josediazgonzalez.com/kubelet-csr-denier
helm repo update
```

When developing against a local checkout, install from the chart path
(`./charts/kubelet-csr-denier`) instead of `kubelet-csr-denier/kubelet-csr-denier`.

## Prerequisites

Something in the cluster must approve valid `kubernetes.io/kubelet-serving`
CSRs within `minAge` (60s by default). EKS does this. kubeadm's defaults don't:
on such a cluster every serving CSR would be denied, so either run an approver
or limit the denier to nodes that have one with `csrNodeSelector`.

## Choosing nodes

```sh
# every node
helm install kubelet-csr-denier kubelet-csr-denier/kubelet-csr-denier \
  -n kube-system

# only nodes kubeip has attached an IP to
helm install kubelet-csr-denier kubelet-csr-denier/kubelet-csr-denier \
  -n kube-system --set csrNodeSelector=kubip_assigned
```

With no `csrNodeSelector`, every node's CSRs are handled and nodes are not
looked up. With one, CSRs from nodes that don't match, or no longer exist, are
skipped.

[kubeip](https://github.com/doitintl/kubeip) 2.4.0 and later label each node
with `kubip_assigned` after attaching an IP, when run with
`LABEL_ASSIGNED_ADDRESS=true`.

## Recommended rollout

1. Install with `--set dryRun=true`. The denier logs `would deny CSR (dry run)`
   for each CSR it would deny, and takes no action.
2. Confirm only stuck CSRs are flagged.
3. Upgrade with `--set dryRun=false` to enforce.

## RBAC

`rbac.create=true` (default) renders a ClusterRole and binding with:

- `get` and `list` on `certificatesigningrequests`
- `update` on `certificatesigningrequests/approval`
- `approve` on the `kubernetes.io/kubelet-serving` signer, which Kubernetes
  requires for denying as well as approving
- `get` on `nodes`, only when `csrNodeSelector` is set

## High availability

The denier runs as a single replica with no leader election. A second replica
would race the first. If it is down, CSRs fall back to the kubelet's own
15 minute retry.
