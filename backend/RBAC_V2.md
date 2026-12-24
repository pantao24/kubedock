# KubeDock RBAC V2 授权与审批 API

本文覆盖 Wave 1B 和 Wave 2。路径统一加 `/api/v1`。沿用登录会话、演示身份头与原有 CSRF 约束。时间为 RFC 3339，ID 为数字，错误体为 `{"error":"中文说明"}`。未登录返回 401，权限不足返回 403，校验失败、重复投票或非法状态迁移返回 400。POST 决策成功只表示服务器接受了决策，须再读取返回工单的 `status` 和 `message`。

## 路由及返回值

| 方法及相对路径 | 请求 | 成功响应 |
|---|---|---|
| GET /rbac/catalog | 无 | 200 `{permissions: PermissionItem[]}` |
| GET /roles | 无 | 200 `{roles: RoleDefinition[]}` |
| POST /roles | RoleInput | 201 RoleDefinition |
| PUT /roles/{code} | RoleInput，code 可省略 | 200 RoleDefinition |
| DELETE /roles/{code} | 无 | 204 |
| PUT /members/{id}/role | `{role_code:string}` | 200 TeamMember |
| GET /clusters/{id}/permissions | 无 | 200 ClusterPermissionSummary |
| GET /approval-policies | 无 | 200 `{policies: ApprovalPolicyRule[]}` |
| POST /approval-policies | PolicyInput | 201 ApprovalPolicyRule |
| PUT /approval-policies/{id} | PolicyInput 全量替换 | 200 ApprovalPolicyRule |
| DELETE /approval-policies/{id} | 无 | 204 |
| POST /change-requests | ScaleInput 或 Wave 2 变更 | 201 ChangeRequest |
| GET /change-requests | 可选 `?status=pending` 等单一状态 | 200 `{change_requests: ChangeRequest[]}`，ID 降序 |
| POST /change-requests/{id}/decide | VoteInput | 200 ChangeRequest |
| POST /change-requests/{id}/retry | 空请求体 | 200 ChangeRequest |

目录、角色列表和本人集群权限对登录用户可读。角色修改要求 `role:define`，分配要求 `role:assign`，新增成员同时要求 `member:manage` 和 `role:assign`。沿用 [命名空间授权接口](RBAC.md)，管理权限为 `grant:manage`。策略列表和写入均要求 `approval_policy:manage`。平台管理员可见全部工单，其他人仅可见本人发起、候选或已投票的工单。身份取自会话，请勿提交 actor。

## TypeScript

```ts
type ActionState = "allow" | "approve" | "deny"
type ActionCode = string // GET /rbac/catalog 返回的 code
type Rules = Partial<Record<ActionCode, ActionState>>
type PermissionItem = {
  code: ActionCode
  group: "apps" | "resources" | "cluster_ops" | "governance"
  group_label: string
  label: string
  description: string
  supports_approve: boolean
}
type RoleInput = {
  code: string
  name: string
  description: string
  rules: Rules
  prod_rules: Rules
}
type RoleDefinition = RoleInput & {
  permissions: string[]
  all_namespaces: boolean
  is_builtin: boolean
  created_at: string
  updated_at: string
}
type PolicyDecision = {
  decision: ActionState
  reason: string
  policy_id: number // 0 表示无匹配策略
  policy_name: string
  expires_at: string | null
}
type NamespaceCapabilities = {
  namespace: string
  env_tier: "prod" | "nonprod" | "system"
  sources: string[]
  actions: Record<string, PolicyDecision>
  can_read: boolean
  can_logs: boolean
  can_exec: boolean
  can_edit_config: boolean
  can_workload_ops: boolean
  can_apply_delete: boolean
  expires_at: string | null
}
type ClusterPermissionSummary = {
  cluster_id: number
  cluster_name: string
  actor: string
  role_code: string
  role_name: string
  permissions: string[]
  is_cluster_admin: boolean
  all_namespaces: boolean
  namespaces: Record<string, NamespaceCapabilities>
}
type PolicyInput = {
  code: string
  name: string
  description: string
  action: "resource:scale" | "release:deploy" | "resource:exec" | "resource:edit_compute" | "resource:edit_env" | "resource:configmap_write"
  env_tier: "prod" | "nonprod" | "all"
  app_tier: "P0" | "P1" | "P2" | "all"
  min_decision: "allow" | "approve"
  mode: "any" | "all"
  approver_sources: ("primary_owner" | "backup_owner" | "team_lead" | "platform_admin")[]
  explicit_approvers: string[] // 在职成员 username
  forbid_self_approve: boolean
  timeout_hours: number
  block_during_freeze: boolean
  notify_enabled: boolean
  enabled: boolean
}
type ApprovalPolicyRule = PolicyInput & { id: number, updated_at: string }
type ScaleInput = {
  kind: "prod_scale"
  cluster_id: number
  namespace: string
  resource_kind: "Deployment"
  resource_name: string
  app_code?: string
  target_replicas: number
  reason: string
}
type VoteInput = { decision: "approve" | "reject", comment: string }
type ChangeVote = VoteInput & { voter_id: number, username: string, created_at: string }
type ChangeStatus = "pending" | "executing" | "rejected" | "blocked_freeze"
  | "stale" | "succeeded" | "failed"
type ChangeRequest = Required<ScaleInput> & {
  id: number
  status: ChangeStatus
  message: string
  requester_id: number
  requester: string
  env_code: string
  base: { uid: string, resource_version: string, replicas: number, app: string, managed: boolean }
  base_replicas: number
  desired_replicas: number
  policy: ApprovalPolicyRule
  candidate_ids: number[]
  votes: ChangeVote[]
  created_at: string
  expires_at: string
  updated_at: string
}
```

## 角色配置和判定

目录按应用交付 9、资源操作 16、集群运维 9、平台治理 14 分组。前端直接按目录顺序渲染。新建角色与策略代码均匹配 `^[a-z][a-z0-9_-]{1,31}$`。编辑角色不可改代码。平台管理员不可编辑，内置角色不可删除。

- `rules` 存全局和非生产规则。`prod_rules` 是独立的生产规则，只接受 `resource:*`、`release:deploy`、`release:rollback`、`cluster:yaml_apply`、`cluster:drift_sync`、`cluster:drift_adopt`。这些动作在生产不会继承非生产值。其余动作只写 `rules`。
- 两张表都必须提交，空表用 `{}`。缺项不提供授权来源，全部缺失默认拒绝。显式 deny 阻止临时授权覆盖。各来源取最严格结果，deny 高于 approve，高于 allow。未改动的缺项请原样保留，不要批量写入显式 deny。
- `permissions` 只投影 `rules` 中直接允许的代码。写请求携带旧权限列表会被拒绝。V1 快照保留已有角色、成员、授权及期限，按原有环境拆分，旧 cluster:admin 仅迁移集群范围与已有能力。存量自定义权限不会自动获得新审批权。新安装使用 V2 内置模板。
- 只有目录中支持审批的动作可设置 approve。生产资源变更走工单，生产发布走原流水线审批。非生产强审当前阻断。
- 默认策略为 `prod_scale_p0`、`prod_scale_default`、`prod_release_p0`、`prod_release_default`。同动作、环境、等级只能启用一条。匹配先取强制审批，再优先精确应用等级和精确环境。角色 approve 仍需审批，缺少匹配策略时拒绝。策略需至少一个来源或明确账号，超时为 1 至 8760 小时。
- 命名空间 actions 包含 16 个资源动作及 `cluster:yaml_apply`。布尔字段用于旧页面，组合动作只有全部可直接执行才为真。新页面依据具体动作显示“执行”“申请变更”或“不可用”。管理员也受强审和系统保护限制。共享空间只展示能验证应用归属的 Deployment，其他无法确定归属的资源保守隐藏。服务端按具体对象再次检查。

## 生产扩缩容

```json
{
  "kind": "prod_scale",
  "cluster_id": 2,
  "namespace": "prod-trade",
  "resource_kind": "Deployment",
  "resource_name": "order-api-blue",
  "target_replicas": 6,
  "reason": "晚高峰容量保障"
}
```

资源名使用线上真实名称，蓝绿发布须指定当前活动颜色。副本数为 0 到 100 的整数，必须与当前值不同。非管理员须命中应用环境绑定并通过受管标签校验。申请冻结 UID、版本、当前副本数、平台期望副本数、审批规则、候选成员 ID 和过期时间。差异展示用 `base_replicas → target_replicas`。申请理由及审批意见请勿填写敏感信息。

候选人须在职且具备 `change:approve`，按成员 ID 去重。拒绝即结束，会签要求全部候选人通过。达到票数后在同一事务内进入 executing，随后同步执行。超时工单拒绝新投票和重试，页面可根据 expires_at 标记过期。blocked_freeze 和 failed 可由申请人、候选人或平台管理员在过期前重试。stale 必须重新提交。发布审批仍通过 `POST /runs/{id}/steps/{stepKey}/approve`，使用 `release:approve`，仅匹配生产部署依赖链和制品版本的签署可放行。

PostgreSQL 启动时自动应用 `000002_change_requests.up.sql`。事务行锁和唯一票约束防止重复决定。部署写入共享应用环境与实际对象锁，数据库模式另有 PostgreSQL 咨询锁。执行前复核策略、权限、封网、UID 与副本数，用当前资源版本条件更新。成功后刷新平台副本数和 LiveYAML，记录申请人、最终签署人、时间及工单 ID。启动时对 executing 工单核对集群标记，无法确认时不重放写入。集群不可访问时保留待对账状态。设置 `KUBEDOCK_DISABLE_DB=1` 使用进程内工单存储，进程退出后数据不保留。

## Wave 2 生产资源工单

沿用 `POST /api/v1/change-requests`。每种工单都提交 `kind`、`cluster_id`、`namespace`、`reason`，可使用 `resource_kind` 和 `resource_name`，或使用表中的资源名字段。分别为所需动作配置启用的审批策略。要使直接写入口强制审批，可将策略的 `min_decision` 设为 `approve`。

| 工单类型 | 对应动作 | 目标字段 | 额外字段 |
|---|---|---|---|
| `prod_exec` | `resource:exec` | `pod` 或 `resource_name` | `container` |
| `prod_edit_compute` | `resource:edit_compute` | `deployment` 或 `resource_name` | `container`、`cpu_request`、`cpu_limit`、`memory_request`、`memory_limit` |
| `prod_edit_env` | `resource:edit_env` | `deployment` 或 `resource_name` | `container`、`env_vars`（Kubernetes EnvVar 数组，使用 `name`、`value` 或 `valueFrom`） |
| `prod_configmap_write` | `resource:configmap_write` | `name` 或 `resource_name` | `data`（字符串到字符串的映射） |

计算配额使用 Kubernetes Quantity 字符串，空值删除对应 CPU 或内存配置。工单返回 `write_base.compute` 供前后对比。环境变量数组替换目标容器的显式变量列表。工单响应仅展示变量名称，值及来源均隐藏。ConfigMap 更新替换 `data`，并保留其他字段。工单返回 `write_base.keys` 和 `config_keys` 供前后对比，响应省略配置值。部署及配置映射写入以申请时的 UID 和版本为条件，失效需重新申请。

终端审批通过后返回 `exec_until`。申请人在 30 分钟内可使用同一集群、命名空间、Pod 和容器申请一次性票据，且当前授权必须仍有效。Pod 重建后需要重新申请。签发 Web Exec 票据时，如依赖审批放行，票据响应同时返回 `exec_until`。审批阻断时 HTTP 403 返回 `approval_required: true`、`error`、`code: "approval_required"`、`kind`、`policy` 和 `create_path`。

开启 `notify_enabled` 后，启用且订阅审批事件的渠道可收到待审批、批准、驳回和执行结果。事件分别为 `approval_required`、`approval_approved`、`approval_rejected`、`approval_execution_succeeded`、`approval_execution_failed`。订阅 `approval_required` 的渠道接收完整生命周期。严格模式下演示审批决定路由返回 HTTP 403。
