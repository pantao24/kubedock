# Contributing

## Development setup

Install Go 1.25+, Node.js 22, pnpm, and optionally Docker and Kubernetes. Clone the repository, then run `make dev` for local mock mode. Do not place credentials in source control; use environment variables or Kubernetes Secrets.

## Engineering conventions

- Keep the DAG package cluster-agnostic; CI and CD implementations remain behind their engine interfaces.
- Keep provider-specific behavior in provider adapters, not core orchestration.
- Put PostgreSQL schema changes in `backend/internal/db/migrations/`.
- Serialize active releases per application and environment.
- Never log plaintext Git, registry, webhook, or Kubernetes credentials.

## Verification

- Backend: `cd backend && go test -race ./... && go vet ./...`.
- Frontend: `cd frontend && pnpm build`.
- DAG changes: `cd backend && go test ./internal/engine/dag/...`.
- Container/chart changes: build the Dockerfiles and run `helm lint deploy/helm/kubedock` when available.

## Pull requests

Keep changes focused, add or update tests, describe user-visible behavior and operational impacts, and include verification output. Update API or schema documentation when contracts change. Do not commit secrets or generated build artifacts.
