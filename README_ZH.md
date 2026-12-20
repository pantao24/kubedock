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

访问 http://localhost:3000。后端默认启用演示登录，并会尝试连接本地数据库和 Kubernetes。仅在隔离的开发环境使用演示模式。如需完全离线演示，启动前设置 `KUBEDOCK_DISABLE_K8S=1` 和 `KUBEDOCK_DISABLE_DB=1` 并取消设置 `DATABASE_URL`。

### Docker Compose 全栈

```sh
POSTGRES_PASSWORD=change-me docker compose up --build
```

访问 http://localhost:3000；API 位于 :8080，Registry 位于 :5001。

### 登录与密钥

- 本地和 Compose 默认 `KUBEDOCK_DEMO_AUTH=true`。演示账号可以仅凭用户名登录，也可以通过 `X-KubeDock-User` 切换到任一在职账号，包括平台管理员。请勿将演示端口暴露到公网。
- 生产环境设置 `KUBEDOCK_DEMO_AUTH=false`，通过 `KUBEDOCK_PASSWORD_HASHES` 提供从成员用户名到 bcrypt 哈希的 JSON 对象。只有哈希和在职账号都存在时才能登录。新增账号或修改密码后更新配置并重启后端。移除成员时同步移除对应的哈希，防止用户名复用。
- `KUBEDOCK_SECRET_KEY` 请使用独立生成的高熵随机值，严格模式要求至少 32 字节。务必随备份安全保管。数据库快照中的应用签名密钥、仓库密码、通知地址使用 AES-256-GCM 加密。首次加载旧版快照时自动迁移，密钥错误时启动会失败。演示模式缺省密钥是公开的固定值，只适合虚构数据。演示库与生产库应分开。
- 前端默认使用同源 `/api/v1`。使用 HTTPS，按需通过 `KUBEDOCK_ALLOWED_ORIGINS` 配置逗号分隔的完整来源。开发环境默认仅允许 `http://localhost:3000` 和 `http://127.0.0.1:3000`。严格模式默认设置 Secure Cookie。仅在隔离的 HTTP 测试环境才考虑设置 `KUBEDOCK_COOKIE_SECURE=false`。
- 客户端请求 `POST /api/v1/auth/login` 并提交 `{"username":"账号","password":"密码"}`。登录成功后携带 `kubedock_session` Cookie 调用 API。`GET /api/v1/auth/me` 返回用户和 `demo_auth_enabled`，未登录时返回 401 和模式标志。`POST /api/v1/auth/logout` 注销会话。会话保存在单个后端进程内，8 小时或重启后失效。
- 通知默认拒绝内网、回环、链路本地地址和重定向。只有确需投递到受信内网时才开启 `KUBEDOCK_ALLOW_PRIVATE_WEBHOOKS=true`。镜像仓库默认使用 HTTPS，本机开发可使用 `localhost:5001`。Git Webhook 对最近 512 次有效推送按应用、提供商、投递编号和正文摘要去重，历史列表保留 100 条。

### Kubernetes Helm 部署

Chart 默认关闭演示登录。首次安装前在目标命名空间创建 `backend.authSecret` 指定的 Secret，默认名为 `kubedock-auth`。以下示例在本地安全目录生成初始管理员的 bcrypt 哈希和独立的快照密钥。请在已有命名空间中执行，升级时复用原有密钥。

```sh
umask 077
openssl rand -hex 32 | tr -d '\n' > secret-key
htpasswd -nBC 12 zhangwei | python3 -c 'import json,sys; print(json.dumps(dict([sys.stdin.read().strip().split(":", 1)])))' > password-hashes
kubectl -n kubedock create secret generic kubedock-auth --from-file=secret-key --from-file=password-hashes
```

默认允许来源为 `https://<ingress.host>`，也可通过 `backend.allowedOrigins` 设置。请为控制台配置对应域名和 TLS。

```sh
helm install kubedock ./deploy/helm/kubedock \
  --namespace kubedock --create-namespace \
  --set postgresql.password='replace-me'
```

生产环境请配置托管 PostgreSQL 或 Secret、TLS Ingress、镜像地址、备份和资源配额。Chart 默认启用轻量 PostgreSQL StatefulSet。

使用已有 Secret 时，`postgresql.existingSecret` 引用含 `password` 键的 Secret，`backend.existingSecret` 引用含 `database-url` 键的完整连接串。后者优先用于后端连接。内置数据库仍需单独配置密码或密码 Secret。通过 `ciNamespace` 设置构建命名空间。前端通过 `KUBEDOCK_BACKEND_URL` 转发同源 `/api/v1` 请求。

### 回滚与发布记录

发布记录的可选字段 `execution_mode` 标识执行模式。调用 `POST /api/v1/releases/{id}/rollback` 时携带登录 Cookie。明确标为 `mock` 的记录只模拟回滚，真实记录需要连接集群。旧记录缺少该字段时，有集群连接就会实际部署。回滚使用历史镜像和当前环境配置，封网或负责人缺失时仍允许有权限的人员紧急回滚。

## 开发验证

需要 Go 1.25+、Node.js 22、pnpm；Docker、Helm 和 Kubernetes 按需安装。

```sh
make test
make vet
cd frontend && pnpm build
```

更多开发约定见 [CONTRIBUTING.md](CONTRIBUTING.md)。
