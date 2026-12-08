# kubelet-csr-denier

A Kubernetes controller that denies kubelet serving CSRs that have been pending
too long, so the kubelet files a new one right away instead of waiting 15
minutes.

When a node's public IP changes after the kubelet files its serving CSR (for
example when [kubeip](https://github.com/doitintl/kubeip) attaches a static IP
to a new node), approvers such as EKS's never approve the CSR. Until the kubelet
gives up 15 minutes later, the node has no serving certificate: `kubectl logs`,
`exec` and `port-forward` fail with `remote error: tls: internal error`, and so
does anything else that talks to the kubelet API.

It never approves anything. Approval is left to the cluster's own approver.

## How it works

1. Every interval, the denier lists CSRs and picks the
   `kubernetes.io/kubelet-serving` ones from nodes that are still pending.
2. A CSR pending for at least `minAge` (60s by default) is denied with the
   reason `StaleKubeletServingCSR`. Optionally, only CSRs from nodes matching a
   label selector are denied.
3. The denial ends the kubelet's wait right away. It files a new CSR from the
   node's current addresses, which the cluster's approver approves.

See [design](docs/design.md) for the details.

## Quickstart

Try it in dry-run first: the denier logs `would deny CSR (dry run)` for each
CSR it would deny, and takes no action.

```sh
helm repo add kubelet-csr-denier https://josediazgonzalez.com/kubelet-csr-denier
helm install kubelet-csr-denier kubelet-csr-denier/kubelet-csr-denier \
  --namespace kube-system --set dryRun=true
```

Then enforce:

```sh
helm upgrade kubelet-csr-denier kubelet-csr-denier/kubelet-csr-denier \
  --namespace kube-system --reuse-values --set dryRun=false
```

To handle only nodes kubeip has attached an IP to (kubeip 2.4.0+ with
`LABEL_ASSIGNED_ADDRESS=true`), add `--set csrNodeSelector=kubip_assigned`.

Without a node selector, only run it on clusters where something approves valid
kubelet serving CSRs within `minAge`, such as EKS. On a cluster with no approver
(for example kubeadm's defaults), every serving CSR would be denied.

## Documentation

See [`docs/`](docs/README.md): installation, configuration reference, design,
and troubleshooting.

## Development

```sh
make tools       # build the pinned CLI tools (helm, helm-unittest, helm-docs, kind) into bin/tools
make test        # unit tests (race)
make cover       # unit tests, failing below 100% statement coverage
make lint        # go vet and golangci-lint
make e2e         # kind-based end-to-end (isolated kubeconfig)
make helm-lint   # lint + template the chart
make helm-test   # helm-unittest
make helm-docs   # regenerate the chart README (values table)
```

The e2e suite uses a dedicated kind cluster and an **isolated kubeconfig**; it
never touches your `~/.kube/config` or current context.

## Releasing

Push a `v<semver>` tag. The release workflow pushes a multi-arch image to
`ghcr.io/josegonzalez/kubelet-csr-denier` signed with cosign, attaches linux
binaries and the packaged chart to a GitHub release, and publishes the chart to
the Helm repository on GitHub Pages.
