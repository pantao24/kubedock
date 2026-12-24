"use client";

import { permissionSources } from "@/lib/iam";
import { useState } from "react";
import Link from "next/link";
import { Link2, Plus, Search, Users as UsersIcon } from "lucide-react";
import GovernancePanel from "@/components/GovernancePanel";
import { useGovernance } from "@/components/UserContext";
import { RbacDialog } from "@/components/RbacDialog";
import {
  Drawer,
  Heading,
  LoadState,
  Select,
  fieldClass,
  panel,
  primaryClass,
  secondaryClass,
  useWorkspaceData,
  useWorkspaceRequest,
} from "@/components/WorkspaceData";
import type { IAMBinding, IAMUser } from "@/lib/iam";
import type { Team } from "@/lib/types";
import { groupPermissions, matchesSearch } from "@/lib/workspace";

const sources: Record<string, string> = {
  local: "本地",
  ldap: "LDAP",
  oa: "OA",
  oa_sync: "OA",
  scim: "OA",
  oidc: "OIDC",
};
const statuses: Record<string, { label: string; dot: string; cls: string }> = {
  active: { label: "启用", dot: "bg-emerald-500", cls: "border-emerald-500/25 bg-emerald-500/10 text-emerald-300" },
  disabled: { label: "禁用", dot: "bg-slate-500", cls: "border-slate-700 bg-slate-800/80 text-slate-400" },
  departed: { label: "离职", dot: "bg-rose-500", cls: "border-rose-500/25 bg-rose-500/10 text-rose-300" },
  transferred: { label: "已交接", dot: "bg-amber-500", cls: "border-amber-500/25 bg-amber-500/10 text-amber-300" },
};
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
  const manage =
    currentUser?.role === "platform_admin" || hasPermission("member:manage") || hasPermission("iam:manage");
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
  const teamName = (id?: string) => teams.data?.teams?.find((team) => team.id === id)?.name || id || "—";
  const roleIds = (user: IAMUser) => [
    ...new Set([
      ...(user.role_ids || []),
      ...(bindings.data?.bindings || [])
        .filter(
          (binding) =>
            (binding.subject_type === "user" && binding.subject_id === String(user.id)) ||
            (binding.subject_type === "team" && binding.subject_id === user.team_id),
        )
        .map((binding) => binding.role_id),
    ]),
  ];
  const visible = users.filter(
    (user) =>
      matchesSearch(search, user.username, user.display_name, user.email, teamName(user.team_id)) &&
      (!source || (sources[user.source_type] || user.source_type) === source) &&
      (!status || user.status === status) &&
      (!role || roleIds(user).includes(role)),
  );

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
      if (action === "handover")
        await send("members/handover", "POST", { from_member: user?.display_name, to_member: recipient });
      setEditor(undefined);
      reload();
      bindings.reload();
      void refreshGovernance();
    } catch (err) {
      setFailure((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  const selectClass =
    "h-8 rounded-lg border border-slate-700 bg-slate-900 px-2.5 text-xs text-white outline-none transition focus:border-sky-500 focus:ring-2 focus:ring-sky-500/20";

  return (
    <div className="space-y-5">
      <Heading
        title="用户与组"
        subtitle="管理本地与企业目录同步账号，查看用户生效权限并支持离职资产交接。"
      >
        <div className="flex flex-wrap items-center gap-2">
          <Link href="/admin/iam/sources" className={secondaryClass}>
            <Link2 className="h-3.5 w-3.5" aria-hidden="true" />
            对接 LDAP / OA 身份源
          </Link>
          {create && (
            <button type="button" className={primaryClass} disabled={!data} onClick={() => open("create")}>
              <Plus className="h-3.5 w-3.5" aria-hidden="true" />
              新建本地用户
            </button>
          )}
        </div>
      </Heading>

      {/* Filter Bar */}
      <div className="kd-surface flex flex-wrap items-center justify-between gap-3 rounded-xl px-4 py-3">
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative w-52">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" aria-hidden="true" />
            <input
              aria-label="搜索用户"
              placeholder="搜姓名、账号、邮箱或团队…"
              className="h-8 w-full rounded-lg border border-slate-700 bg-slate-900 pr-3 pl-8 text-xs text-white placeholder:text-slate-500 outline-none transition focus:border-sky-500 focus:ring-2 focus:ring-sky-500/20"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>
          <select aria-label="来源" value={source} onChange={(e) => setSource(e.target.value)} className={selectClass}>
            <option value="">全部来源</option>
            {[...new Set(Object.values(sources))].map((x) => (
              <option key={x} value={x}>
                {x}
              </option>
            ))}
          </select>
          <select aria-label="状态" value={status} onChange={(e) => setStatus(e.target.value)} className={selectClass}>
            <option value="">全部状态</option>
            {Object.entries(statuses).map(([k, v]) => (
              <option key={k} value={k}>
                {v.label}
              </option>
            ))}
          </select>
          <select aria-label="角色" value={role} onChange={(e) => setRole(e.target.value)} className={selectClass}>
            <option value="">全部角色</option>
            {roles.map((r) => (
              <option key={r.code} value={r.code}>
                {r.name}
              </option>
            ))}
          </select>
        </div>
        <span className="kd-num font-mono text-xs text-slate-400">
          {visible.length} / {users.length} 人
        </span>
      </div>

      <LoadState error={error} loaded={!!data} />

      {data && (
        <div className="kd-surface overflow-x-auto rounded-xl">
          <table className="w-full min-w-[780px] text-left text-xs">
            <thead className="border-b border-slate-800 bg-slate-900/50 text-[11px] font-medium tracking-wider text-slate-400 uppercase">
              <tr>
                <th className="px-5 py-3">用户</th>
                <th className="px-4 py-3">身份来源</th>
                <th className="px-4 py-3">归属团队</th>
                <th className="px-4 py-3">绑定角色</th>
                <th className="px-4 py-3">状态</th>
                <th className="px-4 py-3">最近登录</th>
                <th className="px-5 py-3 text-right">操作</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/80">
              {visible.map((user) => {
                const st = statuses[user.status] || {
                  label: user.status,
                  dot: "bg-slate-500",
                  cls: "border-slate-700 bg-slate-800/80 text-slate-300",
                };
                const avatar = (user.display_name || user.username).slice(0, 2).toUpperCase();
                return (
                  <tr key={user.id} className="transition-colors hover:bg-slate-900/50">
                    <td className="px-5 py-3.5 align-middle">
                      <div className="flex items-center gap-2.5">
                        <div className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-slate-800 font-mono text-[11px] font-semibold text-slate-300">
                          {avatar}
                        </div>
                        <div className="min-w-0">
                          <div className="text-[13px] font-medium text-white">{user.display_name}</div>
                          <div className="font-mono text-[11px] text-slate-500">{user.username}</div>
                        </div>
                      </div>
                    </td>
                    <td className="px-4 py-3.5 align-middle">
                      <span className="rounded-md border border-sky-500/25 bg-sky-500/10 px-2 py-0.5 font-mono text-[11px] font-medium text-sky-300">
                        {sources[user.source_type] || user.source_type}
                      </span>
                    </td>
                    <td className="px-4 py-3.5 align-middle text-slate-300">{teamName(user.team_id)}</td>
                    <td className="px-4 py-3.5 align-middle">
                      <div className="flex flex-wrap gap-1">
                        {roleIds(user).map((id) => (
                          <span
                            key={id}
                            className="rounded-md border border-indigo-500/20 bg-indigo-500/10 px-2 py-0.5 text-[11px] font-medium text-indigo-300"
                          >
                            {roles.find((r) => r.code === id)?.name || id}
                          </span>
                        ))}
                      </div>
                    </td>
                    <td className="px-4 py-3.5 align-middle">
                      <span className={`inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[11px] font-medium ${st.cls}`}>
                        <span className={`h-1.5 w-1.5 rounded-full ${st.dot}`} />
                        {st.label}
                      </span>
                    </td>
                    <td className="px-4 py-3.5 align-middle font-mono text-[11px] text-slate-400">
                      {user.last_login_at ? new Date(user.last_login_at).toLocaleString("zh-CN") : "—"}
                    </td>
                    <td className="px-5 py-3.5 text-right align-middle whitespace-nowrap">
                      <div className="inline-flex flex-wrap justify-end gap-1.5">
                        <button
                          type="button"
                          className="inline-flex h-7 items-center rounded-lg border border-slate-700 bg-slate-900/60 px-2.5 text-[11px] font-medium text-slate-300 transition hover:border-slate-600 hover:text-white"
                          onClick={() => setInspect(user)}
                        >
                          生效权限
                        </button>
                        {manage && user.source_type === "local" && (
                          <button
                            type="button"
                            className="inline-flex h-7 items-center rounded-lg border border-slate-700 bg-slate-900/60 px-2.5 text-[11px] font-medium text-slate-300 transition hover:border-slate-600 hover:text-white"
                            onClick={() => open("password", user)}
                          >
                            重置密码
                          </button>
                        )}
                        {manage && user.username !== currentUser?.username && (
                          <>
                            {["active", "disabled"].includes(user.status) && (
                              <button
                                type="button"
                                className="inline-flex h-7 items-center rounded-lg border border-slate-700 bg-slate-900/60 px-2.5 text-[11px] font-medium text-slate-300 transition hover:border-slate-600 hover:text-white"
                                onClick={() => open("status", user)}
                              >
                                {user.status === "active" ? "禁用" : "启用"}
                              </button>
                            )}
                            <button
                              type="button"
                              className="inline-flex h-7 items-center rounded-lg border border-amber-500/30 bg-amber-500/10 px-2.5 text-[11px] font-medium text-amber-300 transition hover:bg-amber-500/20"
                              onClick={() => open("handover", user)}
                            >
                              离职交接
                            </button>
                          </>
                        )}
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
          {!visible.length && (
            <div className="flex flex-col items-center justify-center py-12 text-center">
              <UsersIcon className="h-5 w-5 text-slate-500" aria-hidden="true" />
              <p className="mt-2 text-xs text-slate-400">暂无匹配的用户账号</p>
            </div>
          )}
        </div>
      )}

      {inspect && <EffectivePermissions user={inspect} onClose={() => setInspect(undefined)} />}

      {editor && (
        <RbacDialog
          title={
            {
              create: "新建本地用户",
              password: "重置本地密码",
              status: "确认账号状态变更",
              handover: "离职交接",
            }[editor.action]
          }
          busy={busy}
          error={failure}
          submit="确认"
          onClose={() => setEditor(undefined)}
          onSubmit={() => void save()}
        >
          {editor.user && (
            <p className="rounded-lg border border-slate-800 bg-slate-900/60 px-3 py-2 font-mono text-xs text-slate-200">
              {editor.user.display_name} · {editor.user.username}
            </p>
          )}
          {editor.action === "create" && (
            <>
              {(
                [
                  ["username", "用户名"],
                  ["display_name", "显示名称"],
                  ["email", "邮箱"],
                ] as const
              ).map(([key, label]) => (
                <label className="block" key={key}>
                  {label}
                  <input
                    required={key !== "email"}
                    type={key === "email" ? "email" : "text"}
                    className={fieldClass}
                    value={draft[key]}
                    onChange={(e) => setDraft({ ...draft, [key]: e.target.value })}
                  />
                </label>
              ))}
              <Select
                label="团队"
                value={draft.team_id}
                onChange={(team_id) => setDraft({ ...draft, team_id })}
                options={[
                  ["", "未分配"],
                  ...(teams.data?.teams || []).map((team) => [team.id, team.name] as [string, string]),
                ]}
              />
              <fieldset className="space-y-2">
                <legend className="text-xs font-medium text-slate-300">初始角色</legend>
                <div className="flex flex-wrap gap-2">
                  {roles.map((r) => (
                    <label
                      key={r.code}
                      className="inline-flex items-center gap-1.5 rounded-lg border border-slate-800 bg-slate-900/60 px-2.5 py-1.5 text-xs text-slate-200"
                    >
                      <input
                        type="checkbox"
                        checked={draft.role_ids.includes(r.code)}
                        onChange={(e) =>
                          setDraft({
                            ...draft,
                            role_ids: e.target.checked
                              ? [...draft.role_ids, r.code]
                              : draft.role_ids.filter((id) => id !== r.code),
                          })
                        }
                      />
                      {r.name}
                    </label>
                  ))}
                </div>
              </fieldset>
            </>
          )}
          {["create", "password"].includes(editor.action) && (
            <label className="block">
              密码
              <input
                type="password"
                autoComplete="new-password"
                required
                minLength={8}
                className={fieldClass}
                value={draft.password}
                onChange={(e) => setDraft({ ...draft, password: e.target.value })}
              />
            </label>
          )}
          {editor.action === "status" && (
            <p className="text-xs text-slate-300">
              将账号状态修改为<strong>{editor.user?.status === "active" ? "禁用" : "启用"}</strong>。
            </p>
          )}
          {editor.action === "handover" && (
            <Select
              label="接收人"
              required
              value={recipient}
              onChange={setRecipient}
              options={[
                ["", "选择在职接收人"],
                ...users
                  .filter((u) => u.status === "active" && u.id !== editor.user?.id)
                  .map((u) => [u.display_name, `${u.display_name} · ${u.username}`] as [string, string]),
              ]}
            />
          )}
        </RbacDialog>
      )}
    </div>
  );
}

function EffectivePermissions({ user, onClose }: { user: IAMUser; onClose: () => void }) {
  type Entry = {
    code: string;
    resource: string;
    nonprod: string;
    prod: string;
    bindings: IAMBinding[];
    inherited_from?: string | string[];
  };
  type Scope = { scope_type: string; scope_ref: string; permissions: Entry[] };
  const state = useWorkspaceData<{ scopes?: Scope[]; effective_permissions?: Scope[] }>(
    `iam/users/${encodeURIComponent(user.username)}/effective-permissions`,
  );
  const scopes = state.data?.scopes || state.data?.effective_permissions || [];
  return (
    <Drawer title={`${user.display_name} 的生效权限`} onClose={onClose}>
      <LoadState error={state.error} missing={state.missing} loaded={!!state.data} />
      {state.data && !scopes.length && <p className="text-xs text-slate-400">暂无生效权限</p>}
      {scopes.map((scope) => (
        <section key={scope.scope_type + scope.scope_ref} className={panel}>
          <h3 className="font-mono text-xs font-semibold uppercase text-white">
            {scope.scope_type} {scope.scope_ref}
          </h3>
          {[
            ...groupPermissions(
              (scope.permissions || []).map((entry) => ({ ...entry, resource_type: entry.resource })),
            ),
          ].map(([resource, entries]) => (
            <div key={resource} className="mt-3 border-t border-slate-800 pt-3 text-xs">
              <h4 className="font-medium text-sky-400">{resource}</h4>
              {entries.map((entry) => (
                <div key={entry.code} className="space-y-1 py-2">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <code className="font-mono text-[11px] text-white">{entry.code}</code>
                    <span className="font-mono text-[11px] text-slate-400">
                      非生产 {entry.nonprod} · 生产 {entry.prod}
                    </span>
                  </div>
                  <div className="flex flex-wrap gap-1">
                    {permissionSources(entry.bindings, entry.inherited_from).map((source) => (
                      <span
                        key={source}
                        className="rounded-full border border-sky-500/25 bg-sky-500/10 px-2 py-0.25 text-[10px] text-sky-300"
                      >
                        {source}
                      </span>
                    ))}
                  </div>
                  <p className="text-[11px] text-slate-500">
                    {entry.bindings
                      ?.map((binding) => `${binding.role_id}（${binding.subject_type}/${binding.subject_id}）`)
                      .join("、")}
                  </p>
                </div>
              ))}
            </div>
          ))}
        </section>
      ))}
    </Drawer>
  );
}
