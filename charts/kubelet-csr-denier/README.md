# kubelet-csr-denier

![Version: 0.1.0](https://img.shields.io/badge/Version-0.1.0-informational?style=flat-square) ![Type: application](https://img.shields.io/badge/Type-application-informational?style=flat-square) ![AppVersion: 0.1.0](https://img.shields.io/badge/AppVersion-0.1.0-informational?style=flat-square)

Denies kubelet serving CSRs that have been pending too long, so the kubelet files a new one right away.

**Homepage:** <https://github.com/josegonzalez/kubelet-csr-denier>

## Prerequisites

- A cluster where something approves valid `kubernetes.io/kubelet-serving` CSRs (EKS does), or a `csrNodeSelector` limiting the denier to nodes where one does
- Helm 3 or later

## Installing the chart

```sh
helm repo add kubelet-csr-denier https://josediazgonzalez.com/kubelet-csr-denier
helm install kubelet-csr-denier kubelet-csr-denier/kubelet-csr-denier \
  --namespace kube-system
```

To handle only nodes [kubeip](https://github.com/doitintl/kubeip) has attached an IP to (kubeip 2.4.0+ with `LABEL_ASSIGNED_ADDRESS=true`):

```sh
helm install kubelet-csr-denier kubelet-csr-denier/kubelet-csr-denier \
  --namespace kube-system --set csrNodeSelector=kubip_assigned
```

## Documentation

See the repository [docs](../../docs/README.md) for installation, configuration,
design, and troubleshooting guides.

## Values

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| image.repository | string | `"ghcr.io/josegonzalez/kubelet-csr-denier"` | Image repository, published to the GitHub Container Registry (`ghcr.io/<owner>/<repo>`). |
| image.tag | string | `""` | Image tag; defaults to the chart appVersion when empty. |
| image.pullPolicy | string | `"IfNotPresent"` | Image pull policy. |
| imagePullSecrets | list | `[]` | Image pull secrets for the pod. |
| nameOverride | string | `""` | Override the chart name used in resource names and labels. |
| fullnameOverride | string | `""` | Override the full resource name. |
| interval | string | `"15s"` | How often pending CSRs are listed. |
| minAge | string | `"60s"` | How long a kubelet serving CSR must be pending before it is denied. |
| csrNodeSelector | string | `""` | Only deny CSRs from nodes matching this label selector, for example `kubip_assigned` for nodes kubeip has attached an IP to. Empty = every node, and nodes are not looked up. |
| dryRun | bool | `false` | Log the CSRs that would be denied without denying them. |
| log.format | string | `"json"` | Log format: one of logfmt (local), json (Datadog). |
| log.level | string | `"info"` | Log level: one of debug, info, warn, error. |
| rbac.create | bool | `true` | Create the ClusterRole and binding the denier needs. |
| serviceAccount.create | bool | `true` | Create the ServiceAccount. |
| serviceAccount.name | string | `""` | ServiceAccount name; defaults to the full resource name. |
| serviceAccount.annotations | object | `{}` | ServiceAccount annotations. |
| healthProbeBindAddress | string | `":8081"` | Health probe listen address. |
| resources | object | `{"limits":{"memory":"64Mi"},"requests":{"cpu":"10m","memory":"32Mi"}}` | Pod resources. |
| podAnnotations | object | `{}` | Extra pod annotations. |
| podLabels | object | `{}` | Extra pod labels. |
| nodeSelector | object | `{}` | Node selector for the denier pod. Not related to csrNodeSelector. |
| tolerations | list | `[]` | Tolerations for the denier pod. |
| affinity | object | `{}` | Affinity rules for the denier pod. |
| securityContext | object | restricted: runAsNonRoot, uid 65532, RuntimeDefault seccomp | Pod security context. |
| containerSecurityContext | object | no privilege escalation, read-only root filesystem, all capabilities dropped | Container security context. |

## Maintainers

| Name | Email | Url |
| ---- | ------ | --- |
| josegonzalez |  |  |

## Source Code

* <https://github.com/josegonzalez/kubelet-csr-denier>

