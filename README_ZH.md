# KubeDock

KubeDock 是基于 Go、Next.js 与 Kubernetes 的开源 CI/CD 控制平面。

[English](README.md) · [贡献指南](CONTRIBUTING.md)

## 功能

- Kubernetes 原生 CI/CD：通过临时 Job 执行任务，并使用 `client-go` 部署。
- DAG 流水线引擎：并行调度、实时 SSE 日志。
- Rootless Kaniko 镜像构建与 OCI V2 Registry 集成。
- Rolling、Blue-Green、Canary 发布和快速回滚。
- GitHub、GitLab、Gitea 签名 Push Webhook。
- 组织与团队治理：重命名、合并、拆分、交接和孤儿服务雷达。
- SRE 环境目录与 Feature Swimlane。
- 支持浅色和深色主题的管理控制台。

```mermaid
flowchart LR
  Git[Git Push Webhook] --> API[Go API 与治理]
  API --> DAG[DAG 调度器]
  DAG --> Jobs[Kubernetes CI Jobs]
  Jobs --> Kaniko[Rootless Kaniko]
  Kaniko --> OCI[OCI V2 Registry]
  OCI --> CD[多策略发布与回滚]
  CD --> K8s[Kubernetes 工作负载]
  API --> SSE[实时 SSE 日志]
  UI[Next.js 控制台] <--> API
```

## 快速开始

### 本地开发（无需 Kubernetes）

```sh
make dev
```

访问 http://localhost:3000。默认可使用 Mock 引擎进行本地演示。

### Docker Compose 全栈

```sh
POSTGRES_PASSWORD=change-me docker compose up --build
```

访问 http://localhost:3000；API 位于 :8080，Registry 位于 :5001。

### Kubernetes Helm 部署

```sh
helm install kubedock ./deploy/helm/kubedock \
  --namespace kubedock --create-namespace \
  --set postgresql.password='replace-me'
```

生产环境请配置托管 PostgreSQL 或 Secret、TLS Ingress、镜像地址、备份和资源配额。Chart 默认启用轻量 PostgreSQL StatefulSet。

使用已有 Secret 时，`postgresql.existingSecret` 引用含 `password` 键的 Secret，`backend.existingSecret` 引用含 `database-url` 键的完整连接串。后者优先用于后端连接。内置数据库仍需单独配置密码或密码 Secret。通过 `ciNamespace` 设置构建命名空间。前端通过 `KUBEDOCK_BACKEND_URL` 转发同源 `/api/v1` 请求。

### 回滚与发布记录

发布记录的可选字段 `execution_mode` 标识执行模式。调用 `POST /api/v1/releases/{id}/rollback` 时传递 `X-KubeDock-User`。明确标为 `mock` 的记录只模拟回滚，真实记录需要连接集群。旧记录缺少该字段时，有集群连接就会实际部署。回滚使用历史镜像和当前环境配置，封网或负责人缺失时仍允许有权限的人员紧急回滚。当前身份头仅适用于可信演示环境。

## 开发验证

需要 Go 1.25+、Node.js 22、pnpm；Docker、Helm 和 Kubernetes 按需安装。

```sh
make test
make vet
cd frontend && pnpm build
```

更多开发约定见 [CONTRIBUTING.md](CONTRIBUTING.md)。
