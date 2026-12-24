"use client";

import { useState } from "react";
import Modal from "@/components/ui/Modal";
import { useConfirm } from "@/components/ui/ConfirmDialog";
import { LoadState, Select, fieldClass, primaryClass, secondaryClass, useWorkspaceData, useWorkspaceRequest } from "@/components/WorkspaceData";
import { tokenStatus, type IAMToken } from "@/lib/iam";

type Option = [string, string];

export default function TokenManager({ personal = false, users = [], accounts = [] }: {
  personal?: boolean;
  users?: Option[];
  accounts?: Option[];
}) {
  const path = personal ? "auth/my-tokens" : "iam/tokens";
  const state = useWorkspaceData<{ tokens: IAMToken[] }>(path);
  const send = useWorkspaceRequest();
  const confirm = useConfirm();
  const [issue, setIssue] = useState(false);
  const [secret, setSecret] = useState("");
  const [copyNotice, setCopyNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function revoke(token: IAMToken) {
    if (!await confirm({ title: "吊销 Token", target: token.name, warning: "吊销后，该凭证将立即失效。" })) return;
    setBusy(true);
    setError("");
    try {
      await send(`${path}/${token.id}/revoke`, "POST");
      state.reload();
    } catch (error) { setError((error as Error).message); }
    finally { setBusy(false); }
  }

  return <div className="space-y-4">
    <button className={primaryClass} disabled={!state.data || busy} onClick={() => { setError(""); setIssue(true); }}>+ 签发 {personal ? "个人 PAT" : "Token"}</button>
    <LoadState error={state.error} missing={state.missing} loaded={!!state.data} />
    {error && !issue && <p role="alert" className="text-sm text-rose-400">{error}</p>}
    {state.data && <div className="overflow-x-auto">
      <table className="w-full min-w-[520px] text-left text-sm">
        <thead className="text-slate-400"><tr><th>名称 / 前缀</th><th>状态</th><th>到期时间</th><th>最后使用</th><th>操作</th></tr></thead>
        <tbody className="divide-y divide-slate-800">{state.data.tokens?.map(token => {
          const status = tokenStatus(token);
          return <tr key={token.id}>
            <td className="py-3">{token.name}<code className="block text-xs text-slate-400">{token.token_prefix}…</code></td>
            <td><span className="rounded-full border border-slate-700 px-2 py-0.5 text-xs">{status}</span></td>
            <td>{formatDate(token.expires_at)}</td><td>{formatDate(token.last_used_at)}</td>
            <td>{status !== "已吊销" && <button className={secondaryClass} disabled={busy} onClick={() => void revoke(token)}>吊销</button>}</td>
          </tr>;
        })}</tbody>
      </table>
      {!state.data.tokens?.length && <p className="mt-4 text-sm text-slate-400">暂无 Token</p>}
    </div>}
    {issue && <IssueToken personal={personal} users={users} accounts={accounts} busy={busy} error={error}
      onClose={() => setIssue(false)} onSubmit={async body => {
        setBusy(true);
        setError("");
        try {
          const result = await send<{ plain_token: string }>(path, "POST", body);
          setIssue(false);
          state.reload();
          if (result?.plain_token) {
            setCopyNotice("");
            setSecret(result.plain_token);
          } else {
            setError("服务未返回明文凭证，请核对 Token 列表。");
          }
        } catch (error) { setError((error as Error).message); }
        finally { setBusy(false); }
      }} />}
    {secret && <Modal title="Token 已签发" description="请立即复制并妥善保存。关闭后永不再显示。" onClose={() => setSecret("")}>
      <div className="space-y-4 p-5">
        <code className="block select-all break-all rounded-lg border border-amber-500/50 bg-amber-500/10 p-3">{secret}</code>
        <button className={primaryClass} onClick={async () => {
          try {
            await navigator.clipboard.writeText(secret);
            setCopyNotice("已复制");
          } catch {
            setCopyNotice("复制失败，请选中凭证手动复制。");
          }
        }}>一键复制</button>
        <p role="status" className="text-sm">{copyNotice}</p>
      </div>
    </Modal>}
  </div>;
}

function formatDate(value?: string) {
  return value ? new Date(value).toLocaleString("zh-CN") : "—";
}

function IssueToken({ personal, users, accounts, busy, error, onClose, onSubmit }: {
  personal: boolean; users: Option[]; accounts: Option[]; busy: boolean; error: string;
  onClose: () => void; onSubmit: (body: object) => Promise<void>;
}) {
  const [type, setType] = useState(personal ? "pat" : "service_account");
  const [subject, setSubject] = useState("");
  const [days, setDays] = useState("30");
  const [scopeError, setScopeError] = useState("");
  return <Modal title={personal ? "签发个人 PAT" : "签发 API Token"} busy={busy} onClose={onClose}>
    <form className="space-y-4 p-5" onSubmit={event => {
      event.preventDefault();
      const form = new FormData(event.currentTarget);
      const scopes = String(form.get("scopes")).split("\n").map(line => line.trim()).filter(Boolean);
      if (scopes.some(scope => !/^[A-Z]+ \/api\/v1\/\S+$/.test(scope))) {
        setScopeError("每行请输入一个 HTTP 方法和 API 路由模板。");
        return;
      }
      setScopeError("");
      void onSubmit({
        name: String(form.get("name")).trim(), expires_at: new Date(Date.now() + Number(days) * 86400000).toISOString(),
        ...(!personal && { token_type: type, owner_id: Number(subject) }),
        scopes_json: [...new Set(scopes)],
      });
    }}>
      <fieldset disabled={busy} className="grid gap-4">
        {!personal && <>
          <Select label="Token 类型" value={type} onChange={value => { setType(value); setSubject(""); }}
            options={[["service_account", "机器账号 Token"], ["pat", "个人访问令牌（PAT）"]]} />
          <Select label="绑定对象" required value={subject} onChange={setSubject}
            options={[["", "请选择"], ...(type === "pat" ? users : accounts)]} />
        </>}
        <label className="block">名称<input name="name" required pattern=".*\S.*" className={fieldClass} /></label>
        <Select label="有效期" value={days} onChange={setDays} options={["7", "30", "90", "365"].map(day => [day, day + " 天"])} />
        <label className="block">API 作用域（可选）
          <textarea name="scopes" className={fieldClass} rows={2} placeholder="GET /api/v1/apps"
            onChange={() => setScopeError("")} />
          <span className="text-xs text-slate-400">每行一个方法和路由模板。留空时继承绑定对象的访问权限。</span>
        </label>
      </fieldset>
      {(scopeError || error) && <p role="alert" className="text-sm text-rose-400">{scopeError || error}</p>}
      <button className={primaryClass} disabled={busy}>签发 Token</button>
    </form>
  </Modal>;
}

export function MyTokensModal({ onClose }: { onClose: () => void }) {
  return <Modal title="我的 API Token" size="xl" onClose={onClose}>
    <div className="p-5"><TokenManager personal /></div>
  </Modal>;
}
