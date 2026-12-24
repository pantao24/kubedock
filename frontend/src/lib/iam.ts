export interface IAMBinding {
  id: number;
  subject_type: string;
  subject_id: string;
  role_id: string;
  scope_type: string;
  scope_ref: string;
  expires_at?: string;
  reason?: string;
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
