"use client";

import { useState } from "react";
import { RbacDialog } from "@/components/RbacDialog";
import { Drawer, Heading, LoadState, fieldClass, panel, primaryClass, secondaryClass, useWorkspaceData, useWorkspaceRequest } from "@/components/WorkspaceData";

const path = "iam/identity-sources";
const kinds = { local: "Local", ldap: "LDAP · AD", oa_sync: "OA · SCIM", oidc: "OIDC" };
type Kind = keyof typeof kinds;
interface Source {
  id: number; name: string; source_type: Kind; enabled: boolean; configured: boolean;
  sync_cron: string; auto_disable_missing: boolean; last_sync_at?: string; last_sync_status?: string;
}
interface History {
  id: number; created_at: string; mode: string; status: string;
  added_count: number; updated_count: number; disabled_count: number;
}
const emptyConfig = { url: "", bind_dn: "", password: "", token: "", client_id: "", client_secret: "", user_dn_template: "" };
const configFields = {
  local: [],
  ldap: [["url", "LDAP URL"], ["bind_dn", "Bind DN"], ["password", "绑定密码"], ["user_dn_template", "登录用户 DN 模板（%s 为用户名）"]],
  oa_sync: [["url", "SCIM URL"], ["token", "访问令牌"]],
  oidc: [["url", "Issuer URL"], ["client_id", "Client ID"], ["client_secret", "Client Secret"]],
} as const;
const secretFields = ["password", "token", "client_secret"];

export default function Page() {
  const state = useWorkspaceData<{ identity_sources: Source[] }>(path);
  const send = useWorkspaceRequest();
  const [copyNotice, setCopyNotice] = useState("");
  const [editor, setEditor] = useState<Source>();
  const [remove, setRemove] = useState<Source>();
  const [history, setHistory] = useState<Source>();
  const [config, setConfig] = useState(emptyConfig);
  const [replaceConfig, setReplaceConfig] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [preview, setPreview] = useState<{ source: string; diff: Record<string, unknown[]> }>();
  const [sync, setSync] = useState<Source>();
  function open(kind: Kind, source?: Source) {
    setError("");
    setCopyNotice("");
    setConfig(emptyConfig);
    setReplaceConfig(!source);
    setEditor(source || { id: 0, name: kinds[kind], source_type: kind, enabled: true, configured: false, sync_cron: "", auto_disable_missing: false });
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
          const created = await send<Source>(url, "POST", { name, source_type, enabled: false, sync_cron, auto_disable_missing });
          setEditor({ ...created, enabled });
          setNotice("已生成 Callback URL。完成企业身份平台配置后，保存连接配置。");
        } else {
          await send(url, source.id ? "PUT" : "POST", {
            name, source_type, enabled, sync_cron, auto_disable_missing,
            ...(source_type !== "local" && replaceConfig ? {
              config: { ...config, ...(source_type === "oidc" && { redirect_uri: callback }) },
            } : {}),
          });
          setEditor(undefined);
        }
      } else if (action === "delete") {
        await send(url, "DELETE");
        setRemove(undefined);
      } else if (action === "test") {
        await send(url + "/test", "POST");
        setNotice(`${source.name}连接测试成功`);
      } else {
        const diff = await send<Record<string, unknown[]>>(url + "/sync", "POST", { dry_run: action === "preview" });
        setPreview({ source: source.name, diff });
        setNotice(action === "preview" ? "Dry-Run 预览完成" : "同步完成");
        setSync(undefined);
      }
      if (action !== "test" && action !== "preview") state.reload();
    } catch (error) { setError((error as Error).message); }
    finally { setBusy(false); }
  }
  const callback = editor?.source_type === "oidc" && editor.id > 0
    ? `${window.location.origin}/api/v1/auth/oidc/${editor.id}/callback`
    : "";
  return <div className="space-y-5">
    <Heading title="身份源与同步" />
    <LoadState error={state.error} missing={state.missing} loaded={!!state.data} />
    {notice && <p role="status" className="text-sm text-emerald-300">{notice}</p>}
    {error && !editor && !remove && !sync && <p role="alert" className="text-sm text-rose-300">{error}</p>}
    <div className="grid gap-4 md:grid-cols-2">
      {(Object.keys(kinds) as Kind[]).map(kind => <section key={kind} className={panel + " space-y-3"}>
        <div className="flex justify-between gap-3"><h2 className="font-semibold">{kinds[kind]}</h2>
          <button disabled={!state.data || busy} className={primaryClass} onClick={() => open(kind)}>新增配置</button>
        </div>
        {(state.data?.identity_sources || []).filter(source => source.source_type === kind).map(source =>
          <div key={source.id} className="space-y-2 border-t border-slate-800 pt-3">
            <p>{source.name} · {source.enabled ? "启用" : "停用"}</p>
            {kind !== "local" && <p className="text-xs text-slate-400">
              定时同步 {source.enabled && source.sync_cron ? source.sync_cron : "未启用"} · {source.auto_disable_missing ? "自动禁用移除账号" : "保留移除账号"}
            </p>}
            <p className="text-xs text-slate-400">上次同步 {source.last_sync_at ? new Date(source.last_sync_at).toLocaleString("zh-CN") : "—"} {source.last_sync_status || "暂无结果"}</p>
            <div className="flex flex-wrap gap-2">
              <button className={secondaryClass} disabled={busy} onClick={() => open(kind, source)}>编辑配置</button>
              <button className={secondaryClass} disabled={busy} onClick={() => void run("test", source)}>测试连接</button>
              {kind !== "local" && <>
                <button className={secondaryClass} disabled={busy || !source.enabled} onClick={() => void run("preview", source)}>Dry-Run 预览 Diff</button>
                <button className={secondaryClass} disabled={busy || !source.enabled} onClick={() => { setError(""); setSync(source); }}>立即同步</button>
                <button className={secondaryClass} disabled={busy} onClick={() => setHistory(source)}>同步历史</button>
              </>}
              <button className={secondaryClass} disabled={busy} onClick={() => { setError(""); setRemove(source); }}>删除</button>
            </div>
          </div>)}
        {state.data && !state.data.identity_sources?.some(source => source.source_type === kind) &&
          <p className="text-sm text-slate-400">{kind === "local" ? "本地账号由平台管理" : "暂无配置"}</p>}
      </section>)}
    </div>
    {preview && <section className={panel}><h2 className="font-semibold">{preview.source} · 同步 Diff</h2>
      {Object.entries({ added: "新增", updated: "更新", disabled: "禁用" }).map(([key, label]) => <details key={key} className="mt-3">
        <summary className="cursor-pointer text-sm">{label} {preview.diff[key]?.length || 0}</summary>
        <pre className="overflow-x-auto whitespace-pre-wrap text-xs">{JSON.stringify(preview.diff[key] || [], null, 2)}</pre>
      </details>)}
    </section>}
    {editor && <RbacDialog title={kinds[editor.source_type] + " 配置"} busy={busy} error={error} submit={editor.source_type === "oidc" && !editor.id ? "生成 Callback URL" : "保存"}
      onClose={() => setEditor(undefined)} onSubmit={() => void run("save", editor)}>
      <label className="block">名称<input className={fieldClass} required value={editor.name}
        onChange={e => setEditor({ ...editor, name: e.target.value })} /></label>
      <label className="block"><input type="checkbox" checked={editor.enabled} onChange={e => setEditor({ ...editor, enabled: e.target.checked })} /> 启用</label>
      {editor.source_type === "oidc" && <div className="space-y-2">
        <label className="block">Callback URL
          <input readOnly className={fieldClass} value={callback} placeholder="保存身份源后生成" />
        </label>
        <button type="button" disabled={!callback} className={secondaryClass} onClick={async () => {
          try { await navigator.clipboard.writeText(callback); setCopyNotice("已复制"); }
          catch { setCopyNotice("复制失败，请手动复制 Callback URL。"); }
        }}>复制 Callback URL</button>
        <span role="status" className="text-xs text-slate-400">{copyNotice}</span>
      </div>}
      {editor.source_type !== "local" && <>
        {editor.id > 0 && <label className="block"><input type="checkbox" checked={replaceConfig}
          onChange={e => setReplaceConfig(e.target.checked)} /> 更新连接配置和凭据</label>}
        {replaceConfig && (editor.source_type !== "oidc" || editor.id > 0) && configFields[editor.source_type].map(([key, label]) => <label key={key} className="block">{label}
          <input className={fieldClass} required={key === "url"} type={secretFields.includes(key) ? "password" : "text"}
            autoComplete="off" value={config[key]} onChange={e => setConfig({ ...config, [key]: e.target.value })} />
        </label>)}
        <label className="block">同步计划（Cron）<input className={fieldClass} value={editor.sync_cron}
          onChange={e => setEditor({ ...editor, sync_cron: e.target.value })} /></label>
        <label className="block"><input type="checkbox" checked={editor.auto_disable_missing}
          onChange={e => setEditor({ ...editor, auto_disable_missing: e.target.checked })} /> 禁用已从身份源移除的账号</label>
      </>}
    </RbacDialog>}
    {remove && <RbacDialog title="删除身份源" submit="删除" error={error} busy={busy}
      onClose={() => setRemove(undefined)} onSubmit={() => void run("delete", remove)}>删除 {remove.name}？</RbacDialog>}
    {sync && <RbacDialog title="立即同步" submit="执行同步" error={error} busy={busy}
      onClose={() => setSync(undefined)} onSubmit={() => void run("sync", sync)}>对 {sync.name} 执行同步并应用人员变更？</RbacDialog>}
    {history && <SyncHistory source={history} onClose={() => setHistory(undefined)} />}
  </div>;
}

function SyncHistory({ source, onClose }: { source: Source; onClose: () => void }) {
  const state = useWorkspaceData<{ logs: History[] }>(`${path}/${source.id}/logs`);
  return <Drawer title={source.name + " · 同步历史"} onClose={onClose}>
    <LoadState error={state.error} missing={state.missing} loaded={!!state.data} />
    {state.data && <table className="w-full text-left text-sm">
      <thead><tr><th>时间</th><th>模式</th><th>状态</th><th>新增 / 更新 / 禁用</th></tr></thead>
      <tbody className="divide-y divide-slate-800">{state.data.logs?.map(log => <tr key={log.id}>
        <td className="py-3">{new Date(log.created_at).toLocaleString("zh-CN")}</td><td>{log.mode}</td>
        <td>{log.status}</td><td>{log.added_count} / {log.updated_count} / {log.disabled_count}</td>
      </tr>)}</tbody>
    </table>}
    {state.data && !state.data.logs?.length && <p>暂无同步历史</p>}
  </Drawer>;
}
