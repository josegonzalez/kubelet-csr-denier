# Troubleshooting

## Logs

| Message | Level | Meaning |
| --- | --- | --- |
| `starting` | info | Startup, with the effective interval, min age, node selector and dry-run setting. |
| `denied CSR` | info | A stuck CSR was denied. |
| `would deny CSR (dry run)` | info | Dry-run: a CSR would have been denied. |
| `skipping CSR from node that is missing or not matching the selector` | debug | `--node-selector` is set and the CSR's node doesn't match it or no longer exists. |
| `pass failed` | error | Listing CSRs, getting a node, or denying a CSR failed. The error is included. |
| `stopped` | info | Clean shutdown. |

## CSR conditions

Denied CSRs carry a `Denied` condition with the reason `StaleKubeletServingCSR`
and a message naming the node and how long the CSR was pending:

```sh
kubectl get csr
kubectl get csr <name> -o jsonpath='{.status.conditions}'
```

## Common situations

- **Every kubelet serving CSR is denied.** Nothing in the cluster approves
  valid kubelet serving CSRs within `minAge`. Run an approver, raise `minAge`,
  or limit the denier with `csrNodeSelector`.
- **A node still has no serving certificate.** After a denial, the kubelet
  files a new CSR from the Node's current addresses. If the Node object has not
  picked up the new address yet, that CSR is stuck too and is denied in turn.
  This repeats until the Node shows the new address.
- **CSRs from some nodes are never denied.** With `csrNodeSelector` set, CSRs
  from nodes that don't match it, or no longer exist, are skipped. Run with
  `log.level=debug` to see each skip.
- **`pass failed` with a forbidden error.** The ClusterRole is missing a rule.
  With `rbac.create=false`, grant the rules listed in
  [installation](installation.md#rbac).
- **`/healthz` returns 503.** No pass has succeeded in five intervals. Check
  the `pass failed` errors.
