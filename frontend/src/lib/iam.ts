export interface IAMBinding {
  id: number;
  subject_type: string;
  subject_id: string;
  role_id: string;
  scope_type: string;
  scope_ref: string;
  expires_at?: string;
  reason?: string;
  inherited_from?: string;
}

export const scopeLabels: Record<string, string> = {
  global: "全局", project: "项目", cluster: "集群", namespace: "命名空间",
};

export interface IAMUser {
  id: number;
  username: string;
  display_name: string;
  email: string;
  source_type: string;
  team_id?: string;
  role_ids?: string[];
  status: string;
  last_login_at?: string;
}

export interface IAMGroup {
  id: number;
  name: string;
  code: string;
  description?: string;
  source_type: string;
  external_id?: string;
  member_count?: number;
  role_count?: number;
  binding_count?: number;
}

export interface ServiceAccount {
  id: number;
  name: string;
  description?: string;
  role_id: string;
  scope_type: string;
  scope_ref: string;
  display_name?: string;
  owner_username: string;
  status: string;
  token_count?: number;
}

export interface IAMToken {
  id: number;
  name: string;
  token_type: string;
  token_prefix: string;
  owner_type: string;
  owner_id: number;
  status?: string;
  scope_type?: string;
  scope_ref?: string;
  expires_at?: string;
  revoked_at?: string;
  last_used_at?: string;
}

export const subjectLabels: Record<string, string> = {
  user: "用户", group: "用户组", team: "团队", service_account: "机器账号",
};

const groupSources: Record<string, string> = {
  local: "本地", ldap: "LDAP", oa: "OA", oa_sync: "OA", oidc: "OIDC",
};

export function groupSourceLabel(source: string) {
  return groupSources[source] || source || groupSources.local;
}

export function tokenStatus(token: Pick<IAMToken, "status" | "revoked_at" | "expires_at">, now = Date.now()) {
  if (token.revoked_at || token.status === "revoked") return "已吊销";
  if (token.status === "expired" || (token.expires_at && Date.parse(token.expires_at) <= now)) return "已过期";
  return "有效";
}

export function permissionSources(bindings: IAMBinding[] = [], inherited?: string | string[]) {
  const explicit = Array.isArray(inherited) ? inherited : inherited ? [inherited] : [];
  const labels = [...explicit, ...bindings.flatMap(binding => binding.inherited_from ? [binding.inherited_from] : [])].map(source => {
    if (source === "direct") return "直绑";
    const match = /^(group|team)[:/](.*)$/.exec(source);
    return match ? `继承自${match[1] === "group" ? "组" : "团队"}: ${match[2].trim()}` : source;
  });
  if (bindings.some(binding => binding.subject_type === "user") || (!labels.length && !bindings.length)) labels.unshift("直绑");
  if (!inherited) {
    for (const binding of bindings) {
      if (!binding.inherited_from && (binding.subject_type === "group" || binding.subject_type === "team")) {
        labels.push(`继承自${binding.subject_type === "group" ? "组" : "团队"}: ${binding.subject_id}`);
      }
    }
  }
  return [...new Set(labels)];
}
