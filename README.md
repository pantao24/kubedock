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

Requires Go 1.25+, Node.js 22, pnpm, and optionally Docker, Helm, and Kubernetes.

```sh
make test
make vet
cd frontend && pnpm build
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for conventions and pull request checks.
