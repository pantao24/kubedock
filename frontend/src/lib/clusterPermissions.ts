import type { ClusterPermissionSummary, PolicyDecision } from "./types";

export const systemNamespaces = new Set(["kube-system", "kube-public", "kube-node-lease"]);
type Summary = ClusterPermissionSummary | null | undefined;

export function hasGlobalPermission(
  perms: Pick<ClusterPermissionSummary, "permissions"> | null | undefined,
  code: string,
) {
  return !!perms?.permissions.includes(code);
}

export function getActionDecision(perms: Summary, namespace: string, actionCode: string): PolicyDecision {
  const denied = (reason: string): PolicyDecision => ({
    decision: "deny",
    reason,
    policy_id: 0,
    policy_name: "",
    expires_at: null,
  });
  const cap = perms?.namespaces[namespace];
  if (
    systemNamespaces.has(namespace) &&
    (!perms?.is_cluster_admin || !["resource:read", "resource:logs"].includes(actionCode))
  )
    return denied("系统命名空间受保护");
  if (!namespace || cap?.namespace !== namespace) return denied("命名空间未授权");
  const result = cap.actions?.[actionCode];
  if (!result || !["allow", "approve", "deny"].includes(result.decision)) return denied("未授予此操作权限");
  if (result.expires_at && !(Date.parse(result.expires_at) > Date.now())) return denied("临时授权已过期");
  return result;
}

export const capabilities = [
  ["resource:read", "查看"],
  ["resource:logs", "日志"],
  ["resource:exec", "终端"],
  ["resource:scale", "扩缩容"],
  ["resource:restart", "重启"],
  ["resource:delete_pod", "重建 Pod"],
  ["resource:edit_compute", "调整资源"],
  ["resource:edit_env", "环境变量"],
  ["resource:edit_workload_spec", "工作负载规格"],
  ["resource:configmap_write", "配置编辑"],
  ["resource:secret_rotate", "密钥轮换"],
  ["resource:pvc_create", "创建存储卷"],
  ["resource:pvc_mount", "挂载存储卷"],
  ["resource:service_write", "服务配置"],
  ["resource:ingress_write", "入口配置"],
  ["resource:delete", "删除"],
  ["cluster:yaml_apply", "下发 YAML"],
] as const;

const yamlRequirements: Record<string, string[]> = {
  deployment: ["edit_workload_spec", "edit_compute", "edit_env", "scale", "restart", "pvc_mount"],
  service: ["service_write"],
  ingress: ["ingress_write"],
  configmap: ["configmap_write"],
  secret: ["secret_rotate"],
  pvc: ["pvc_create"],
  persistentvolumeclaim: ["pvc_create"],
};
export function canApplyKind(perms: Summary, namespace: string, kind: string, allowApproval = false) {
  return (
    getActionDecision(perms, namespace, "cluster:yaml_apply").decision === "allow" &&
    !!yamlRequirements[kind.toLowerCase()]?.every(
      (code) => {
        const result = getActionDecision(perms, namespace, "resource:" + code).decision;
        return result === "allow" || allowApproval && result === "approve" && ["edit_compute", "edit_env"].includes(code);
      },
    )
  );
}
