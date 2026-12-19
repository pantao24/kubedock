# KubeDock — Repository Engineering Guide (AGENTS.md)

## Overview
KubeDock is an open-source, Kubernetes-native CI/CD platform built with **Go (backend)** and **Next.js + Tailwind CSS (frontend)**.

Full architecture and design docs live in the Obsidian vault:
`/Users/pan/Desktop/Obsidian/知识库/服务发布平台/`

## Architecture Principles
1. **Strict Engine Boundaries**:
   - `backend/internal/engine/dag`: Pure DAG validation (cycle detection, topological layering) and parallel execution scheduler. Must remain cluster-agnostic and thoroughly unit-tested (`go test ./internal/engine/dag/...`).
   - `backend/internal/engine/ci`: `StepRunner` interface (`mock` for local zero-K8s dev; `k8sjob` for Kaniko/BuildKit K8s Jobs).
   - `backend/internal/engine/cd`: `Deployer` interface (`mock` for local dev; `k8s` for `client-go` Rolling / Blue-Green / Canary deployments and rollback).
   - `backend/internal/provider`: Pluggable Git (`github`/`gitlab`/`gitea`), Registry (OCI V2 via `go-containerregistry` + vendor catalog adapters), and Notification adapters.
2. **Never Hardcode Vendor Logic into Core Services**: Core pipeline orchestration and release state machines only speak to interfaces.
3. **Database & Concurrency Safety**:
   - All PostgreSQL schema changes go in `backend/internal/db/migrations/`.
   - Active releases per `(app_id, env_id)` must be serialized via environment lock / partial unique index.
   - Never log plaintext secrets (`kubeconfig`, Git tokens, Registry passwords).

## Common Commands
- `make test` — Run Go unit tests (`go test -race ./...`)
- `make backend` — Run Go API server on `:8080`
- `make frontend` — Run Next.js dev server on `:3000`
- `make dev` — Run backend and frontend together in local mock mode

## Verification Checklist Before Completing Tasks
- Backend changes: run `cd backend && go test -race ./...` and `go vet ./...`.
- Frontend changes: run `cd frontend && pnpm build` (or `pnpm lint` / typecheck) and verify UI rendering in browser.
- Update relevant design notes if API contracts or database schemas change.
