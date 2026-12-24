"use client";

import { useEffect, useState } from "react";
import { Building2, Check, Copy, KeyRound, Plus, RefreshCw, Server, ShieldCheck } from "lucide-react";
import { RbacDialog } from "@/components/RbacDialog";
import {
  Drawer,
  Heading,
  LoadState,
  fieldClass,
  panel,
  primaryClass,
  secondaryClass,
  useWorkspaceData,
  useWorkspaceRequest,
} from "@/components/WorkspaceData";
import {
  EMPTY_SOURCE_CONFIG,
  IDENTITY_SOURCE_KINDS,
  OA_VENDORS,
  SYNC_CRON_PRESETS,
  buildLdapUrl,
  buildSourceConfigPayload,
  type IdentitySourceConfigDraft,
  type IdentitySourceKind,
  type OAVendor,
} from "@/lib/identitySources";

const path = "iam/identity-sources";

interface Source {
  id: number;
  name: string;
  source_type: IdentitySourceKind;
  enabled: boolean;
  configured: boolean;
  sync_cron: string;
  auto_disable_missing: boolean;
  last_sync_at?: string;
  last_sync_status?: string;
}

interface History {
  id: number;
  created_at: string;
  mode: string;
  status: string;
  added_count: number;
  updated_count: number;
  disabled_count: number;
}

const kindIcons: Record<IdentitySourceKind, React.ComponentType<{ className?: string }>> = {
  ldap: Server,
  oa_sync: Building2,
  oidc: KeyRound,
  local: ShieldCheck,
};

const kindAccents: Record<IdentitySourceKind, { badge: string; iconBg: string; border: string }> = {
  ldap: {
    badge: "bg-sky-500/15 text-sky-300 border-sky-500/30",
    iconBg: "bg-sky-500/15 text-sky-300",
    border: "hover:border-sky-500/50",
  },
  oa_sync: {
    badge: "bg-emerald-500/15 text-emerald-300 border-emerald-500/30",
    iconBg: "bg-emerald-500/15 text-emerald-300",
    border: "hover:border-emerald-500/50",
  },
  oidc: {
    badge: "bg-indigo-500/15 text-indigo-300 border-indigo-500/30",
    iconBg: "bg-indigo-500/15 text-indigo-300",
    border: "hover:border-indigo-500/50",
  },
  local: {
    badge: "bg-slate-800/80 text-slate-300 border-slate-700",
    iconBg: "bg-slate-800 text-slate-300",
    border: "hover:border-slate-700",
  },
};

export default function Page() {
  const state = useWorkspaceData<{ identity_sources: Source[] }>(path);
  const send = useWorkspaceRequest();
  const [origin, setOrigin] = useState("");
  const [copyNotice, setCopyNotice] = useState("");
  const [copiedId, setCopiedId] = useState<number | null>(null);
  const [editor, setEditor] = useState<Source>();
  const [remove, setRemove] = useState<Source>();
  const [history, setHistory] = useState<Source>();
  const [config, setConfig] = useState<IdentitySourceConfigDraft>(EMPTY_SOURCE_CONFIG);
  const [replaceConfig, setReplaceConfig] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [preview, setPreview] = useState<{ source: string; diff: Record<string, unknown[]> }>();
  const [sync, setSync] = useState<Source>();

  useEffect(() => {
    setOrigin(window.location.origin);
  }, []);

  const allSources = state.data?.identity_sources || [];

  const getKindMeta = (kind: IdentitySourceKind) =>
    IDENTITY_SOURCE_KINDS.find((item) => item.kind === kind) || IDENTITY_SOURCE_KINDS[0];

  const getOidcCallback = (id: number) =>
    origin
      ? `${origin}/api/v1/auth/oidc/${id > 0 ? id : "{id}"}/callback`
      : `/api/v1/auth/oidc/${id > 0 ? id : "{id}"}/callback`;

  function open(kind: IdentitySourceKind, source?: Source) {
    const meta = getKindMeta(kind);
    setError("");
    setCopyNotice("");
    setConfig({ ...EMPTY_SOURCE_CONFIG });
    setReplaceConfig(!source);
    setEditor(
      source || {
        id: 0,
        name: kind === "oa_sync" ? OA_VENDORS[0].defaultName : meta.defaultName,
        source_type: kind,
        enabled: true,
        configured: false,
        sync_cron: kind === "oa_sync" ? "@every 1h" : "",
        auto_disable_missing: kind === "oa_sync",
      },
    );
  }

  async function copyText(text: string, sourceId?: number) {
    try {
      await navigator.clipboard.writeText(text);
      if (sourceId !== undefined) {
        setCopiedId(sourceId);
        setTimeout(() => setCopiedId((prev) => (prev === sourceId ? null : prev)), 2000);
      } else {
        setCopyNotice("已复制 Callback URL");
      }
    } catch {
      setCopyNotice("复制失败，请手动选中复制。");
    }
  }

  async function run(action: "save" | "delete" | "test" | "preview" | "sync", source: Source) {
    setBusy(true);
    setError("");
    setNotice("");
    if (action === "preview" || action === "sync") setPreview(undefined);
    try {
      const url = source.id ? `${path}/${source.id}` : path;
      if (action === "save") {
        const { name, source_type, enabled, sync_cron, auto_disable_missing } = source;
        if (source_type === "oidc" && !source.id) {
          const created = await send<Source>(url, "POST", {
            name,
            source_type,
            enabled: false,
            sync_cron,
            auto_disable_missing,
          });
          const resolvedCallback = `${window.location.origin}/api/v1/auth/oidc/${created.id}/callback`;
          const payload = buildSourceConfigPayload("oidc", config, resolvedCallback);
          const hasOidcValues = Boolean(config.issuer_url.trim() && config.client_id.trim());
          if (hasOidcValues && payload) {
            try {
              await send(`${path}/${created.id}`, "PUT", {
                name,
                source_type,
                enabled,
                sync_cron,
                auto_disable_missing,
                config: payload,
              });
              setEditor(undefined);
              setNotice(`OIDC 身份源已创建，请将 Callback URL 配置到企业 IdP：${resolvedCallback}`);
            } catch (saveErr) {
              setEditor({ ...created, enabled });
              setReplaceConfig(true);
              throw saveErr;
            }
          } else {
            setEditor({ ...created, enabled });
            setReplaceConfig(true);
            setNotice(`已生成精确 Callback URL：${resolvedCallback}。补全 OIDC 参数后点击保存即可启用。`);
          }
        } else {
          const callbackUrl = source_type === "oidc" && source.id > 0
            ? `${window.location.origin}/api/v1/auth/oidc/${source.id}/callback`
            : "";
          const configPayload = source_type !== "local" && replaceConfig
            ? buildSourceConfigPayload(source_type, config, callbackUrl)
            : undefined;
          await send(url, source.id ? "PUT" : "POST", {
            name,
            source_type,
            enabled,
            sync_cron,
            auto_disable_missing,
            ...(configPayload ? { config: configPayload } : {}),
          });
          setEditor(undefined);
          setNotice(`${name} 配置已保存`);
        }
      } else if (action === "delete") {
        await send(url, "DELETE");
        setRemove(undefined);
        setNotice(`已删除身份源 ${source.name}`);
      } else if (action === "test") {
        await send(url + "/test", "POST");
        setNotice(`${source.name} 连接测试成功`);
      } else {
        const diff = await send<Record<string, unknown[]>>(url + "/sync", "POST", { dry_run: action === "preview" });
        setPreview({ source: source.name, diff });
        setNotice(action === "preview" ? "Dry-Run 预览完成" : "同步完成");
        setSync(undefined);
      }
      if (action !== "test" && action !== "preview") state.reload();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  const activeVendor = OA_VENDORS.find((v) => v.id === config.provider) || OA_VENDORS[0];
  const ldapPreviewUrl = buildLdapUrl(config.host, config.port, config.use_tls);
  const editorMeta = editor ? getKindMeta(editor.source_type) : undefined;
  const editorCallback = editor?.source_type === "oidc" ? getOidcCallback(editor.id) : "";
  const isPresetCron = SYNC_CRON_PRESETS.some((item) => item.value === (editor?.sync_cron || ""));

  return (
    <div className="space-y-6">
      <div className="space-y-1.5">
        <Heading title="身份源与同步" />
        <p className="text-xs text-slate-400">
          统一接入企业目录与单点登录：支持 LDAP / AD 域账号认证、飞书 / 钉钉 / 企业微信 / SCIM 组织架构定时同步，以及 OIDC 企业单点登录。
        </p>
      </div>

      {/* 4 Quick-Connect Identity Source Cards */}
      <section aria-label="快捷接入身份源" className="grid gap-3.5 sm:grid-cols-2 xl:grid-cols-4">
        {IDENTITY_SOURCE_KINDS.map((item) => {
          const Icon = kindIcons[item.kind];
          const accent = kindAccents[item.kind];
          const count = allSources.filter((s) => s.source_type === item.kind).length;
          const enabledCount = allSources.filter((s) => s.source_type === item.kind && s.enabled).length;
          return (
            <div
              key={item.kind}
              className={`kd-surface-interactive flex flex-col justify-between rounded-xl p-4 ${accent.border}`}
            >
              <div className="space-y-3">
                <div className="flex items-start justify-between gap-2">
                  <div className={`flex h-9 w-9 items-center justify-center rounded-lg ${accent.iconBg}`}>
                    <Icon className="h-4.5 w-4.5" aria-hidden="true" />
                  </div>
                  <span className={`kd-num rounded-full border px-2 py-0.5 font-mono text-[10px] font-medium ${accent.badge}`}>
                    {count > 0 ? `已接入 ${count}（启用 ${enabledCount}）` : "未接入"}
                  </span>
                </div>
                <div>
                  <h2 className="text-sm font-semibold tracking-tight text-white">{item.title}</h2>
                  <p className="mt-1 text-xs leading-relaxed text-slate-400">{item.description}</p>
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {item.highlights.map((tag) => (
                    <span
                      key={tag}
                      className="rounded-md border border-slate-800 bg-slate-900/60 px-2 py-0.5 text-[10px] text-slate-300"
                    >
                      {tag}
                    </span>
                  ))}
                </div>
              </div>
              <button
                type="button"
                disabled={!state.data || busy}
                onClick={() => open(item.kind)}
                className={`${primaryClass} mt-4 w-full`}
              >
                <Plus className="h-3.5 w-3.5" aria-hidden="true" />
                {item.ctaLabel}
              </button>
            </div>
          );
        })}
      </section>

      <LoadState error={state.error} missing={state.missing} loaded={!!state.data} />
      {notice && (
        <p role="status" className="rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-4 py-2.5 text-xs text-emerald-300">
          {notice}
        </p>
      )}
      {error && !editor && !remove && !sync && (
        <p role="alert" className="rounded-xl border border-rose-500/30 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-300">
          {error}
        </p>
      )}

      {/* Configured Identity Sources */}
      {state.data && (
        <section className={panel + " space-y-4"} aria-label="已配置的身份源">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h2 className="text-sm font-semibold text-white">已配置的身份源</h2>
              <p className="mt-0.5 text-xs text-slate-400">
                共 {allSources.length} 个配置 · 支持连接探活、Dry-Run 变更预览与定时同步审计
              </p>
            </div>
            <button
              type="button"
              className={secondaryClass}
              disabled={busy}
              onClick={() => state.reload()}
            >
              <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
              刷新状态
            </button>
          </div>

          {allSources.length === 0 ? (
            <div className="rounded-xl border border-dashed border-slate-800 bg-slate-950/50 px-5 py-8 text-center">
              <p className="text-sm font-medium text-slate-200">暂未配置外部身份源</p>
              <p className="mt-1 text-xs text-slate-400">
                点击上方任意快捷卡片（如「对接 LDAP / AD」「对接 OA / SCIM」「对接 OIDC SSO」）即可立即配置企业认证与人员同步。
              </p>
            </div>
          ) : (
            <div className="divide-y divide-slate-800">
              {allSources.map((source) => {
                const meta = getKindMeta(source.source_type);
                const accent = kindAccents[source.source_type];
                const oidcCb = source.source_type === "oidc" ? getOidcCallback(source.id) : "";
                return (
                  <div key={source.id} className="space-y-3 py-4 first:pt-1 last:pb-1">
                    <div className="flex flex-wrap items-start justify-between gap-3">
                      <div className="space-y-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="text-sm font-semibold text-white">{source.name}</span>
                          <span className={`rounded-full border px-2 py-0.5 text-[11px] font-medium ${accent.badge}`}>
                            {meta.shortLabel}
                          </span>
                          <span
                            className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                              source.enabled
                                ? "bg-emerald-500/15 text-emerald-300"
                                : "bg-slate-800 text-slate-400"
                            }`}
                          >
                            {source.enabled ? "已启用" : "已停用"}
                          </span>
                          {source.source_type !== "local" && (
                            <span className="rounded-full bg-slate-800/80 px-2 py-0.5 text-[11px] text-slate-300">
                              {source.configured ? "凭据已配置" : "待完善连接配置"}
                            </span>
                          )}
                        </div>
                        {source.source_type !== "local" && (
                          <p className="text-xs text-slate-400">
                            定时同步：{source.enabled && source.sync_cron ? source.sync_cron : "未启用"} ·{" "}
                            {source.auto_disable_missing ? "离职/移除账号自动禁用" : "保留已移除账号"}
                          </p>
                        )}
                        <p className="text-xs text-slate-400">
                          上次同步：{source.last_sync_at ? new Date(source.last_sync_at).toLocaleString("zh-CN") : "—"} ·{" "}
                          {source.last_sync_status || "暂无同步记录"}
                        </p>
                        {oidcCb && (
                          <div className="flex flex-wrap items-center gap-2 pt-1 text-xs">
                            <span className="text-slate-400">Callback URL:</span>
                            <code className="rounded border border-slate-800 bg-slate-950 px-2 py-0.5 font-mono text-[11px] text-sky-300">
                              {oidcCb}
                            </code>
                            <button
                              type="button"
                              className="inline-flex items-center gap-1 rounded border border-slate-700 px-2 py-0.5 text-[11px] text-slate-300 hover:border-sky-500/50 hover:text-sky-300"
                              onClick={() => void copyText(oidcCb, source.id)}
                            >
                              {copiedId === source.id ? <Check className="h-3 w-3 text-emerald-400" /> : <Copy className="h-3 w-3" />}
                              {copiedId === source.id ? "已复制" : "复制"}
                            </button>
                          </div>
                        )}
                      </div>
                      <div className="flex flex-wrap gap-2">
                        <button type="button" className={secondaryClass} disabled={busy} onClick={() => open(source.source_type, source)}>
                          编辑配置
                        </button>
                        <button type="button" className={secondaryClass} disabled={busy} onClick={() => void run("test", source)}>
                          测试连接
                        </button>
                        {source.source_type !== "local" && (
                          <>
                            <button
                              type="button"
                              className={secondaryClass}
                              disabled={busy || !source.enabled}
                              onClick={() => void run("preview", source)}
                            >
                              Dry-Run 预览 Diff
                            </button>
                            <button
                              type="button"
                              className={secondaryClass}
                              disabled={busy || !source.enabled}
                              onClick={() => {
                                setError("");
                                setSync(source);
                              }}
                            >
                              立即同步
                            </button>
                            <button type="button" className={secondaryClass} disabled={busy} onClick={() => setHistory(source)}>
                              同步历史
                            </button>
                          </>
                        )}
                        <button
                          type="button"
                          className={secondaryClass}
                          disabled={busy}
                          onClick={() => {
                            setError("");
                            setRemove(source);
                          }}
                        >
                          删除
                        </button>
                      </div>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </section>
      )}

      {preview && (
        <section className={panel}>
          <h2 className="font-semibold text-white">{preview.source} · 同步 Diff</h2>
          {Object.entries({ added: "新增", updated: "更新", disabled: "禁用" }).map(([key, label]) => (
            <details key={key} className="mt-3">
              <summary className="cursor-pointer text-sm text-slate-200">
                {label} {preview.diff[key]?.length || 0}
              </summary>
              <pre className="mt-2 overflow-x-auto whitespace-pre-wrap rounded-lg bg-slate-950 p-3 text-xs text-slate-300">
                {JSON.stringify(preview.diff[key] || [], null, 2)}
              </pre>
            </details>
          ))}
        </section>
      )}

      {/* Dedicated Per-Type Editor Modal */}
      {editor && editorMeta && (
        <RbacDialog
          title={editor.id > 0 ? `编辑 ${editorMeta.title}` : editorMeta.ctaLabel}
          busy={busy}
          error={error}
          submit={editor.id > 0 ? "保存修改" : "保存并启用配置"}
          onClose={() => setEditor(undefined)}
          onSubmit={() => void run("save", editor)}
        >
          <div className="rounded-xl border border-slate-800 bg-slate-950/60 px-3.5 py-2.5 text-xs text-slate-300">
            <span className="font-semibold text-white">{editorMeta.title}</span>
            <p className="mt-0.5 text-[11px] text-slate-400">{editorMeta.description}</p>
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <label className="block sm:col-span-2">
              身份源名称
              <input
                className={fieldClass}
                required
                placeholder={editorMeta.defaultName}
                value={editor.name}
                onChange={(e) => setEditor({ ...editor, name: e.target.value })}
              />
            </label>
            <label className="inline-flex items-center gap-2 text-xs text-slate-200 sm:col-span-2">
              <input
                type="checkbox"
                checked={editor.enabled}
                onChange={(e) => setEditor({ ...editor, enabled: e.target.checked })}
              />
              启用此身份源
            </label>
          </div>

          {editor.source_type === "local" && (
            <p className="rounded-xl border border-slate-800 bg-slate-900/60 px-3.5 py-3 text-xs text-slate-400">
              本地账号由 KubeDock 内置数据库托管，密码通过 bcrypt 加密保存，无需外部连接地址或定时同步任务。
            </p>
          )}

          {editor.source_type !== "local" && editor.id > 0 && (
            <label className="inline-flex items-center gap-2 rounded-lg border border-slate-800 bg-slate-900/60 px-3 py-2 text-xs text-slate-200">
              <input
                type="checkbox"
                checked={replaceConfig}
                onChange={(e) => setReplaceConfig(e.target.checked)}
              />
              更新连接配置与密钥凭据（不勾选则仅更新名称、启用状态与同步策略）
            </label>
          )}

          {/* LDAP / AD Dedicated Fields */}
          {editor.source_type === "ldap" && replaceConfig && (
            <div className="space-y-3 rounded-xl border border-slate-800 bg-slate-900/60 p-3.5">
              <p className="text-[11px] font-semibold uppercase tracking-wider text-sky-300">
                LDAP / Active Directory 连接参数
              </p>

              <div className="grid gap-3 sm:grid-cols-3">
                <label className="block sm:col-span-2">
                  Host（LDAP 服务器地址）
                  <input
                    className={fieldClass}
                    required
                    placeholder="ldap.corp.example.com"
                    value={config.host}
                    onChange={(e) => setConfig({ ...config, host: e.target.value })}
                  />
                </label>
                <label className="block">
                  Port（端口）
                  <input
                    className={fieldClass}
                    required
                    inputMode="numeric"
                    placeholder={config.use_tls ? "636" : "389"}
                    value={config.port}
                    onChange={(e) => setConfig({ ...config, port: e.target.value })}
                  />
                </label>
              </div>

              <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-900/60 px-3 py-2">
                <label className="inline-flex items-center gap-2 text-xs text-slate-200">
                  <input
                    type="checkbox"
                    checked={config.use_tls}
                    onChange={(e) => {
                      const nextTls = e.target.checked;
                      const nextPort =
                        (nextTls && config.port === "389") || (!nextTls && config.port === "636")
                          ? nextTls
                            ? "636"
                            : "389"
                          : config.port;
                      setConfig({ ...config, use_tls: nextTls, port: nextPort });
                    }}
                  />
                  启用 LDAPS (TLS 加密，带密码 Bind 时强制要求)
                </label>
                {ldapPreviewUrl && (
                  <code className="font-mono text-[11px] text-sky-300">{ldapPreviewUrl}</code>
                )}
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <label className="block">
                  Bind DN（管理员绑定 DN）
                  <input
                    className={fieldClass}
                    placeholder="cn=admin,dc=corp,dc=example,dc=com"
                    value={config.bind_dn}
                    onChange={(e) => setConfig({ ...config, bind_dn: e.target.value })}
                  />
                </label>
                <label className="block">
                  Bind Password（绑定密码）
                  <input
                    className={fieldClass}
                    type="password"
                    autoComplete="new-password"
                    placeholder="管理员绑定密码"
                    value={config.password}
                    onChange={(e) => setConfig({ ...config, password: e.target.value })}
                  />
                </label>
              </div>

              <label className="block">
                Base DN（目录搜索基准 DN）
                <input
                  className={fieldClass}
                  placeholder="ou=users,dc=corp,dc=example,dc=com"
                  value={config.base_dn}
                  onChange={(e) => setConfig({ ...config, base_dn: e.target.value })}
                />
              </label>

              <label className="block">
                User Filter（用户搜索过滤表达式）
                <input
                  className={fieldClass}
                  placeholder="(&(objectClass=person)(uid=%s))"
                  value={config.user_filter}
                  onChange={(e) => setConfig({ ...config, user_filter: e.target.value })}
                />
              </label>

              <label className="block">
                User DN Template（登录用户 DN 模板，%s 替换为用户名）
                <input
                  className={fieldClass}
                  required
                  placeholder="uid=%s,ou=users,dc=corp,dc=example,dc=com"
                  value={config.user_dn_template}
                  onChange={(e) => setConfig({ ...config, user_dn_template: e.target.value })}
                />
              </label>
            </div>
          )}

          {/* OA / Feishu / DingTalk / WeCom / SCIM Dedicated Fields */}
          {editor.source_type === "oa_sync" && replaceConfig && (
            <div className="space-y-3 rounded-xl border border-slate-800 bg-slate-900/60 p-3.5">
              <p className="text-[11px] font-semibold uppercase tracking-wider text-emerald-300">
                OA / 飞书 · 钉钉 · 企微 · SCIM 2.0 同步配置
              </p>

              <div>
                <span className="block text-xs text-slate-300">OA 平台类型</span>
                <div className="mt-1.5 grid grid-cols-2 gap-2">
                  {OA_VENDORS.map((vendor) => {
                    const selected = config.provider === vendor.id;
                    return (
                      <button
                        key={vendor.id}
                        type="button"
                        onClick={() => {
                          setConfig({ ...config, provider: vendor.id as OAVendor });
                          if (
                            editor.id === 0 &&
                            OA_VENDORS.some((v) => v.defaultName === editor.name)
                          ) {
                            setEditor({ ...editor, name: vendor.defaultName });
                          }
                        }}
                        className={`rounded-lg border px-3 py-2 text-left text-xs font-medium transition ${
                          selected
                            ? "border-emerald-500/60 bg-emerald-500/15 text-emerald-200"
                            : "border-slate-800 bg-slate-900/70 text-slate-300 hover:border-slate-700"
                        }`}
                      >
                        {vendor.label}
                      </button>
                    );
                  })}
                </div>
                <p className="mt-1.5 text-[11px] text-slate-400">{activeVendor.hint}</p>
              </div>

              <label className="block">
                Sync URL（SCIM / OA 人员同步接口地址）
                <input
                  className={fieldClass}
                  type="url"
                  required
                  placeholder={activeVendor.syncUrlPlaceholder}
                  value={config.sync_url}
                  onChange={(e) => setConfig({ ...config, sync_url: e.target.value })}
                />
              </label>

              <label className="block">
                Access Token（访问令牌 / Bearer Token）
                <input
                  className={fieldClass}
                  type="password"
                  autoComplete="new-password"
                  placeholder="填写 SCIM Bearer Token 或 OA 同步应用凭证"
                  value={config.token}
                  onChange={(e) => setConfig({ ...config, token: e.target.value })}
                />
              </label>
            </div>
          )}

          {/* OIDC SSO Dedicated Fields */}
          {editor.source_type === "oidc" && (
            <div className="space-y-3 rounded-xl border border-slate-800 bg-slate-900/60 p-3.5">
              <p className="text-[11px] font-semibold uppercase tracking-wider text-indigo-300">
                OIDC 单点登录（SSO）参数
              </p>

              {replaceConfig && (
                <>
                  <label className="block">
                    Issuer URL（OIDC 签发者地址）
                    <input
                      className={fieldClass}
                      type="url"
                      required
                      placeholder="https://sso.corp.example.com/realms/main"
                      value={config.issuer_url}
                      onChange={(e) => setConfig({ ...config, issuer_url: e.target.value })}
                    />
                  </label>

                  <div className="grid gap-3 sm:grid-cols-2">
                    <label className="block">
                      Client ID（客户端 ID）
                      <input
                        className={fieldClass}
                        required
                        placeholder="kubedock-web"
                        value={config.client_id}
                        onChange={(e) => setConfig({ ...config, client_id: e.target.value })}
                      />
                    </label>
                    <label className="block">
                      Client Secret（客户端密钥）
                      <input
                        className={fieldClass}
                        type="password"
                        autoComplete="new-password"
                        placeholder="PKCE 公开客户端可留空"
                        value={config.client_secret}
                        onChange={(e) => setConfig({ ...config, client_secret: e.target.value })}
                      />
                    </label>
                  </div>

                  <label className="block">
                    Scopes（授权范围，空格分隔）
                    <input
                      className={fieldClass}
                      placeholder="openid profile email"
                      value={config.scopes}
                      onChange={(e) => setConfig({ ...config, scopes: e.target.value })}
                    />
                  </label>
                </>
              )}

              <div className="space-y-1.5">
                <label className="block">
                  Callback URL（重定向回调地址，配置到企业 IdP 白名单）
                  <div className="mt-1.5 flex gap-2">
                    <input
                      readOnly
                      className={`${fieldClass} mt-0 flex-1 font-mono text-[11px] text-sky-300`}
                      value={editorCallback}
                    />
                    <button
                      type="button"
                      disabled={editor.id === 0}
                      className={secondaryClass}
                      onClick={() => void copyText(editorCallback)}
                    >
                      <Copy className="h-3.5 w-3.5" aria-hidden="true" />
                      复制
                    </button>
                  </div>
                </label>
                <p className="text-[11px] text-slate-400">
                  {editor.id === 0
                    ? "保存后将自动分配数字 ID 并生成精确 Callback URL，可直接一键复制。"
                    : copyNotice || "请将该精确地址填写到 Keycloak / Okta / Azure AD 的 Redirect URI 白名单中。"}
                </p>
              </div>
            </div>
          )}

          {/* Sync Schedule & Offboarding Policy for external sources */}
          {editor.source_type !== "local" && (
            <div className="space-y-3 rounded-xl border border-slate-800 bg-slate-900/60 p-3.5">
              <p className="text-[11px] font-semibold uppercase tracking-wider text-slate-400">
                定时同步周期与离职策略
              </p>

              <label className="block">
                定时同步周期预设
                <select
                  className={fieldClass}
                  value={isPresetCron ? editor.sync_cron : "__custom__"}
                  onChange={(e) => {
                    if (e.target.value !== "__custom__") {
                      setEditor({ ...editor, sync_cron: e.target.value });
                    }
                  }}
                >
                  {SYNC_CRON_PRESETS.map((preset) => (
                    <option key={preset.value} value={preset.value}>
                      {preset.label}
                    </option>
                  ))}
                  {!isPresetCron && <option value="__custom__">自定义周期（{editor.sync_cron}）</option>}
                </select>
              </label>

              <label className="block">
                同步周期表达式（支持 @every 15m / @every 1h 或标准 Cron）
                <input
                  className={fieldClass}
                  placeholder="例如 @every 1h 或 0 2 * * *"
                  value={editor.sync_cron}
                  onChange={(e) => setEditor({ ...editor, sync_cron: e.target.value })}
                />
              </label>

              <label className="inline-flex items-center gap-2 text-xs text-slate-200">
                <input
                  type="checkbox"
                  checked={editor.auto_disable_missing}
                  onChange={(e) => setEditor({ ...editor, auto_disable_missing: e.target.checked })}
                />
                自动禁用已从外部身份源移除的账号（离职自动收回登录权限）
              </label>
            </div>
          )}
        </RbacDialog>
      )}

      {remove && (
        <RbacDialog
          title="删除身份源"
          submit="删除"
          error={error}
          busy={busy}
          onClose={() => setRemove(undefined)}
          onSubmit={() => void run("delete", remove)}
        >
          确认删除身份源 <strong>{remove.name}</strong>？删除后不再执行同步。
        </RbacDialog>
      )}

      {sync && (
        <RbacDialog
          title="立即同步"
          submit="执行同步"
          error={error}
          busy={busy}
          onClose={() => setSync(undefined)}
          onSubmit={() => void run("sync", sync)}
        >
          对 <strong>{sync.name}</strong> 执行同步并应用人员新增、更新与离职状态变更？
        </RbacDialog>
      )}

      {history && <SyncHistory source={history} onClose={() => setHistory(undefined)} />}
    </div>
  );
}

function SyncHistory({ source, onClose }: { source: Source; onClose: () => void }) {
  const state = useWorkspaceData<{ logs: History[] }>(`${path}/${source.id}/logs`);
  return (
    <Drawer title={source.name + " · 同步历史"} onClose={onClose}>
      <LoadState error={state.error} missing={state.missing} loaded={!!state.data} />
      {state.data && (
        <table className="w-full text-left text-sm">
          <thead>
            <tr>
              <th>时间</th>
              <th>模式</th>
              <th>状态</th>
              <th>新增 / 更新 / 禁用</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-800">
            {state.data.logs?.map((log) => (
              <tr key={log.id}>
                <td className="py-3">{new Date(log.created_at).toLocaleString("zh-CN")}</td>
                <td>{log.mode}</td>
                <td>{log.status}</td>
                <td>
                  {log.added_count} / {log.updated_count} / {log.disabled_count}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {state.data && !state.data.logs?.length && <p className="text-sm text-slate-400">暂无同步历史</p>}
    </Drawer>
  );
}
