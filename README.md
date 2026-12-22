<div align="center">

# KubeDock

**Production-Grade, Open-Source Kubernetes-Native CI/CD & Multi-Cluster Operations Platform**

[![Go](https://img.shields.io/badge/Go-1.25+-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev/)
[![Next.js](https://img.shields.io/badge/Next.js-15-000000?style=flat-square&logo=nextdotjs&logoColor=white)](https://nextjs.org/)
[![Kubernetes](https://img.shields.io/badge/Kubernetes-client--go-326CE5?style=flat-square&logo=kubernetes&logoColor=white)](https://kubernetes.io/)
[![License](https://img.shields.io/badge/License-Apache--2.0-10B981?style=flat-square)](LICENSE)

[**Live Product Showcase**](https://pantao24.github.io/kubedock/) · [**中文文档**](README_ZH.md) · [**Contributing**](CONTRIBUTING.md)

</div>

---

KubeDock is an open-source, Kubernetes-native CI/CD and cluster operations control plane built with **Go, Next.js, PostgreSQL, and `client-go`**. Designed for small-to-medium engineering organizations, it unifies pipelines, deployments, drift reconciliation, cluster CRUD, live logs, Web Exec terminals, and team governance into one lightweight, audited platform.

## Product Screenshots

> Captured directly from a live KubeDock instance connected to Kubernetes (`client-go`) and PostgreSQL 16.

| Cluster Telemetry Dashboard | Interactive Web Exec Shell (`xterm.js`) |
| :---: | :---: |
| ![Cluster Dashboard](docs/assets/cluster-dashboard.png) | ![Pod Web Exec Terminal](docs/assets/pod-exec-terminal.png) |
| **Live SSE Pod Log Streaming** | **Bidirectional Drift Detection & 4-Layer Topology** |
| ![Pod Live Logs](docs/assets/pod-live-logs.png) | ![App Drift & Topology](docs/assets/app-workbench.png) |

## Capabilities

- **Kubernetes-Native CI/CD**: Pure Go DAG engine with cycle detection and parallel stages, ephemeral K8s Jobs for rootless Kaniko builds, and OCI V2 registry integration.
- **Multi-Strategy CD & Instant Rollback**: Rolling, Blue-Green, and Canary traffic-isolated rollouts with per-environment serialization locks and emergency rollback.
- **Lens-Style Multi-Cluster Operations**: Visual CPU/Memory/Pod telemetry, YAML template Apply, structured ConfigMap/Secret/PVC CRUD, online YAML editing, typed-name delete confirmation, and `kube-system` write guardrails.
- **Audited Web Exec Shell & Live SSE Logs**: Embedded `xterm.js` over WebSocket SPDY with 30s single-use tickets, auto `bash`/`sh` fallback, 15m idle disconnect, and live SSE streaming logs (container switcher, timestamps, previous crash logs, keyword highlight, `.log` download).
- **Bidirectional Drift Reconciliation**: Detect live `OutOfSync` differences and reconcile either from platform config (**Sync**) or adopt live cluster state (**Adopt**), paired with an `Ingress → Service → Deployment → Pod` topology view.
- **Enterprise Org Governance**: Department/team rename, merge, split, offboarding handover wizard, orphan service radar, P0 multi-approver release gates, freeze windows, and full audit logs.
- **Git Webhooks & Feature Swimlanes**: Signed GitHub/GitLab/Gitea push webhooks, SRE environment catalog with per-env quotas, and isolated parallel development swimlanes.

## Architecture

```mermaid
flowchart LR
  Git[Git push webhook] --> API[Go control plane & RBAC/audit]
  API --> DAG[DAG scheduler]
  DAG --> Jobs[Kubernetes CI Jobs]
  Jobs --> Kaniko[Rootless Kaniko]
  Kaniko --> OCI[OCI V2 registry]
  OCI --> CD[Rolling / Blue-Green / Canary]
  CD --> K8s[Multi-cluster Kubernetes]
  K8s <--> Ops[Drift sync / SSE live logs / SPDY Web Exec]
  UI[Next.js 15 console] <--> API
  UI <--> Ops
```

## Quickstart

### Local development (no Kubernetes required)

```sh
make dev
```

Open http://localhost:3000. The backend attempts to discover local PostgreSQL and Kubernetes. Local and Compose setups default to demo login. Anyone with access can impersonate an active member through a username or `X-KubeDock-User`. Use isolated development infrastructure only. Set `KUBEDOCK_DISABLE_K8S=1` to disable cluster discovery.

### Full-stack Docker Compose

Set `POSTGRES_PASSWORD` and run:

```sh
POSTGRES_PASSWORD=change-me docker compose up --build
```

Open http://localhost:3000. The API listens on :8080 and the local registry on :5001.

### Kubernetes with Helm

Helm defaults to strict authentication. Before installing, create the namespace and an existing Secret named `kubedock-auth` (or set `backend.authSecret`). Its `secret-key` must be a stable high-entropy value of at least 32 bytes. Its `password-hashes` must be a JSON object mapping active member usernames to bcrypt hashes. Bootstrap the initial administrator using the username `zhangwei`. Back up the key separately and reuse it on upgrades. Configure TLS and `backend.allowedOrigins` (default `https://<ingress.host>`). See the [setup example](README_ZH.md#kubernetes-helm-部署).

Outside Helm, set `KUBEDOCK_DEMO_AUTH=false`, `KUBEDOCK_SECRET_KEY`, `KUBEDOCK_PASSWORD_HASHES` and `KUBEDOCK_ALLOWED_ORIGINS`. The built-in demo encryption key is public and suitable only for fictitious credentials. The API uses `POST /api/v1/auth/login` with JSON fields `username` and `password`, `GET /api/v1/auth/me` and `POST /api/v1/auth/logout`. Use a single backend replica. Sessions expire after eight hours or a restart.

```sh
helm install kubedock ./deploy/helm/kubedock \
  --namespace kubedock --create-namespace \
  --set postgresql.password='replace-me'
```

For production, configure a managed PostgreSQL DSN/Secret, TLS ingress, image references, backups, and resource sizing. The chart installs a small PostgreSQL StatefulSet by default.

## Development and checks

Requires Go 1.25+, Node.js 22+, pnpm, and optionally Docker, Helm, and Kubernetes.

```sh
make test
make vet
cd frontend && pnpm build
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for conventions and pull request checks.
