"use client";

import { permissionSources } from "@/lib/iam";
import { useState } from "react";
import Link from "next/link";
import { Link2 } from "lucide-react";
import GovernancePanel from "@/components/GovernancePanel";
import { useGovernance } from "@/components/UserContext";
import { RbacDialog } from "@/components/RbacDialog";
import { Drawer, Heading, LoadState, Select, fieldClass, panel, primaryClass, secondaryClass, useWorkspaceData, useWorkspaceRequest } from "@/components/WorkspaceData";
import type { IAMBinding, IAMUser } from "@/lib/iam";
import type { Team } from "@/lib/types";
import { groupPermissions, matchesSearch } from "@/lib/workspace";

const sources: Record<string, string> = { local: "本地", ldap: "LDAP", oa: "OA", oa_sync: "OA", scim: "OA", oidc: "OIDC" };
const statuses: Record<string, string> = { active: "启用", disabled: "禁用", departed: "离职", transferred: "已交接" };
const blank = { username: "", display_name: "", email: "", password: "", team_id: "", role_ids: [] as string[] };
type Action = "create" | "password" | "status" | "handover";

export default function Page() {
  const state = useWorkspaceData<{ users: IAMUser[] }>("iam/users");
  if (state.missing) return <GovernancePanel section="members" />;
  return <Users {...state} />;
}

function Users({ data, error, reload }: { data?: { users: IAMUser[] }; error?: string; reload: () => void }) {
  const send = useWorkspaceRequest();
  const { roles, hasPermission, currentUser, refreshGovernance } = useGovernance();
  const manage = currentUser?.role === "platform_admin" || hasPermission("member:manage") || hasPermission("iam:manage");
  const create = manage || hasPermission("member:create");
  const teams = useWorkspaceData<{ teams: Team[] }>("teams");
  const bindings = useWorkspaceData<{ bindings: IAMBinding[] }>("iam/bindings");
  const [search, setSearch] = useState("");
  const [source, setSource] = useState("");
  const [status, setStatus] = useState("");
  const [role, setRole] = useState("");
  const [draft, setDraft] = useState(blank);
  const [editor, setEditor] = useState<{ action: Action; user?: IAMUser }>();
  const [inspect, setInspect] = useState<IAMUser>();
  const [recipient, setRecipient] = useState("");
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  const users = data?.users || [];
  const teamName = (id?: string) => teams.data?.teams?.find(team => team.id === id)?.name || id || "—";
  const roleIds = (user: IAMUser) => [...new Set([...(user.role_ids || []),
    ...(bindings.data?.bindings || []).filter(binding =>
      (binding.subject_type === "user" && binding.subject_id === String(user.id)) ||
      (binding.subject_type === "team" && binding.subject_id === user.team_id)).map(binding => binding.role_id),
  ])];
  const visible = users.filter(user => matchesSearch(search, user.username, user.display_name, user.email, teamName(user.team_id)) &&
    (!source || (sources[user.source_type] || user.source_type) === source) && (!status || user.status === status) &&
    (!role || roleIds(user).includes(role)));
  function open(action: Action, user?: IAMUser) {
    setDraft(blank);
    setFailure("");
    setRecipient("");
    setEditor({ action, user });
  }
  async function save() {
    if (!editor) return;
    const { action, user } = editor;
    setBusy(true);
    setFailure("");
    try {
      const path = user ? `iam/users/${encodeURIComponent(user.username)}` : "iam/users";
      if (action === "create") await send(path, "POST", draft);
      if (action === "password") await send(path, "PUT", { password: draft.password });
      if (action === "status") await send(path, "PUT", { status: user?.status === "active" ? "disabled" : "active" });
      if (action === "handover") await send("members/handover", "POST", { from_member: user?.display_name, to_member: recipient });
      setEditor(undefined);
      reload();
      bindings.reload();
      void refreshGovernance();
    } catch (error) { setFailure((error as Error).message); }
    finally { setBusy(false); }
  }
  return <div className="space-y-5">
    <Heading title="用户与组">
      <div className="flex flex-wrap items-center gap-2">
        <Link
          href="/admin/iam/sources"
          className="inline-flex items-center gap-1.5 rounded-lg border border-sky-500/40 bg-sky-500/15 px-3.5 py-2 text-xs font-semibold text-sky-300 transition hover:border-sky-400/60 hover:bg-sky-500/25 hover:text-white"
        >
          <Link2 className="h-3.5 w-3.5" aria-hidden="true" />
          对接 LDAP / OA 身份源
        </Link>
        {create && <button className={primaryClass} disabled={!data}
          onClick={() => open("create")}>+ 新建本地用户</button>}
      </div>
    </Heading>
    <div className="flex flex-wrap items-end gap-3">
      <label className="text-xs text-slate-400">搜索用户<input className={fieldClass} value={search} onChange={e => setSearch(e.target.value)} /></label>
      <Select label="来源" value={source} onChange={setSource} options={[["", "全部来源"], ...[...new Set(Object.values(sources))].map(x => [x, x] as [string,string])]} />
      <Select label="状态" value={status} onChange={setStatus} options={[["", "全部状态"], ...Object.entries(statuses)]} />
      <Select label="角色" value={role} onChange={setRole} options={[["", "全部角色"], ...roles.map(r => [r.code, r.name] as [string,string])]} />
    </div>
    <LoadState error={error} loaded={!!data} />
    {data && <div className={panel + " overflow-x-auto"}>
      <table className="w-full min-w-[760px] text-left text-sm">
        <thead className="text-slate-400"><tr>{["用户", "来源", "团队", "角色", "状态", "最近登录", "操作"].map(label => <th key={label} className="pb-3">{label}</th>)}</tr></thead>
        <tbody className="divide-y divide-slate-800">
          {visible.map(user => <tr key={user.id}>
            <td className="py-3"><strong>{user.display_name}</strong><div className="text-xs text-slate-400">{user.username}</div></td>
            <td><span className="rounded bg-sky-500/15 px-2 py-1 text-xs text-sky-300">{sources[user.source_type] || user.source_type}</span></td>
            <td>{teamName(user.team_id)}</td>
            <td><div className="flex flex-wrap gap-1">{roleIds(user).map(id => <span key={id} className="rounded-full bg-indigo-500/15 px-2 py-1 text-xs text-indigo-300">
              {roles.find(role => role.code === id)?.name || id}</span>)}</div></td>
            <td>{statuses[user.status] || user.status}</td><td>{user.last_login_at ? new Date(user.last_login_at).toLocaleString("zh-CN") : "—"}</td>
            <td><div className="flex flex-wrap gap-1">
              <button className={secondaryClass} onClick={() => setInspect(user)}>查看生效权限</button>
              {manage && user.source_type === "local" && <button className={secondaryClass} onClick={() => open("password", user)}>重置密码</button>}
              {manage && user.username !== currentUser?.username && <>
                {["active", "disabled"].includes(user.status) && <button className={secondaryClass} onClick={() => open("status", user)}>{user.status === "active" ? "禁用" : "启用"}</button>}
                <button className={secondaryClass} onClick={() => open("handover", user)}>离职交接</button>
              </>}
            </div></td>
          </tr>)}
        </tbody>
      </table>
      {!visible.length && <p className="py-4 text-sm text-slate-400">暂无匹配用户</p>}
    </div>}
    {inspect && <EffectivePermissions user={inspect} onClose={() => setInspect(undefined)} />}
    {editor && <RbacDialog title={{ create: "新建本地用户", password: "重置本地密码", status: "确认账号状态变更", handover: "离职交接" }[editor.action]}
      busy={busy} error={failure} submit="确认" onClose={() => setEditor(undefined)} onSubmit={() => void save()}>
      {editor.user && <p>{editor.user.display_name} · {editor.user.username}</p>}
      {editor.action === "create" && <>
        {([["username", "用户名"], ["display_name", "显示名称"], ["email", "邮箱"]] as const).map(([key, label]) =>
          <label className="block" key={key}>{label}<input required={key !== "email"} type={key === "email" ? "email" : "text"} className={fieldClass}
            value={draft[key]} onChange={e => setDraft({ ...draft, [key]: e.target.value })} /></label>)}
        <Select label="团队" value={draft.team_id} onChange={team_id => setDraft({ ...draft, team_id })}
          options={[["", "未分配"], ...(teams.data?.teams || []).map(team => [team.id, team.name] as [string,string])]} />
        <fieldset className="flex flex-wrap gap-3"><legend className="mb-2">初始角色</legend>
          {roles.map(role => <label key={role.code}><input type="checkbox" checked={draft.role_ids.includes(role.code)}
            onChange={e => setDraft({ ...draft, role_ids: e.target.checked ? [...draft.role_ids, role.code] : draft.role_ids.filter(id => id !== role.code) })} /> {role.name}</label>)}
        </fieldset>
      </>}
      {["create", "password"].includes(editor.action) && <label className="block">密码<input type="password" autoComplete="new-password" required minLength={8}
        className={fieldClass} value={draft.password} onChange={e => setDraft({ ...draft, password: e.target.value })} /></label>}
      {editor.action === "status" && <p>将账号设为{editor.user?.status === "active" ? "禁用" : "启用"}。</p>}
      {editor.action === "handover" && <Select label="接收人" required value={recipient} onChange={setRecipient}
        options={[["", "选择在职接收人"], ...users.filter(u => u.status === "active" && u.id !== editor.user?.id)
          .map(u => [u.display_name, `${u.display_name} · ${u.username}`] as [string,string])]} />}
    </RbacDialog>}
  </div>;
}

function EffectivePermissions({ user, onClose }: { user: IAMUser; onClose: () => void }) {
  type Entry = { code: string; resource: string; nonprod: string; prod: string; bindings: IAMBinding[]; inherited_from?: string | string[] };
  type Scope = { scope_type: string; scope_ref: string; permissions: Entry[] };
  const state = useWorkspaceData<{ scopes?: Scope[]; effective_permissions?: Scope[] }>(
    `iam/users/${encodeURIComponent(user.username)}/effective-permissions`);
  const scopes = state.data?.scopes || state.data?.effective_permissions || [];
  return <Drawer title={`${user.display_name}的生效权限`} onClose={onClose}>
    <LoadState error={state.error} missing={state.missing} loaded={!!state.data} />
    {state.data && !scopes.length && <p>暂无生效权限</p>}
    {scopes.map(scope => <section key={scope.scope_type + scope.scope_ref} className={panel}>
      <h2 className="font-semibold">{scope.scope_type} {scope.scope_ref}</h2>
      {[...groupPermissions((scope.permissions || []).map(entry => ({ ...entry, resource_type: entry.resource })))].map(([resource, entries]) =>
        <div key={resource} className="mt-3 border-t border-slate-800 pt-3 text-sm">
          <h3 className="text-sky-300">{resource}</h3>
          {entries.map(entry => <div key={entry.code} className="py-2">
            <code>{entry.code}</code><p>非生产 {entry.nonprod} · 生产 {entry.prod}</p>
            <div className="my-1 flex flex-wrap gap-1">{permissionSources(entry.bindings, entry.inherited_from).map(source =>
              <span key={source} className="rounded-full border border-sky-500/30 px-2 py-0.5 text-xs text-sky-300">{source}</span>)}</div>
            <p className="text-xs text-slate-400">{entry.bindings?.map(binding => `${binding.role_id}（${binding.subject_type}/${binding.subject_id}）`).join("、")}</p>
          </div>)}
        </div>)}
    </section>)}
  </Drawer>;
}
