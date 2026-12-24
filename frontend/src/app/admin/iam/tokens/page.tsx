"use client";

import { useState } from "react";
import { Heading, LoadState, Select, fieldClass, panel, primaryClass, secondaryClass, useWorkspaceData, useWorkspaceRequest } from "@/components/WorkspaceData";
import { useGovernance } from "@/components/UserContext";
import Modal from "@/components/ui/Modal";
import { useConfirm } from "@/components/ui/ConfirmDialog";
import TokenManager from "@/components/iam/TokenManager";
import { scopeLabels, type IAMToken, type IAMUser, type ServiceAccount } from "@/lib/iam";

const path = "iam/service-accounts";
const blank: ServiceAccount = { id: 0, name: "", role_id: "", scope_type: "global", scope_ref: "", status: "active", owner_username: "" };

export default function Page() {
  const state = useWorkspaceData<{ service_accounts: ServiceAccount[] }>(path);
  const tokens = useWorkspaceData<{ tokens: IAMToken[] }>("iam/tokens");
  const users = useWorkspaceData<{ users: IAMUser[] }>("iam/users");
  const { roles } = useGovernance();
  const send = useWorkspaceRequest();
  const confirm = useConfirm();
  const [tab, setTab] = useState<"accounts" | "tokens">("accounts");
  const [editor, setEditor] = useState<ServiceAccount>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const accounts = state.data?.service_accounts || [];
  const userOptions = (users.data?.users || []).filter(user => user.status === "active")
    .map(user => [String(user.id), user.display_name || user.username] as [string, string]);

  async function mutate(account: ServiceAccount, action: "save" | "toggle" | "delete") {
    if (action === "delete" && !await confirm({ title: "删除机器账号", target: account.name,
      warning: "删除后，该账号的关联 Token 将无法继续使用。" })) return;
    setError("");
    setBusy(true);
    try {
      const { id, token_count, ...body } = account;
      const url = id ? `${path}/${id}` : path;
      if (action === "delete") await send(url, "DELETE");
      else await send(url, id ? "PUT" : "POST", {
        ...body, name: body.name.trim(), scope_ref: body.scope_ref.trim(),
        status: action === "toggle" ? body.status === "active" ? "disabled" : "active" : body.status,
      });
      setEditor(undefined);
      state.reload();
      tokens.reload();
    } catch (error) { setError((error as Error).message); }
    finally { setBusy(false); }
  }

  return <div className="space-y-5">
    <Heading title="机器账号与 API Token" />
    <nav aria-label="凭证管理" className="flex gap-2">
      <button className={tab === "accounts" ? primaryClass : secondaryClass} aria-pressed={tab === "accounts"} onClick={() => { tokens.reload(); setTab("accounts"); }}>机器账号（Service Account）</button>
      <button className={tab === "tokens" ? primaryClass : secondaryClass} aria-pressed={tab === "tokens"} onClick={() => setTab("tokens")}>API Token 管理</button>
    </nav>
    {tab === "tokens" ? <section className={panel + " space-y-3"}>
      {(state.error || users.error || state.missing || users.missing) && <LoadState error={state.error || users.error} missing={state.missing || users.missing} />}
      <TokenManager users={userOptions} accounts={accounts.filter(account => account.status === "active").map(account => [String(account.id), account.name])} />
    </section> : <section className={panel + " space-y-4"}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-slate-400">供 CI、自动化脚本和 AI Agent 使用的机器身份。</p>
        <button className={primaryClass} disabled={!state.data || busy} onClick={() => { setError(""); setEditor(blank); }}>+ 新建机器账号</button>
      </div>
      <LoadState error={state.error} missing={state.missing} loaded={!!state.data} />
      {error && !editor && <p role="alert" className="text-sm text-rose-400">{error}</p>}
      {state.data && <div className="overflow-x-auto"><table className="w-full min-w-[740px] text-left text-sm">
        <thead className="text-slate-400"><tr><th>名称</th><th>角色</th><th>作用域</th><th>负责人</th><th>Token 数</th><th>状态</th><th>操作</th></tr></thead>
        <tbody className="divide-y divide-slate-800">{accounts.map(account => <tr key={account.id}>
          <td className="py-3">{account.name}</td><td>{roles.find(role => role.code === account.role_id)?.name || account.role_id}</td>
          <td>{scopeLabels[account.scope_type] || account.scope_type} {account.scope_ref}</td>
          <td>{account.owner_username || "—"}</td>
          <td>{account.token_count ?? (tokens.data ? (tokens.data.tokens || []).filter(token => token.owner_type === "service_account" && token.owner_id === account.id).length : "—")}</td><td>{account.status === "active" ? "启用" : "停用"}</td>
          <td><div className="flex gap-2">
            <button className={secondaryClass} disabled={busy} onClick={() => { setError(""); setEditor(account); }}>编辑</button>
            <button className={secondaryClass} disabled={busy} onClick={() => void mutate(account, "toggle")}>{account.status === "active" ? "停用" : "启用"}</button>
            <button className={secondaryClass} disabled={busy} onClick={() => void mutate(account, "delete")}>删除</button>
          </div></td>
        </tr>)}</tbody>
      </table>{!accounts.length && <p className="mt-4 text-sm text-slate-400">暂无机器账号</p>}</div>}
    </section>}
    {editor && <Modal title={editor.id ? "编辑机器账号" : "新建机器账号"} busy={busy} onClose={() => setEditor(undefined)}>
      <form className="space-y-4 p-5" onSubmit={e => { e.preventDefault(); void mutate(editor, "save"); }}>
        <fieldset disabled={busy} className="grid gap-4">
          <label>名称<input className={fieldClass} required pattern=".*\S.*" value={editor.name}
            onChange={e => setEditor({ ...editor, name: e.target.value })} /></label>
          <label>描述<textarea className={fieldClass} value={editor.description || ""}
            onChange={e => setEditor({ ...editor, description: e.target.value })} /></label>
          <Select label="角色" required value={editor.role_id} onChange={role_id => setEditor({ ...editor, role_id })}
            options={[["", "请选择"], ...roles.map(role => [role.code, role.name] as [string, string])]} />
          <Select label="作用域" value={editor.scope_type} onChange={scope_type => setEditor({ ...editor, scope_type, scope_ref: "" })}
            options={Object.entries(scopeLabels)} />
          {editor.scope_type !== "global" && <label>作用域引用<input className={fieldClass} required value={editor.scope_ref}
            onChange={e => setEditor({ ...editor, scope_ref: e.target.value })} /></label>}
          <p className="text-sm text-slate-400">负责人 {editor.owner_username || "当前登录账号"}</p>
        </fieldset>
        {error && <p role="alert" className="text-sm text-rose-400">{error}</p>}
        <button className={primaryClass} disabled={busy}>保存</button>
      </form>
    </Modal>}
  </div>;
}
