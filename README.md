# KubeDock

KubeDock is an open-source, Kubernetes-native CI/CD control plane built with Go and Next.js.

[中文文档](README_ZH.md) · [Contributing](CONTRIBUTING.md)

## Capabilities

- Pure Kubernetes native CI/CD using ephemeral Jobs and direct `client-go` deployments.
- DAG pipeline engine with parallel scheduling and live SSE logs.
- Rootless Kaniko builds and OCI V2 registry integration.
- Rolling, Blue-Green, and Canary releases with rollback.
- GitHub, GitLab, and Gitea signed push webhooks.
- Organization and team governance: rename, merge, split, handover, and orphan radar.
- SRE environment catalog and feature swimlanes.
- Responsive console with light and dark themes.

```mermaid
flowchart LR
  Git[Git push webhook] --> API[Go API and governance]
  API --> DAG[DAG scheduler]
  DAG --> Jobs[Kubernetes CI Jobs]
  Jobs --> Kaniko[Rootless Kaniko]
  Kaniko --> OCI[OCI V2 registry]
  OCI --> CD[Rolling / Blue-Green / Canary]
  CD --> K8s[Kubernetes workloads]
  API --> SSE[Live SSE logs]
  UI[Next.js console] <--> API
```

## Quickstart

### Local development (no Kubernetes required)

```sh
make dev
```

Open http://localhost:3000. The backend uses local mock engines unless configured for live infrastructure.

### Full-stack Docker Compose

Set `POSTGRES_PASSWORD` and run:

```sh
POSTGRES_PASSWORD=change-me docker compose up --build
```

Open http://localhost:3000. The API listens on :8080 and the local registry on :5001.

### Kubernetes with Helm

```sh
helm install kubedock ./deploy/helm/kubedock \
  --namespace kubedock --create-namespace \
  --set postgresql.password='replace-me'
```

For production, configure a managed PostgreSQL DSN/Secret, TLS ingress, image references, backups, and resource sizing. The chart installs a small PostgreSQL StatefulSet by default.

## Development and checks

Requires Go 1.25+, Node.js 22, pnpm, and optionally Docker, Helm, and Kubernetes.

```sh
make test
make vet
cd frontend && pnpm build
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for conventions and pull request checks.
