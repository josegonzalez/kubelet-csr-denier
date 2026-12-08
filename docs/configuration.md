# Configuration

Each flag can also be set with an environment variable. Flags take precedence.
The Helm chart passes its values as flags; see the
[chart values](../charts/kubelet-csr-denier/README.md) for the mapping.

| Flag | Environment variable | Default | Chart value | Description |
| --- | --- | --- | --- | --- |
| `--interval` | `INTERVAL` | `15s` | `interval` | How often pending CSRs are listed |
| `--min-age` | `MIN_AGE` | `60s` | `minAge` | How long a CSR must be pending before it is denied |
| `--node-selector` | `NODE_SELECTOR` | empty | `csrNodeSelector` | Only deny CSRs from nodes matching this label selector. Empty means every node |
| `--dry-run` | `DRY_RUN` | `false` | `dryRun` | Log the CSRs that would be denied without denying them |
| `--log-format` | `LOG_FORMAT` | `logfmt` | `log.format` (`json`) | `logfmt` or `json` |
| `--log-level` | `LOG_LEVEL` | `info` | `log.level` | `debug`, `info`, `warn` or `error` |
| `--health-probe-bind-address` | `HEALTH_PROBE_BIND_ADDRESS` | `:8081` | `healthProbeBindAddress` | Address for `/healthz` and `/readyz` |
| `--kubeconfig` | `KUBECONFIG` | empty | none | Path to a kubeconfig file. Empty means in-cluster config |

`--node-selector` takes any Kubernetes label selector, for example
`kubip_assigned` or `role in (edge),zone!=a`. An invalid selector is a startup
error.

## Probes

- `/healthz` returns 200 while the last pass without errors is less than five
  intervals old (or, before the first pass, within five intervals of startup),
  and 503 after that.
- `/readyz` returns 200 once a pass has finished without errors.

## Running locally

```sh
go run ./cmd/kubelet-csr-denier --kubeconfig ~/.kube/config --dry-run
```
