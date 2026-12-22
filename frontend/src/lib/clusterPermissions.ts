import type { ClusterPermissionSummary, NamespaceCapabilities } from "./types";

export const systemNamespaces = new Set(["kube-system", "kube-public", "kube-node-lease"]);

export function namespaceCapabilities(
  perms: ClusterPermissionSummary | null | undefined,
  namespace: string,
): NamespaceCapabilities {
  const system = systemNamespaces.has(namespace);
  const admin = !!namespace && !!perms?.is_cluster_admin && perms.all_namespaces;
  const writable = admin && !system;
  const scoped = perms?.namespaces[namespace];
  if (
    !admin &&
    !system &&
    scoped?.namespace === namespace &&
    (!scoped.expires_at || Date.parse(scoped.expires_at) > Date.now())
  )
    return scoped;

  return {
    namespace,
    env_tier: system ? "system" : (scoped?.env_tier ?? (namespace.startsWith("prod-") ? "prod" : "nonprod")),
    sources: admin ? ["admin"] : [],
    can_read: admin,
    can_logs: admin,
    can_exec: writable,
    can_edit_config: writable,
    can_workload_ops: writable,
    can_apply_delete: writable,
    expires_at: null,
  };
}

export const capabilities = [
  ["can_read", "查看"],
  ["can_logs", "日志"],
  ["can_exec", "终端"],
  ["can_edit_config", "配置编辑"],
  ["can_workload_ops", "工作负载操作"],
  ["can_apply_delete", "下发与删除"],
] as const;
