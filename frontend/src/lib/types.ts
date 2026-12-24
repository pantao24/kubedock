export type Strategy = "rolling" | "blue_green" | "canary";

export interface WebhookDelivery { id:number; app_code:string; provider:string; event_type:string; branch:string; commit:string; pusher:string; signature_valid:boolean; status:string; run_id?:number; run_number?:number; message:string; created_at:string }
export interface AppWebhookInfo { webhook_url:string; secret_masked:string; secret_hint:string; supported_providers:string[]; deliveries:WebhookDelivery[] }

export interface DriftItem { field:string; label:string; desired:string; actual:string; severity:string; summary:string }
export interface ResourceNode { id:string; kind:string; name:string; namespace:string; status:string; detail:string; parent_id?:string }
export interface DriftReport { sync_status:string; live_k8s:boolean; namespace:string; workload_name:string; checked_at:string; summary:string; drifts:DriftItem[]; resources:ResourceNode[] }
export interface SyncDriftResult { report:DriftReport; logs:{level:string;message:string}[]; live_mode:boolean; synced_at:string }

export type StepType = "container" | "kaniko_build" | "approval" | "k8s_deploy";

export type StepStatus =
  | "pending"
  | "running"
  | "waiting_approval"
  | "succeeded"
  | "failed"
  | "rejected"
  | "skipped"
  | "canceled";

export type StackID = "go" | "node" | "nextjs" | "java" | "python" | "static";

export interface StepDef {
  key: string;
  name: string;
  type: StepType;
  depends_on: string[];
  config?: Record<string, string>;
}

export interface ValidatedStep extends StepDef {
  layer: number;
}

export interface PipelineValidationResult {
  valid: boolean;
  error?: string;
  steps?: ValidatedStep[];
  pipeline_yaml: string;
}

export interface StepState {
  key: string;
  name: string;
  type: StepType;
  depends_on: string[];
  layer: number;
  status: StepStatus;
  error?: string;
  started_at?: string;
  finished_at?: string;
}

export interface DockerfileConfig {
  mode: "repo" | "template";
  dockerfile_path: string;
  stack: StackID;
  runtime_version: string;
  port: number;
  build_command: string;
  start_command: string;
  work_dir: string;
}

export interface StackTemplateMeta {
  id: StackID;
  name: string;
  subtitle: string;
  category: string;
  highlights: string[];
  defaults: DockerfileConfig;
}

export interface RenderedDockerfile {
  stack: StackID;
  content: string;
  highlights: string[];
  estimated_image_size: string;
}

export interface EnvVarSpec {
  key: string;
  value: string;
  is_secret: boolean;
}

export interface ManifestConfig {
  port: number;
  cpu_request: string;
  cpu_limit: string;
  memory_request: string;
  memory_limit: string;
  health_path: string;
  env_vars: EnvVarSpec[];
  enable_ingress: boolean;
  ingress_host: string;
  ingress_tls: boolean;
  canary_weight: number;
}

export interface EnvState {
  code: string;
  name: string;
  cluster: string;
  namespace: string;
  strategy: Strategy;
  active_color: string;
  current_image: string;
  replicas: number;
  require_approve: boolean;
  manifest: ManifestConfig;
  live_yaml: string;
}

export interface DiffLine {
  type: "context" | "add" | "remove";
  old_line?: number;
  new_line?: number;
  text: string;
}

export interface YAMLDiffSummary {
  added: number;
  removed: number;
  lines: DiffLine[];
}

export interface SemanticChange {
  field: string;
  category: string;
  key?: string;
  old_value: string;
  new_value: string;
  severity: "info" | "warning" | "high" | string;
  masked?: boolean;
  summary: string;
}

export interface YAMLPreviewResponse {
  rendered_yaml: string;
  live_yaml: string;
  diff: YAMLDiffSummary;
  semantic_changes?: SemanticChange[];
}

export interface AppSummary {
  build_cluster_id?: number;
  id: number;
  code: string;
  name: string;
  project_code: string;
  project_name: string;
  primary_team_id?: string;
  primary_team_name?: string;
  department?: string;
  collab_team_ids?: string[];
  collab_team_names?: string[];
  primary_owner?: string;
  backup_owner?: string;
  orphan_warning?: string;
  tier: "P0" | "P1" | "P2" | string;
  owners: string[];
  approval_policy: ApprovalPolicy;
  repo_url: string;
  default_branch: string;
  image_repository: string;
  registry_type: string;
  dockerfile: DockerfileConfig;
  environments: EnvState[];
  pipeline_steps: StepDef[];
  pipeline_yaml: string;
}

export interface Artifact {
  execution_mode?: string;
  build_context?: string;
  id: number;
  app_code: string;
  run_id: number;
  tag: string;
  full_image: string;
  digest: string;
  branch: string;
  commit: string;
  created_at: string;
}

export interface ReleaseRecord {
  canary_state?: string;
  canary_weight?: number;
  canary_steps?: number[];
  canary_mode?: "ingress_weight" | "replica_ratio";
  canary_image?: string;
  stable_image?: string;
  auto_rollback?: boolean;
  diagnostic_summary?: string;
  canary_logs?: string;
  canary_preview_service?: string;
  bluegreen_state?: string;
  preview_color?: string;
  preview_service?: string;
  preview_image?: string;
  previous_color?: string;
  bluegreen_actor?: string;
  bluegreen_changed_at?: string;
  artifact_id?: number;
  image_digest?: string;
  cluster?: string;
  namespace?: string;
  execution_mode?: string;
  id: number;
  app_code: string;
  environment: string;
  strategy: Strategy;
  action: "deploy" | "rollback" | "promote" | string;
  image: string;
  previous_image: string;
  active_color: string;
  status: string;
  rendered_yaml: string;
  created_at: string;
}

export interface PromoteArtifactResult {
  mode: "released" | "waiting_approval";
  artifact_id: number;
  full_image: string;
  image_digest?: string;
  immutable_ref: string;
  target_env: string;
  strategy: Strategy;
  execution_mode: string;
  release?: ReleaseRecord;
  approval?: ApprovalItem;
  run?: PipelineRun;
  workflow_instance_id?: number;
  workflow_ticket_no?: string;
  message: string;
}

export interface PipelineRun {
  id: number;
  run_number: number;
  app_code: string;
  branch: string;
  commit: string;
  initiator?: string;
  execution_mode?: "mock" | "k8s_live" | string;
  strategy: Strategy;
  status: string;
  steps: StepState[];
  artifact?: Artifact;
  rendered_yaml?: string;
  created_at: string;
  finished_at?: string;
}

export interface LogRecord {
  seq: number;
  level: string;
  message: string;
  timestamp: string;
}

export interface ClusterConfig {
  id: number;
  name: string;
  environment: string;
  api_server: string;
  k8s_version: string;
  node_count: number;
  status: string;
  auth_masked: string;
  last_checked_at: string;
}

export interface RegistryConfig {
  id: number;
  name: string;
  vendor: string;
  endpoint: string;
  namespace: string;
  username: string;
  password_mask: string;
  supports_oci_v2: boolean;
  status: string;
  created_at: string;
}

export interface GitCredential {
  id: number;
  name: string;
  provider: string;
  base_url: string;
  username: string;
  token_masked: string;
  webhook_url: string;
  created_at: string;
}

export interface NotificationChannel {
  id: number;
  name: string;
  channel: string;
  webhook_url: string;
  events: string[];
  enabled: boolean;
  created_at: string;
}

export interface TestResult {
  ok: boolean;
  latency_ms: number;
  message: string;
  details: string[];
  checked_at: string;
}

export interface ReleaseDiagnostic {
  summary: string;
  health_score: string;
  pod_events: string[];
  suggestion: string;
}

export interface ReleaseDetail extends ReleaseRecord {
  diagnostic: ReleaseDiagnostic;
}

export const STRATEGY_META: Record<Strategy, { name: string; short: string; desc: string }> = {
  rolling: { name: "滚动发布 (Rolling)", short: "Rolling", desc: "逐批平滑替换旧 Pod" },
  blue_green: {
    name: "蓝绿发布 (Blue-Green)",
    short: "Blue-Green",
    desc: "独立新集群验证，Service 毫秒切流与回滚",
  },
  canary: {
    name: "金丝雀发布 (Canary)",
    short: "Canary",
    desc: "10% → 50% → 100% 渐进灰度放量",
  },
};

export type Role = string;

export type ActionState = "allow" | "approve" | "deny";
export type ActionCode = string; // GET /rbac/catalog 返回的 code
export type Rules = Partial<Record<ActionCode, ActionState>>;
export type PermissionItem = {
  code: ActionCode;
  group: "apps" | "resources" | "cluster_ops" | "governance";
  group_label: string;
  label: string;
  description: string;
  supports_approve: boolean;
};
export type RoleInput = {
  code: string;
  name: string;
  description: string;
  rules: Rules;
  prod_rules: Rules;
};
export type RoleDefinition = RoleInput & {
  permissions: string[];
  all_namespaces: boolean;
  is_builtin: boolean;
  created_at: string;
  updated_at: string;
};
export type PolicyDecision = {
  decision: ActionState;
  reason: string;
  policy_id: number; // 0 表示无匹配策略
  policy_name: string;
  expires_at: string | null;
};
export type NamespaceCapabilities = {
  namespace: string;
  env_tier: "prod" | "nonprod" | "system";
  sources: string[];
  actions: Record<string, PolicyDecision>;
  can_read: boolean;
  can_logs: boolean;
  can_exec: boolean;
  can_edit_config: boolean;
  can_workload_ops: boolean;
  can_apply_delete: boolean;
  expires_at: string | null;
};
export type ClusterPermissionSummary = {
  cluster_id: number;
  cluster_name: string;
  actor: string;
  role_code: string;
  role_name: string;
  permissions: string[];
  is_cluster_admin: boolean;
  all_namespaces: boolean;
  namespaces: Record<string, NamespaceCapabilities>;
};
export type PolicyInput = {
  code: string;
  name: string;
  description: string;
  action: "resource:scale" | "release:deploy";
  env_tier: "prod" | "nonprod" | "all";
  app_tier: "P0" | "P1" | "P2" | "all";
  min_decision: "allow" | "approve";
  mode: "any" | "all";
  approver_sources: ("primary_owner" | "backup_owner" | "team_lead" | "platform_admin")[];
  explicit_approvers: string[]; // 在职成员 username
  forbid_self_approve: boolean;
  timeout_hours: number;
  block_during_freeze: boolean;
  notify_enabled: boolean;
  enabled: boolean;
};
export type ApprovalPolicyRule = PolicyInput & { id: number; updated_at: string };
export type ScaleInput = {
  kind: "prod_scale";
  cluster_id: number;
  namespace: string;
  resource_kind: "Deployment";
  resource_name: string;
  app_code?: string;
  target_replicas: number;
  reason: string;
};
export type VoteInput = { decision: "approve" | "reject"; comment: string };
export type ChangeVote = VoteInput & { voter_id: number; username: string; created_at: string };
export type ChangeStatus =
  "pending" | "executing" | "rejected" | "blocked_freeze" | "stale" | "succeeded" | "failed";
export type ComputeChange = Partial<Record<"cpu_request" | "cpu_limit" | "memory_request" | "memory_limit", string>>;
export type ProductionChangeInput = ComputeChange & {
  kind: Exclude<ChangeKind, "prod_scale">;
  cluster_id: number;
  namespace: string;
  resource_name: string;
  container?: string;
  env_vars?: { name: string; value?: string; valueFrom?: Record<string, unknown> }[];
  data?: Record<string, string>;
};
export type ChangeKind = "prod_scale" | "prod_exec" | "prod_edit_compute" | "prod_edit_env" | "prod_configmap_write";
export type ChangeRequest = Omit<Required<ScaleInput>, "kind" | "resource_kind" | "target_replicas"> & ComputeChange & {
  kind: ChangeKind;
  resource_kind: "Deployment" | "Pod" | "ConfigMap";
  target_replicas?: number;
  container?: string;
  exec_until?: string;
  env_vars?: { name: string }[] | null;
  config_keys?: string[];
  write_base?: { compute?: ComputeChange; keys?: string[] };
  id: number;
  status: ChangeStatus;
  message: string;
  requester_id: number;
  requester: string;
  env_code: string;
  base: { uid: string; resource_version: string; replicas: number; app: string; managed: boolean };
  base_replicas: number;
  desired_replicas: number;
  policy: ApprovalPolicyRule;
  candidate_ids: number[];
  votes: ChangeVote[];
  created_at: string;
  expires_at: string;
  updated_at: string;
};

export interface ClusterNamespaceGrant {
  id: number;
  cluster_id: number;
  cluster_name: string;
  namespace: string;
  subject_type: "member" | "team";
  subject_id: string;
  subject_name: string;
  role_code: string;
  reason: string;
  granted_by: string;
  expires_at: string | null;
  created_at: string;
  expired: boolean;
}

export interface Project {
  id: number;
  code: string;
  name: string;
  description: string;
  lead: string;
  namespaces: string[];
  app_count: number;
  created_at: string;
}

export interface Team {
  id: string;
  department: string;
  name: string;
  lead: string;
  description: string;
  member_count: number;
  primary_apps: number;
  collab_apps: number;
  created_at: string;
}

export interface OrphanServiceItem {
  app_code: string;
  app_name: string;
  tier: string;
  primary_team_id: string;
  primary_team_name: string;
  primary_owner: string;
  backup_owner: string;
  reason: string;
  suggested_owners?: string[];
}

export interface TeamMember {
  id: number;
  username: string;
  display_name: string;
  email: string;
  team_id?: string;
  department?: string;
  status?: "active" | "departed" | "transferred" | string;
  role: Role;
  project_scope: string;
  owned_apps: string[];
  created_at: string;
}

export interface ApprovalPolicy {
  mode: "any" | "all" | string;
  forbid_self_approve: boolean;
  approvers: string[];
  timeout_hours: number;
}

export interface FreezeWindowState {
  enabled: boolean;
  reason: string;
  updated_by: string;
  updated_at: string;
}

export interface ApprovalItem {
  id: string;
  run_id: number;
  run_number: number;
  step_key: string;
  step_name: string;
  app_code: string;
  app_name: string;
  project_code: string;
  project_name: string;
  tier: string;
  branch: string;
  commit: string;
  initiator: string;
  policy: ApprovalPolicy;
  approved_by: string[];
  rejected_by?: string;
  comment?: string;
  status: "pending" | "approved" | "rejected" | "canceled" | string;
  is_demo_ticket?: boolean;
  created_at: string;
  updated_at: string;
}

export interface AuditLog {
  id: number;
  actor: string;
  role: Role;
  action: string;
  resource: string;
  status: "allowed" | "blocked" | string;
  detail: string;
  created_at: string;
}

export const ROLE_META: Record<Role, { label: string; color: string; desc: string }> = {
  platform_admin: {
    label: "平台管理员",
    color: "bg-indigo-500/15 text-indigo-300 border-indigo-500/30",
    desc: "全局集群/仓库/成员管理、开关生产封网、审批与回滚",
  },
  app_owner: {
    label: "应用负责人",
    color: "bg-sky-500/15 text-sky-300 border-sky-500/30",
    desc: "管理所负责服务的配置、审批生产发布与一键回滚（不可越权他组）",
  },
  developer: {
    label: "普通研发",
    color: "bg-emerald-500/15 text-emerald-300 border-emerald-500/30",
    desc: "自由构建并发布开发环境、发起生产申请（无权直接审批/发布生产）",
  },
  viewer: {
    label: "只读观察者",
    color: "bg-slate-800 text-slate-300 border-slate-700",
    desc: "仅可查看流水线、日志、YAML 与审计记录（禁止任何写操作）",
  },
};

export function getRoleMeta(roleCode: string, roles?: RoleDefinition[]) {
  const role = roles?.find((item) => item.code === roleCode);
  const builtin = Object.hasOwn(ROLE_META, roleCode) ? ROLE_META[roleCode] : undefined;
  return {
    label: role?.name || builtin?.label || roleCode,
    color: builtin?.color || "bg-sky-500/15 text-sky-300 border-sky-500/30",
    desc: role?.description ?? builtin?.desc ?? "",
  };
}

export interface RuntimeStatus {
  local_registry_host?: string;
  mode: string;
  postgres_connected: boolean;
  postgres_dsn_masked?: string;
  k8s_connected: boolean;
  k8s_ci_ready?: boolean;
  k8s_version?: string;
  k8s_node_count: number;
  oci_registry_ready: boolean;
}

export interface RegistryTagInfo {
  tag: string;
  full_image: string;
  digest: string;
  media_type: string;
  size_bytes: number;
  platforms: string[];
  created_at?: string;
}

export interface PodSummary {
  cpu_usage_millis?: number;
  memory_usage_bytes?: number;

  name: string;
  phase: string;
  ready: boolean;
  restarts: number;
  image: string;
  node_name: string;
  reason?: string;
  diagnosis: string;
  suggestion: string;
  created_at?: string;
}

export interface WorkloadStatus {
  namespace: string;
  workload_name: string;
  desired_replicas: number;
  ready_replicas: number;
  available_replicas: number;
  current_image: string;
  active_color?: string;
  pods: PodSummary[];
  healthy: boolean;
  summary: string;
}

export interface EnvironmentTemplate {
  code: string;
  name: string;
  description: string;
  cluster: string;
  namespace_pattern: string;
  default_strategy: Strategy;
  require_approve: boolean;
  allow_swimlane: boolean;
  max_replicas: number;
  max_cpu_limit: string;
  max_memory_limit: string;
  is_protected: boolean;
  order: number;
}

export interface LaneRouting {
  routing_mode?: "ingress_header" | "service_only";
  ingress_name?: string;
  routing_note?: string;
}

export interface LaneService extends LaneRouting {
  app_code: string;
  app_name: string;
  branch: string;
  image: string;
  namespace: string;
  workload_name: string;
  replicas: number;
  live_k8s: boolean;
  deployed_by: string;
  deployed_at: string;
}

export interface Swimlane extends LaneRouting {
  id: number;
  code: string;
  name: string;
  description: string;
  base_env: string;
  header_key: string;
  header_value: string;
  preview_host: string;
  owner: string;
  ttl_days: number;
  expires_at: string;
  status: string;
  services: LaneService[];
  created_at: string;
}

export interface NamespaceUsage {
  namespace: string;
  pod_count: number;
  deployment_count: number;
  cpu_request_millis: number;
  memory_request_bytes: number;
  is_system: boolean;
}

export interface ClusterMetricPoint {
  cpu_usage_pct?: number;
  memory_usage_pct?: number;
  metrics_available?: boolean;
  timestamp: string;
  label: string;
  cpu_request_pct: number;
  cpu_limit_pct: number;
  memory_request_pct: number;
  memory_limit_pct: number;
  pod_usage_pct: number;
  pods_running: number;
  pods_pending: number;
  pods_failed: number;
  warning_events: number;
  cpu_requested_millis: number;
  memory_requested_bytes: number;
}

export interface ClusterOverview {
  cpu_usage_millis?: number;
  memory_usage_bytes?: number;
  cpu_usage_pct?: number;
  memory_usage_pct?: number;
  metrics_available?: boolean;
  metrics_source?: string;
  metrics_note?: string;
  k8s_version: string;
  node_count: number;
  ready_node_count: number;
  namespace_count: number;
  deployment_count: number;
  deployment_ready_count: number;
  statefulset_count: number;
  statefulset_ready_count: number;
  daemonset_count: number;
  daemonset_ready_count: number;
  job_count: number;
  job_succeeded_count: number;
  cronjob_count: number;
  pvc_count: number;
  pvc_bound_count: number;
  pod_total: number;
  pod_running: number;
  pod_pending: number;
  pod_succeeded: number;
  pod_failed: number;
  pod_capacity_total: number;
  cpu_capacity_millis: number;
  cpu_allocatable_millis: number;
  cpu_requested_millis: number;
  cpu_limit_millis: number;
  memory_capacity_bytes: number;
  memory_allocatable_bytes: number;
  memory_requested_bytes: number;
  memory_limit_bytes: number;
  warning_events: number;
  namespace_usage?: NamespaceUsage[];
  checked_at: string;
}

export interface NodeTaintInfo {
  key: string;
  value?: string;
  effect: string;
}

export interface NodeConditionSummary {
  type: string;
  status: string;
  reason?: string;
  message?: string;
}

export interface NodeDrainOptions {
  ignore_daemonsets: boolean;
  delete_empty_dir_data?: boolean;
  grace_period_seconds?: number;
  dry_run: boolean;
}

export interface DrainPodItem {
  namespace: string;
  name: string;
  owner_kind?: string;
  reason?: string;
}

export interface NodeDrainResult {
  node_name: string;
  cordoned: boolean;
  dry_run: boolean;
  evicted_pods: DrainPodItem[];
  skipped_pods: DrainPodItem[];
  errors: string[];
}

export interface DryRunResourceResult {
  kind: string;
  namespace?: string;
  name: string;
  action?: string;
  valid: boolean;
  error?: string;
}

export interface DryRunApplyResult {
  dry_run: boolean;
  valid: boolean;
  resources: DryRunResourceResult[];
  warnings: string[];
  error?: string;
}

export interface ClusterNodeInfo {
  cpu_usage_millis?: number;
  memory_usage_bytes?: number;
  cpu_usage_pct?: number;
  memory_usage_pct?: number;

  name: string;
  status: string;
  unschedulable: boolean;
  roles: string[];
  labels?: Record<string, string>;
  taints?: NodeTaintInfo[];
  conditions?: NodeConditionSummary[];
  internal_ip: string;
  kubelet_version: string;
  os_image: string;
  container_runtime: string;
  architecture: string;
  pod_count: number;
  pod_capacity: number;
  cpu_capacity_millis: number;
  cpu_allocatable_millis: number;
  cpu_requested_millis: number;
  memory_capacity_bytes: number;
  memory_allocatable_bytes: number;
  memory_requested_bytes: number;
  created_at: string;
}

export interface ClusterDetailResponse {
  cluster: ClusterConfig;
  bound_envs: string[];
  live: boolean;
  error?: string;
  overview?: ClusterOverview;
  nodes: ClusterNodeInfo[];
  history?: ClusterMetricPoint[];
}

export interface ClusterNamespaceInfo {
  name: string;
  status: string;
  labels?: Record<string, string>;
  pod_count: number;
  deployment_count: number;
  is_system: boolean;
  created_at: string;
}

export interface ClusterDeploymentInfo {
  namespace: string;
  name: string;
  images: string[];
  desired_replicas: number;
  ready_replicas: number;
  available_replicas: number;
  strategy: string;
  managed_by_kubedock: boolean;
  labels?: Record<string, string>;
  created_at: string;
}

export interface ClusterStatefulSetInfo {
  namespace: string;
  name: string;
  service_name: string;
  images: string[];
  desired_replicas: number;
  ready_replicas: number;
  created_at: string;
}

export interface ClusterDaemonSetInfo {
  namespace: string;
  name: string;
  images: string[];
  desired_number_scheduled: number;
  number_ready: number;
  created_at: string;
}

export interface ClusterJobInfo {
  namespace: string;
  name: string;
  active: number;
  succeeded: number;
  failed: number;
  completions: number;
  status: string;
  created_at: string;
}

export interface ClusterCronJobInfo {
  namespace: string;
  name: string;
  schedule: string;
  suspend: boolean;
  active_count: number;
  last_schedule_time?: string;
  created_at: string;
}

export interface ClusterPVCInfo {
  namespace: string;
  name: string;
  status: string;
  volume_name: string;
  storage_class: string;
  capacity: string;
  access_modes: string[];
  created_at: string;
}

export interface ClusterPodInfo {
  cpu_usage_millis?: number;
  memory_usage_bytes?: number;

  namespace: string;
  name: string;
  phase: string;
  ready: boolean;
  ready_count: string;
  restarts: number;
  node_name: string;
  pod_ip: string;
  images: string[];
  containers: string[];
  labels?: Record<string, string>;
  cpu_request_millis: number;
  cpu_limit_millis?: number;
  memory_request_bytes: number;
  memory_limit_bytes?: number;
  reason: string;
  diagnosis: string;
  suggestion: string;
  created_at: string;
}

export interface ClusterWorkloadsBundle {
  deployments: ClusterDeploymentInfo[];
  statefulsets: ClusterStatefulSetInfo[];
  daemonsets: ClusterDaemonSetInfo[];
  jobs: ClusterJobInfo[];
  cronjobs: ClusterCronJobInfo[];
  pods: ClusterPodInfo[];
}

export interface ClusterServiceInfo {
  namespace: string;
  name: string;
  type: string;
  cluster_ip: string;
  ports: string[];
  selector?: Record<string, string>;
  created_at: string;
}

export interface ClusterIngressInfo {
  namespace: string;
  name: string;
  class_name?: string;
  hosts: string[];
  paths: string[];
  tls: boolean;
  created_at: string;
}

export interface ClusterConfigMapInfo {
  namespace: string;
  name: string;
  data_keys: string[];
  data?: Record<string, string>;
  created_at: string;
}

export interface ClusterSecretInfo {
  namespace: string;
  name: string;
  type: string;
  data_keys: string[];
  key_count: number;
  created_at: string;
}

export interface ClusterNetworkConfig {
  services: ClusterServiceInfo[];
  ingresses: ClusterIngressInfo[];
  configmaps: ClusterConfigMapInfo[];
  secrets: ClusterSecretInfo[];
  pvcs?: ClusterPVCInfo[];
}

export interface ClusterEventInfo {
  namespace: string;
  type: string;
  reason: string;
  object_kind: string;
  object_name: string;
  message: string;
  diagnosis: string;
  count: number;
  last_timestamp: string;
}

export interface ClusterEventsResponse {
  events: ClusterEventInfo[];
  warning_count: number;
  normal_count: number;
  total: number;
}

export const API_BASE =
  process.env.NEXT_PUBLIC_API_BASE || "/api/v1";
