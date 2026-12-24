export type WorkflowNodeType =
  | "start"
  | "approval"
  | "gateway"
  | "freeze_gate"
  | "script_task"
  | "service_task"
  | "end";

export type ServiceTaskAction =
  | "iam_temp_binding"
  | "http_webhook"
  | "notify"
  | "k8s_change"
  | "app_release";

export type FormFieldType =
  | "text"
  | "number"
  | "select"
  | "textarea"
  | "boolean"
  | "app_select"
  | "cluster_select"
  | "env_select"
  | "role_select"
  | "secret";

export interface FormField {
  key: string;
  label: string;
  type: FormFieldType | string;
  required?: boolean;
  default?: unknown;
  options?: string[];
  description?: string;
  secret?: boolean;
}

export interface NodePosition {
  x: number;
  y: number;
}

export interface ApprovalConfig {
  mode?: "any" | "all" | string;
  approvers?: string[];
  approver_groups?: string[];
  approver_roles?: string[];
  approver_sources?: string[];
  forbid_self_approve?: boolean;
  timeout_hours?: number;
  notify?: boolean;
}

export interface FreezeGateConfig {
  environment_expr?: string;
  allow_emergency_rollback?: boolean;
}

export interface ScriptTaskConfig {
  script_code?: string;
  script_version?: number;
  language?: "shell" | "python" | string;
  image?: string;
  inline_content?: string;
  cluster_id?: number;
  namespace?: string;
  timeout_sec?: number;
  params?: Record<string, string>;
  failure_policy?: "fail_and_wait_retry" | "continue" | string;
}

export interface ServiceTaskConfig {
  action: ServiceTaskAction | string;
  params?: Record<string, unknown>;
  failure_policy?: "fail_and_wait_retry" | "continue" | string;
}

export interface WorkflowNode {
  key: string;
  type: WorkflowNodeType;
  name: string;
  description?: string;
  position?: NodePosition;
  approval?: ApprovalConfig;
  freeze_gate?: FreezeGateConfig;
  script_task?: ScriptTaskConfig;
  service_task?: ServiceTaskConfig;
}

export interface WorkflowEdge {
  id?: string;
  from: string;
  to: string;
  label?: string;
  condition?: string;
  is_default?: boolean;
  priority?: number;
}

export interface WorkflowGraph {
  nodes: WorkflowNode[];
  edges: WorkflowEdge[];
}

export interface WorkflowValidationResult {
  valid: boolean;
  errors?: string[];
  topological_order?: string[];
  reachable_count: number;
}

export interface WorkflowDefinition {
  id: number;
  code: string;
  version: number;
  name: string;
  category: string;
  description: string;
  risk_level: string;
  form_schema: FormField[];
  graph: WorkflowGraph;
  sla_minutes: number;
  enabled: boolean;
  built_in: boolean;
  created_by: string;
  created_at: string;
}

export interface CreateWorkflowDefinitionRequest {
  code: string;
  name: string;
  category?: string;
  description?: string;
  risk_level?: string;
  form_schema?: FormField[];
  graph: WorkflowGraph;
  sla_minutes?: number;
  enabled?: boolean;
}

export interface TriggerBinding {
  id: number;
  trigger_event: string;
  name: string;
  priority: number;
  match_conditions: Record<string, unknown>;
  definition_code: string;
  enabled: boolean;
  created_by: string;
  updated_at: string;
}

export interface SaveTriggerBindingRequest {
  trigger_event: string;
  name: string;
  priority?: number;
  match_conditions?: Record<string, unknown>;
  definition_code: string;
  enabled?: boolean;
}

export interface TriggerResolveResult {
  matched: boolean;
  trigger_event: string;
  binding?: TriggerBinding;
  definition?: WorkflowDefinition;
  matched_conditions?: Record<string, unknown>;
  reason?: string;
}

export interface OpsScript {
  id: number;
  code: string;
  version: number;
  name: string;
  language: "shell" | "python" | string;
  image: string;
  content: string;
  params_schema: FormField[];
  timeout_sec: number;
  description: string;
  created_by: string;
  created_at: string;
}

export interface CreateOpsScriptRequest {
  code: string;
  name: string;
  language: "shell" | "python";
  image?: string;
  content: string;
  params_schema?: FormField[];
  timeout_sec?: number;
  description?: string;
}

export interface ScriptExecResult {
  script_code: string;
  script_version: number;
  language: string;
  image: string;
  mode: string;
  exit_code: number;
  external_ref: string;
  logs_text: string;
  last_output: string;
  output_json?: Record<string, unknown>;
  env_keys: string[];
  sanitized_env?: Record<string, string>;
  duration_ms: number;
}

export interface WorkflowVote {
  actor: string;
  decision: "approve" | "reject" | string;
  comment?: string;
  at: string;
}

export interface WorkflowNodeExecution {
  id: number;
  instance_id: number;
  node_key: string;
  node_type: string;
  node_name: string;
  status: string;
  assignees: string[];
  votes: WorkflowVote[];
  input?: Record<string, unknown>;
  output?: Record<string, unknown>;
  logs_text?: string;
  external_ref?: string;
  error_message?: string;
  started_at: string;
  finished_at?: string;
}

export interface WorkflowActivity {
  id: number;
  instance_id: number;
  node_key?: string;
  actor: string;
  action: string;
  content?: string;
  meta?: Record<string, unknown>;
  created_at: string;
}

export interface WorkflowInstance {
  id: number;
  ticket_no: string;
  definition_code: string;
  definition_version: number;
  trigger_event?: string;
  title: string;
  category: string;
  priority: string;
  risk_level: string;
  environment?: string;
  status: string;
  current_node_keys: string[];
  variables: Record<string, unknown>;
  requester: string;
  planned_start_at?: string;
  planned_end_at?: string;
  sla_due_at?: string;
  sla_breached: boolean;
  error_message?: string;
  created_at: string;
  updated_at: string;
  finished_at?: string;
}

export interface WorkflowInstanceDetail extends WorkflowInstance {
  definition_snapshot: WorkflowDefinition;
  node_executions: WorkflowNodeExecution[];
  activities: WorkflowActivity[];
}

export interface StartWorkflowInstanceRequest {
  definition_code?: string;
  definition_version?: number;
  trigger_event?: string;
  trigger_context?: Record<string, unknown>;
  title?: string;
  priority?: string;
  environment?: string;
  form_data?: Record<string, unknown>;
  planned_start_at?: string;
  planned_end_at?: string;
}

export interface TimedFreezeWindow {
  id: number;
  name: string;
  reason: string;
  environments: string[];
  start_at: string;
  end_at: string;
  enabled: boolean;
  allow_emergency_rollback: boolean;
  active_now: boolean;
  created_by: string;
  created_at: string;
}

export interface SaveFreezeWindowRequest {
  name: string;
  reason: string;
  environments: string[];
  start_at: string;
  end_at: string;
  enabled?: boolean;
  allow_emergency_rollback?: boolean;
}

export interface CalendarEvent {
  id: string;
  type: "freeze_window" | "planned_workflow" | "prod_release" | string;
  title: string;
  description?: string;
  environment?: string;
  status: string;
  risk_level?: string;
  actor?: string;
  start_at: string;
  end_at: string;
  ref_id?: string;
  meta?: Record<string, unknown>;
}

export interface ChangeCalendarResponse {
  start: string;
  end: string;
  global_freeze: {
    enabled: boolean;
    reason?: string;
    updated_by?: string;
    updated_at?: string;
  };
  events: CalendarEvent[];
  summary: {
    total: number;
    freeze_window_count: number;
    planned_workflow_count: number;
    prod_release_count: number;
  };
}

export const WORKFLOW_NODE_META: Record<
  WorkflowNodeType,
  { label: string; shortLabel: string; description: string; accentClass: string; badgeClass: string }
> = {
  start: {
    label: "表单发起",
    shortLabel: "Start",
    description: "收集动态表单参数并生成 CHG 单号",
    accentClass: "border-sky-500/40 bg-sky-500/10 text-sky-400",
    badgeClass: "border-sky-500/30 bg-sky-500/10 text-sky-300",
  },
  gateway: {
    label: "条件网关",
    shortLabel: "Gateway",
    description: "按顺序评估表达式条件并路由至目标分支（含默认分支）",
    accentClass: "border-indigo-500/40 bg-indigo-500/10 text-indigo-400",
    badgeClass: "border-indigo-500/30 bg-indigo-500/10 text-indigo-300",
  },
  approval: {
    label: "人工审批",
    shortLabel: "Approval",
    description: "支持或签/会签、角色/Owner 路由、转交、防自审与 SLA 超时",
    accentClass: "border-amber-500/40 bg-amber-500/10 text-amber-400",
    badgeClass: "border-amber-500/30 bg-amber-500/10 text-amber-300",
  },
  freeze_gate: {
    label: "封网门禁",
    shortLabel: "FreezeGate",
    description: "校验全局封网与定时封网窗口，命中则自动挂起等待解封",
    accentClass: "border-rose-500/40 bg-rose-500/10 text-rose-400",
    badgeClass: "border-rose-500/30 bg-rose-500/10 text-rose-300",
  },
  script_task: {
    label: "运维脚本",
    shortLabel: "Script",
    description: "在隔离 K8s Job 容器沙箱执行版本化 Shell/Python 脚本",
    accentClass: "border-emerald-500/40 bg-emerald-500/10 text-emerald-400",
    badgeClass: "border-emerald-500/30 bg-emerald-500/10 text-emerald-300",
  },
  service_task: {
    label: "平台动作",
    shortLabel: "Service",
    description: "自动调用 IAM 临时授权、K8s 变更、应用发布、Webhook 或 IM 通知",
    accentClass: "border-cyan-500/40 bg-cyan-500/10 text-cyan-400",
    badgeClass: "border-sky-500/30 bg-sky-500/10 text-sky-300",
  },
  end: {
    label: "流程结束",
    shortLabel: "End",
    description: "显式标记工单流转终态",
    accentClass: "border-slate-600/60 bg-slate-800/80 text-slate-300",
    badgeClass: "border-slate-700 bg-slate-800 text-slate-300",
  },
};

export const WORKFLOW_CATEGORIES: { value: string; label: string; badgeClass: string }[] = [
  { value: "release_approval", label: "发布审批", badgeClass: "border-sky-500/30 bg-sky-500/10 text-sky-300" },
  { value: "k8s_change", label: "K8s 变更", badgeClass: "border-indigo-500/30 bg-indigo-500/10 text-indigo-300" },
  { value: "ops_script", label: "运维脚本", badgeClass: "border-emerald-500/30 bg-emerald-500/10 text-emerald-300" },
  { value: "iam_access", label: "临时权限", badgeClass: "border-amber-500/30 bg-amber-500/10 text-amber-300" },
  { value: "general", label: "通用运维", badgeClass: "border-slate-700 bg-slate-800 text-slate-300" },
];

export const TRIGGER_EVENTS: { value: string; label: string; hint: string }[] = [
  { value: "app_release", label: "应用发布 (app_release)", hint: "CI/CD 应用发版与生产晋级" },
  { value: "k8s_prod_scale", label: "K8s 生产扩缩容 (k8s_prod_scale)", hint: "生产 Deployment 副本数调整" },
  { value: "k8s_prod_exec", label: "K8s 生产 Exec (k8s_prod_exec)", hint: "生产 Pod 限时交互终端进入" },
  { value: "k8s_prod_edit_compute", label: "K8s 配额变更 (k8s_prod_edit_compute)", hint: "生产容器 CPU/Memory 调整" },
  { value: "k8s_prod_edit_env", label: "K8s 环境变量 (k8s_prod_edit_env)", hint: "生产容器 Env 变量变更" },
  { value: "k8s_prod_configmap", label: "K8s ConfigMap (k8s_prod_configmap)", hint: "生产配置映射修改" },
  { value: "iam_temp_access", label: "IAM 临时权限 (iam_temp_access)", hint: "申请带 TTL 的临时角色绑定" },
  { value: "manual_ticket", label: "手动工单 (manual_ticket)", hint: "人工从工单池发起的通用变更" },
];

export const SERVICE_ACTIONS: { value: ServiceTaskAction; label: string; desc: string }[] = [
  { value: "iam_temp_binding", label: "签发 IAM 临时权限", desc: "自动创建带 TTL 到期时间的角色绑定" },
  { value: "app_release", label: "触发应用发布回调", desc: "唤醒 CI/CD 流水线执行部署" },
  { value: "k8s_change", label: "执行 K8s 变更回调", desc: "执行扩缩容、Exec、配额或配置变更" },
  { value: "http_webhook", label: "HTTP Webhook 调用", desc: "受 SSRF 保护的 HTTP 请求回调" },
  { value: "notify", label: "发送 IM 通知", desc: "推送结果至飞书/钉钉/企微/Slack 渠道" },
];

export const FORM_FIELD_TYPES: { value: FormFieldType; label: string }[] = [
  { value: "text", label: "单行文本 (text)" },
  { value: "textarea", label: "多行文本 (textarea)" },
  { value: "number", label: "数字 (number)" },
  { value: "select", label: "下拉单选 (select)" },
  { value: "boolean", label: "布尔开关 (boolean)" },
  { value: "app_select", label: "应用选择器 (app_select)" },
  { value: "env_select", label: "环境选择器 (env_select)" },
  { value: "cluster_select", label: "集群选择器 (cluster_select)" },
  { value: "role_select", label: "角色选择器 (role_select)" },
  { value: "secret", label: "敏感凭据/脱敏 (secret)" },
];

export const RISK_LEVEL_META: Record<string, { label: string; cls: string }> = {
  low: { label: "低风险", cls: "border-slate-700 bg-slate-800/80 text-slate-300" },
  medium: { label: "中风险", cls: "border-amber-500/30 bg-amber-500/10 text-amber-300" },
  high: { label: "高风险", cls: "border-rose-500/30 bg-rose-500/10 text-rose-300" },
  critical: { label: "极高危", cls: "border-rose-500/45 bg-rose-500/15 text-rose-300" },
};

export const PRIORITY_META: Record<string, { label: string; cls: string }> = {
  low: { label: "低", cls: "border-slate-700 bg-slate-800 text-slate-400" },
  normal: { label: "普通", cls: "border-sky-500/25 bg-sky-500/10 text-sky-300" },
  high: { label: "高", cls: "border-amber-500/30 bg-amber-500/10 text-amber-300" },
  urgent: { label: "紧急", cls: "border-rose-500/35 bg-rose-500/15 text-rose-300" },
};

export const ACTIVITY_ACTION_LABELS: Record<string, string> = {
  submitted: "发起工单",
  completed: "流程办结",
  gateway_routed: "条件网关路由",
  awaiting_approval: "进入人工审批",
  approved: "审批通过",
  rejected: "审批驳回",
  transferred: "转交审批人",
  comment: "发表评论",
  withdrawn: "撤回工单",
  freeze_blocked: "命中封网挂起",
  freeze_passed: "通过封网校验",
  freeze_resumed: "封网解除恢复执行",
  script_succeeded: "运维脚本执行成功",
  script_failed: "运维脚本执行失败",
  script_failed_continued: "脚本失败并继续",
  service_task_succeeded: "平台动作执行成功",
  service_task_failed: "平台动作执行失败",
  service_task_failed_continued: "平台动作失败并继续",
  node_failed: "节点执行失败",
  node_retried: "重试失败节点",
};

export function getCategoryMeta(category: string) {
  return (
    WORKFLOW_CATEGORIES.find((item) => item.value === category) || {
      value: category,
      label: category || "其他",
      badgeClass: "border-slate-700 bg-slate-800 text-slate-300",
    }
  );
}

export function getTriggerEventLabel(event: string) {
  return TRIGGER_EVENTS.find((item) => item.value === event)?.label || event || "未指定";
}

export function getActivityActionLabel(action: string) {
  return ACTIVITY_ACTION_LABELS[action] || action;
}

export type NodeVisualStatus = "succeeded" | "active" | "blocked" | "failed" | "pending";

export interface NodeVisualInfo {
  visual: NodeVisualStatus;
  label: string;
  execution?: WorkflowNodeExecution;
}

/**
 * Maps runtime node executions & instance current_node_keys to illuminated graph states:
 * green = completed/succeeded, cobalt blue = active/waiting_approval/running,
 * amber = blocked_by_freeze, rose = failed/rejected, neutral = pending/not yet reached.
 */
export function getNodeVisualState(
  nodeKey: string,
  instance?: Pick<WorkflowInstance, "status" | "current_node_keys"> | null,
  nodeExecutions: WorkflowNodeExecution[] = [],
): NodeVisualInfo {
  const matching = nodeExecutions.filter((ex) => ex.node_key === nodeKey);
  const latest = matching.length > 0 ? matching[matching.length - 1] : undefined;
  const isCurrent = !!instance?.current_node_keys?.includes(nodeKey);

  if (latest) {
    if (latest.status === "succeeded" || latest.status === "approved") {
      return { visual: "succeeded", label: "已完成", execution: latest };
    }
    if (latest.status === "blocked_by_freeze" || latest.status === "blocked_freeze") {
      return { visual: "blocked", label: "封网挂起", execution: latest };
    }
    if (latest.status === "failed" || latest.status === "rejected") {
      return {
        visual: "failed",
        label: latest.status === "rejected" ? "已驳回" : "执行失败",
        execution: latest,
      };
    }
    if (latest.status === "waiting_approval") {
      return { visual: "active", label: "等待审批", execution: latest };
    }
    if (latest.status === "running") {
      return { visual: "active", label: "执行中", execution: latest };
    }
  }

  if (isCurrent) {
    if (instance?.status === "blocked_by_freeze") {
      return { visual: "blocked", label: "封网挂起", execution: latest };
    }
    if (instance?.status === "failed" || instance?.status === "rejected") {
      return { visual: "failed", label: instance.status === "rejected" ? "已驳回" : "失败", execution: latest };
    }
    return {
      visual: "active",
      label: instance?.status === "waiting_approval" ? "等待审批" : "当前节点",
      execution: latest,
    };
  }

  return { visual: "pending", label: "待流转", execution: latest };
}

export interface PositionedNode {
  node: WorkflowNode;
  x: number;
  y: number;
  layer: number;
  row: number;
}

export interface GraphLayoutResult {
  nodes: PositionedNode[];
  width: number;
  height: number;
  nodeWidth: number;
  nodeHeight: number;
}

/**
 * Deterministic layered DAG layout for horizontal workflow graphs.
 * Computes topological columns (layers) and centers branching lanes cleanly.
 */
export function computeWorkflowGraphLayout(
  graph: WorkflowGraph,
  options?: { compact?: boolean },
): GraphLayoutResult {
  const compact = !!options?.compact;
  const nodeWidth = compact ? 156 : 196;
  const nodeHeight = compact ? 64 : 80;
  const colGap = compact ? 52 : 76;
  const rowGap = compact ? 22 : 34;
  const padX = compact ? 16 : 28;
  const padY = compact ? 18 : 28;

  const nodes = graph?.nodes ?? [];
  const edges = graph?.edges ?? [];
  if (nodes.length === 0) {
    return { nodes: [], width: 320, height: 140, nodeWidth, nodeHeight };
  }

  const byKey = new Map(nodes.map((n) => [n.key, n]));
  const inDegree = new Map<string, number>();
  const outgoing = new Map<string, string[]>();
  for (const n of nodes) {
    inDegree.set(n.key, 0);
    outgoing.set(n.key, []);
  }
  for (const e of edges) {
    if (!byKey.has(e.from) || !byKey.has(e.to)) continue;
    outgoing.get(e.from)!.push(e.to);
    inDegree.set(e.to, (inDegree.get(e.to) ?? 0) + 1);
  }

  const layerMap = new Map<string, number>();
  const queue: string[] = [];
  for (const n of nodes) {
    if ((inDegree.get(n.key) ?? 0) === 0 || n.type === "start") {
      if (!layerMap.has(n.key)) {
        layerMap.set(n.key, 0);
        queue.push(n.key);
      }
    }
  }
  if (queue.length === 0) {
    layerMap.set(nodes[0].key, 0);
    queue.push(nodes[0].key);
  }

  let guard = 0;
  const maxSteps = Math.max(nodes.length * nodes.length * 2, 32);
  while (queue.length > 0 && guard < maxSteps) {
    guard++;
    const curr = queue.shift()!;
    const currLayer = layerMap.get(curr) ?? 0;
    for (const next of outgoing.get(curr) ?? []) {
      const prev = layerMap.get(next);
      if (prev === undefined || currLayer + 1 > prev) {
        layerMap.set(next, Math.min(currLayer + 1, nodes.length));
        queue.push(next);
      }
    }
  }

  // Ensure disconnected nodes still receive a deterministic layer.
  let maxLayer = 0;
  for (const v of layerMap.values()) {
    if (v > maxLayer) maxLayer = v;
  }
  for (const n of nodes) {
    if (!layerMap.has(n.key)) {
      maxLayer++;
      layerMap.set(n.key, maxLayer);
    }
  }

  const columns = new Map<number, WorkflowNode[]>();
  for (const n of nodes) {
    const col = layerMap.get(n.key) ?? 0;
    const list = columns.get(col) ?? [];
    list.push(n);
    columns.set(col, list);
  }

  const sortedCols = [...columns.keys()].sort((a, b) => a - b);
  const maxRows = Math.max(...sortedCols.map((c) => columns.get(c)!.length), 1);
  const totalHeight = padY * 2 + maxRows * nodeHeight + (maxRows - 1) * rowGap;
  const totalWidth = padX * 2 + sortedCols.length * nodeWidth + Math.max(sortedCols.length - 1, 0) * colGap;

  const positioned: PositionedNode[] = [];
  sortedCols.forEach((colKey, colIndex) => {
    const colNodes = columns.get(colKey)!;
    const colHeight = colNodes.length * nodeHeight + (colNodes.length - 1) * rowGap;
    const offsetY = Math.round((totalHeight - colHeight) / 2);
    colNodes.forEach((node, rowIndex) => {
      positioned.push({
        node,
        layer: colIndex,
        row: rowIndex,
        x: padX + colIndex * (nodeWidth + colGap),
        y: offsetY + rowIndex * (nodeHeight + rowGap),
      });
    });
  });

  return {
    nodes: positioned,
    width: Math.max(totalWidth, 320),
    height: Math.max(totalHeight, compact ? 110 : 150),
    nodeWidth,
    nodeHeight,
  };
}

/**
 * Extracts initial default values from a FormField[] schema.
 */
export function buildInitialFormValues(schema: FormField[] = []): Record<string, unknown> {
  const values: Record<string, unknown> = {};
  for (const field of schema) {
    if (field.default !== undefined && field.default !== null) {
      values[field.key] = field.default;
    } else if (field.type === "boolean") {
      values[field.key] = false;
    } else if (field.type === "select" && field.options?.length) {
      values[field.key] = field.options[0];
    } else {
      values[field.key] = "";
    }
  }
  return values;
}

/**
 * Validates dynamic form values against a FormField[] schema before submission.
 */
export function validateDynamicForm(
  schema: FormField[] = [],
  values: Record<string, unknown> = {},
): { valid: boolean; errors: Record<string, string> } {
  const errors: Record<string, string> = {};
  for (const field of schema) {
    const raw = values[field.key];
    const isEmpty =
      raw === undefined ||
      raw === null ||
      (typeof raw === "string" && raw.trim() === "");

    if (field.required && field.type !== "boolean" && isEmpty) {
      errors[field.key] = `请填写「${field.label || field.key}」`;
      continue;
    }
    if (!isEmpty && field.type === "number") {
      const n = typeof raw === "number" ? raw : Number(String(raw).trim());
      if (!Number.isFinite(n)) {
        errors[field.key] = `「${field.label || field.key}」必须为有效数字`;
      }
    }
    if (!isEmpty && field.type === "select" && field.options && field.options.length > 0) {
      if (!field.options.includes(String(raw))) {
        errors[field.key] = `「${field.label || field.key}」的值不在可选范围内`;
      }
    }
  }
  return { valid: Object.keys(errors).length === 0, errors };
}

/**
 * Parses trigger match condition expressions in either JSON (`{"env":"prod"}`)
 * or comma/newline separated `key=value` syntax (`env=prod, tier=P0`).
 */
export function parseMatchConditionsText(input: string): {
  conditions: Record<string, unknown>;
  error?: string;
} {
  const trimmed = input.trim();
  if (!trimmed) return { conditions: {} };

  if (trimmed.startsWith("{")) {
    try {
      const parsed = JSON.parse(trimmed);
      if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
        return { conditions: parsed as Record<string, unknown> };
      }
      return { conditions: {}, error: "JSON 条件必须是对象（如 {\"env\":\"prod\"}）" };
    } catch {
      return { conditions: {}, error: "JSON 格式错误，请检查引号或逗号" };
    }
  }

  const conditions: Record<string, unknown> = {};
  const parts = trimmed.split(/[\n,]+/).map((p) => p.trim()).filter(Boolean);
  for (const part of parts) {
    const eqIdx = part.indexOf("=");
    if (eqIdx <= 0) {
      return { conditions: {}, error: `条件「${part}」缺少 = 分隔符（示例：env=prod, tier=P0）` };
    }
    const key = part.slice(0, eqIdx).trim();
    const rawVal = part.slice(eqIdx + 1).trim();
    if (!key) {
      return { conditions: {}, error: "条件键名不能为空" };
    }
    if (rawVal === "true") {
      conditions[key] = true;
    } else if (rawVal === "false") {
      conditions[key] = false;
    } else if (rawVal !== "" && !Number.isNaN(Number(rawVal)) && /^-?\d+(\.\d+)?$/.test(rawVal)) {
      conditions[key] = Number(rawVal);
    } else {
      conditions[key] = rawVal;
    }
  }
  return { conditions };
}

export function formatMatchConditions(conditions?: Record<string, unknown>): string {
  if (!conditions) return "";
  return Object.entries(conditions)
    .map(([k, v]) => `${k}=${typeof v === "object" ? JSON.stringify(v) : String(v)}`)
    .join(", ");
}

export function formatSlaRemaining(
  slaDueAt?: string,
  nowMs: number = Date.now(),
  finishedAt?: string,
  status?: string,
): { text: string; breached: boolean; urgent: boolean } | null {
  if (!slaDueAt) return null;
  const dueMs = Date.parse(slaDueAt);
  if (!Number.isFinite(dueMs)) return null;

  const isTerminal =
    !!finishedAt || ["succeeded", "rejected", "withdrawn"].includes(status || "");
  if (isTerminal) {
    const refMs = finishedAt ? Date.parse(finishedAt) : nowMs;
    if (Number.isFinite(refMs) && refMs > dueMs) {
      return { text: "已超 SLA 办结", breached: true, urgent: false };
    }
    return { text: "SLA 内办结", breached: false, urgent: false };
  }

  const diffMin = Math.round((dueMs - nowMs) / 60000);
  if (diffMin <= 0) {
    const overMin = Math.abs(diffMin);
    const overText =
      overMin >= 60 ? `${Math.floor(overMin / 60)}h ${overMin % 60}m` : `${Math.max(1, overMin)}m`;
    return { text: `已超时 ${overText}`, breached: true, urgent: true };
  }
  const remText =
    diffMin >= 1440
      ? `${Math.floor(diffMin / 1440)}d ${Math.floor((diffMin % 1440) / 60)}h`
      : diffMin >= 60
      ? `${Math.floor(diffMin / 60)}h ${diffMin % 60}m`
      : `${diffMin}m`;
  return {
    text: `SLA 剩余 ${remText}`,
    breached: false,
    urgent: diffMin <= 60,
  };
}

export function formatDateTime(iso?: string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function toLocalDateTimeInput(iso?: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function getCalendarWeekDays(weekStart: Date): Date[] {
  const days: Date[] = [];
  for (let i = 0; i < 7; i++) {
    const d = new Date(weekStart);
    d.setDate(weekStart.getDate() + i);
    d.setHours(0, 0, 0, 0);
    days.push(d);
  }
  return days;
}

export function getMondayOfWeek(ref: Date): Date {
  const d = new Date(ref);
  const day = d.getDay();
  const diff = day === 0 ? -6 : 1 - day;
  d.setDate(d.getDate() + diff);
  d.setHours(0, 0, 0, 0);
  return d;
}

export function eventOverlapsDay(ev: Pick<CalendarEvent, "start_at" | "end_at">, day: Date): boolean {
  const dayStart = new Date(day);
  dayStart.setHours(0, 0, 0, 0);
  const dayEnd = new Date(day);
  dayEnd.setHours(23, 59, 59, 999);
  const evStart = Date.parse(ev.start_at);
  const evEnd = Date.parse(ev.end_at || ev.start_at);
  if (!Number.isFinite(evStart)) return false;
  const effectiveEnd = Number.isFinite(evEnd) && evEnd >= evStart ? evEnd : evStart;
  return evStart <= dayEnd.getTime() && effectiveEnd >= dayStart.getTime();
}
