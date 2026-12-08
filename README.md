# kubelet-csr-denier

Denies kubelet serving CSRs that have been pending too long, so the kubelet files a new one right away.

## The problem

With `serverTLSBootstrap` enabled, the kubelet asks for its serving certificate through a `kubernetes.io/kubelet-serving` CSR. The CSR lists the node's addresses as they were when it was filed. Some approvers, such as the one built into EKS, only approve the CSR if those addresses still belong to the instance.

If a node's public IP changes after the kubelet files the CSR, the approver never approves it. One way this happens is when [kubeip](https://github.com/doitintl/kubeip) attaches a static IP to a node a few seconds after it boots. The kubelet then waits 15 minutes before giving up and filing a new CSR. That wait is hardcoded in client-go and can't be configured. Until it's over, the node has no serving certificate, so:

- `kubectl logs`, `exec` and `port-forward` fail with `remote error: tls: internal error`
- anything that talks to the kubelet API, such as monitoring agents, fails

A denied CSR ends the kubelet's wait right away. The kubelet then files a new CSR built from the node's current addresses, and the approver approves it. This tool denies CSRs that are stuck, so the node gets a certificate once its new address shows up on the Node object, not 15 minutes later.

It never approves anything. Approval is left to the cluster's own approver.

## Rule

On every pass, a CSR is denied when all of these are true:

- its signer is `kubernetes.io/kubelet-serving`
- it has no `Approved`, `Denied` or `Failed` condition
- its requester is a node (`system:node:<name>`)
- it has been pending for at least `--min-age` (default 60s)
- if `--node-selector` is set, the node exists and matches it

The denial uses the reason `StaleKubeletServingCSR`. Denied CSRs are garbage collected by Kubernetes after an hour.

The rule uses age, not a comparison of addresses. A CSR filed before the Node object shows the new address still matches the (stale) Node, but the approver still won't approve it. Denying by age keeps the kubelet retrying until a CSR with the right addresses goes through.

### Limiting it to some nodes

By default every node's CSRs are handled and nodes aren't looked up. Set `--node-selector` to a Kubernetes label selector to handle only matching nodes. CSRs from nodes that don't match, or no longer exist, are skipped.

For example, kubeip 2.4.0 and later label each node with `kubip_assigned` after attaching an IP, when run with `LABEL_ASSIGNED_ADDRESS=true`. To handle only those nodes:

```shell
--node-selector kubip_assigned
```

### Before running it without a selector

Without a selector, every kubelet serving CSR still pending after `--min-age` is denied. Only run it that way on clusters where something approves valid kubelet serving CSRs within that time, such as EKS. On a cluster with no approver (for example kubeadm's defaults), every serving CSR would be denied. Use `--dry-run` first to see what it would do.

## Install

```shell
helm repo add kubelet-csr-denier https://josediazgonzalez.com/kubelet-csr-denier
helm repo update
helm install kubelet-csr-denier kubelet-csr-denier/kubelet-csr-denier -n kube-system
```

To handle only nodes kubeip has attached an IP to:

```shell
helm install kubelet-csr-denier kubelet-csr-denier/kubelet-csr-denier -n kube-system \
  --set csrNodeSelector=kubip_assigned
```

### Chart values

| Value | Default | Description |
| --- | --- | --- |
| `image.repository` | `ghcr.io/josegonzalez/kubelet-csr-denier` | Image repository |
| `image.tag` | chart `appVersion` | Image tag |
| `image.pullPolicy` | `IfNotPresent` | Image pull policy |
| `interval` | `15s` | How often pending CSRs are listed |
| `minAge` | `60s` | How long a CSR must be pending before it is denied |
| `csrNodeSelector` | `""` | Only deny CSRs from nodes matching this label selector. Empty means every node |
| `dryRun` | `false` | Log the CSRs that would be denied without denying them |
| `logLevel` | `info` | `debug`, `info`, `warn` or `error` |
| `resources` | 10m CPU and 32Mi memory requested, 64Mi memory limit | Container resources |
| `nodeSelector` | `{}` | Where the denier pod runs. Not related to `csrNodeSelector` |
| `tolerations` | `[]` | Pod tolerations |
| `podAnnotations` | `{}` | Pod annotations |

### RBAC

The chart creates a ClusterRole with:

- `get` and `list` on `certificatesigningrequests`
- `update` on `certificatesigningrequests/approval`
- `approve` on the `kubernetes.io/kubelet-serving` signer, which Kubernetes requires for denying as well as approving
- `get` on `nodes`, only when `csrNodeSelector` is set

## Configuration

Each flag can also be set with an environment variable. Flags take precedence.

| Flag | Environment variable | Default | Description |
| --- | --- | --- | --- |
| `--interval` | `INTERVAL` | `15s` | How often pending CSRs are listed |
| `--min-age` | `MIN_AGE` | `60s` | How long a CSR must be pending before it is denied |
| `--node-selector` | `NODE_SELECTOR` | empty | Only deny CSRs from nodes matching this label selector |
| `--dry-run` | `DRY_RUN` | `false` | Log the CSRs that would be denied without denying them |
| `--log-level` | `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `--health-addr` | `HEALTH_ADDR` | `:8080` | Address for the `/healthz` endpoint |
| `--kubeconfig` | `KUBECONFIG` | empty | Path to a kubeconfig file. Empty means in-cluster config |

`/healthz` returns 200 while the last pass without errors is less than five intervals old, and 503 after that.

Logs are JSON on stdout.

## Running locally

```shell
go run ./cmd/kubelet-csr-denier --kubeconfig ~/.kube/config --dry-run
```

## Development

```shell
make test        # unit tests with the race detector
make cover       # unit tests, failing below 100% statement coverage
make lint        # go vet and golangci-lint
make helm-lint   # helm lint, with and without csrNodeSelector
make helm-test   # helm-unittest
make docker-build
```

## Releasing

Push a `v<semver>` tag. The release workflow:

- pushes a multi-arch image to `ghcr.io/josegonzalez/kubelet-csr-denier`, signed with cosign
- attaches linux binaries and the packaged chart to a GitHub release
- publishes the chart to the helm repo on GitHub Pages
