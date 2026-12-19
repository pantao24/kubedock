# KubeDock

> Lightweight, Kubernetes-native CI/CD platform with a visual DAG pipeline engine, real-time SSE logs, and Rolling / Blue-Green / Canary deployments.

[中文文档](./README_ZH.md)

## Why KubeDock?

- **End-to-End CI/CD in One Place**: Git trigger → parallel test/lint → rootless Kaniko image build → immutable artifact → K8s deployment & instant rollback.
- **Pure Kubernetes Native**: No Jenkins, no Tekton CRDs, no ArgoCD required. Runs CI steps as ephemeral K8s Jobs/Pods and deploys directly via `client-go`.
- **DAG Engine + Visual Pipeline Graph**: Declare step dependencies (`depends_on`) via UI form or `.pipeline.yaml`, watch live node states & streaming logs.
- **Built-in Deployment Strategies**: Rolling update, Blue-Green (instant traffic switch & rollback), and Canary (replica or Ingress weight-based).
- **Universal OCI Registry Support**: Push & inspect tags across Harbor, GHCR, Docker Hub, Aliyun ACR, Tencent TCR, and AWS ECR.

## Quick Start (Local Mock Mode — Zero K8s Needed)

```bash
# Start backend (:8080) and frontend (:3000) in local mock mode
make dev
```

Open `http://localhost:3000` to trigger a sample DAG CI/CD pipeline with parallel steps, live streaming logs, production approval gate, and Blue-Green / Canary / Rolling deployments.

## Project Layout

```text
kubedock/
├── backend/       # Go control plane, DAG scheduler, CI/CD engines, SSE hub
├── frontend/      # Next.js + Tailwind CSS visual console
├── deploy/        # Helm chart & Dockerfiles (coming in v0.3)
├── AGENTS.md      # Repository engineering standards for AI agents
└── Makefile       # Common dev / test / build targets
```

## License

[Apache-2.0](./LICENSE)
