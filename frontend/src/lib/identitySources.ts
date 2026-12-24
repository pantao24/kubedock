export type IdentitySourceKind = "ldap" | "oa_sync" | "oidc" | "local";

export type OAVendor = "feishu" | "dingtalk" | "wecom" | "scim";

export interface IdentitySourceConfigDraft {
  // LDAP / AD
  host: string;
  port: string;
  use_tls: boolean;
  bind_dn: string;
  password: string;
  base_dn: string;
  user_filter: string;
  user_dn_template: string;
  // OA / SCIM
  provider: OAVendor;
  sync_url: string;
  token: string;
  // OIDC
  issuer_url: string;
  client_id: string;
  client_secret: string;
  scopes: string;
}

export const EMPTY_SOURCE_CONFIG: IdentitySourceConfigDraft = {
  host: "",
  port: "636",
  use_tls: true,
  bind_dn: "",
  password: "",
  base_dn: "",
  user_filter: "(&(objectClass=person)(uid=%s))",
  user_dn_template: "uid=%s,ou=users,dc=example,dc=com",
  provider: "feishu",
  sync_url: "",
  token: "",
  issuer_url: "",
  client_id: "",
  client_secret: "",
  scopes: "openid profile email",
};

export const IDENTITY_SOURCE_KINDS: {
  kind: IdentitySourceKind;
  title: string;
  shortLabel: string;
  ctaLabel: string;
  defaultName: string;
  description: string;
  highlights: string[];
}[] = [
  {
    kind: "ldap",
    title: "LDAP / AD 域",
    shortLabel: "LDAP · AD",
    ctaLabel: "对接 LDAP / AD",
    defaultName: "企业 LDAP / AD 域",
    description: "对接 OpenLDAP / Active Directory，支持企业域账号直接登录与目录映射。",
    highlights: ["Host / Port / TLS", "Bind DN / Base DN", "UserFilter & DN 模板"],
  },
  {
    kind: "oa_sync",
    title: "OA / 飞书·钉钉·企微·SCIM",
    shortLabel: "OA · SCIM",
    ctaLabel: "对接 OA / SCIM",
    defaultName: "企业 OA 组织架构同步",
    description: "对接飞书、钉钉、企业微信或标准 SCIM 2.0，自动同步入离职与部门架构。",
    highlights: ["Sync URL / Token", "飞书·钉钉·企微", "定时同步与离职禁用"],
  },
  {
    kind: "oidc",
    title: "OIDC 单点登录",
    shortLabel: "OIDC SSO",
    ctaLabel: "对接 OIDC SSO",
    defaultName: "企业 OIDC SSO",
    description: "对接 Keycloak、Okta、Azure AD、Authing 等标准 OIDC 身份提供商。",
    highlights: ["Issuer / Client ID", "Client Secret", "Callback URL 一键复制"],
  },
  {
    kind: "local",
    title: "本地账号",
    shortLabel: "本地账号",
    ctaLabel: "新增本地身份源",
    defaultName: "平台本地账号",
    description: "由平台本地数据库托管账号与密码，适用于应急管理员或独立环境。",
    highlights: ["内置 bcrypt 认证", "应急兜底管理员", "无需外部目录"],
  },
];

export const OA_VENDORS: {
  id: OAVendor;
  label: string;
  defaultName: string;
  syncUrlPlaceholder: string;
  hint: string;
}[] = [
  {
    id: "feishu",
    label: "飞书 (Feishu)",
    defaultName: "飞书组织架构同步",
    syncUrlPlaceholder: "https://open.feishu.cn/open-apis/scim/v2/Users",
    hint: "填写飞书开放平台 SCIM 2.0 或自建 OA 同步网关的 Users 接口地址。",
  },
  {
    id: "dingtalk",
    label: "钉钉 (DingTalk)",
    defaultName: "钉钉组织架构同步",
    syncUrlPlaceholder: "https://scim.corp.example.com/dingtalk/scim/v2/Users",
    hint: "填写钉钉 SCIM 同步端点或企业内部钉钉通讯录同步适配服务地址。",
  },
  {
    id: "wecom",
    label: "企业微信 (WeCom)",
    defaultName: "企业微信通讯录同步",
    syncUrlPlaceholder: "https://scim.corp.example.com/wecom/scim/v2/Users",
    hint: "填写企业微信通讯录同步网关或标准 SCIM 2.0 Users 端点地址。",
  },
  {
    id: "scim",
    label: "标准 SCIM 2.0",
    defaultName: "SCIM 2.0 目录同步",
    syncUrlPlaceholder: "https://idp.corp.example.com/scim/v2/Users",
    hint: "支持返回标准 SCIM 2.0 ListResponse 或 KubeDock 用户 JSON 数组的 HTTPS 接口。",
  },
];

export const SYNC_CRON_PRESETS: { value: string; label: string }[] = [
  { value: "", label: "不启用自动定时同步（仅手动触发）" },
  { value: "@every 15m", label: "每 15 分钟同步一次（@every 15m）" },
  { value: "@every 1h", label: "每小时同步一次（@every 1h）" },
  { value: "@every 6h", label: "每 6 小时同步一次（@every 6h）" },
  { value: "@every 24h", label: "每天同步一次（@every 24h）" },
];

export function buildLdapUrl(host: string, port: string, useTls: boolean): string {
  const trimmedHost = host.trim();
  if (!trimmedHost) return "";
  if (/^ldaps?:\/\//i.test(trimmedHost)) return trimmedHost;
  const scheme = useTls ? "ldaps" : "ldap";
  const resolvedPort = port.trim() || (useTls ? "636" : "389");
  const formattedHost = trimmedHost.includes(":") && !trimmedHost.startsWith("[")
    ? `[${trimmedHost}]`
    : trimmedHost;
  return `${scheme}://${formattedHost}:${resolvedPort}`;
}

export function buildSourceConfigPayload(
  kind: IdentitySourceKind,
  draft: IdentitySourceConfigDraft,
  callbackUrl: string,
): Record<string, unknown> | undefined {
  if (kind === "local") return undefined;
  if (kind === "ldap") {
    const url = buildLdapUrl(draft.host, draft.port, draft.use_tls);
    return {
      url,
      host: draft.host.trim(),
      port: draft.port.trim() || (draft.use_tls ? "636" : "389"),
      use_tls: draft.use_tls,
      bind_dn: draft.bind_dn.trim(),
      password: draft.password,
      base_dn: draft.base_dn.trim(),
      user_filter: draft.user_filter.trim(),
      user_dn_template: draft.user_dn_template.trim(),
    };
  }
  if (kind === "oa_sync") {
    const syncUrl = draft.sync_url.trim();
    return {
      provider: draft.provider,
      url: syncUrl,
      sync_url: syncUrl,
      token: draft.token,
    };
  }
  const issuer = draft.issuer_url.trim();
  const scopes = draft.scopes
    .split(/[\s,]+/)
    .map((item) => item.trim())
    .filter(Boolean);
  return {
    url: issuer,
    issuer_url: issuer,
    client_id: draft.client_id.trim(),
    client_secret: draft.client_secret,
    scopes: scopes.length ? scopes : ["openid", "profile", "email"],
    ...(callbackUrl ? { redirect_uri: callbackUrl } : {}),
  };
}
