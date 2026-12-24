"use client";

import Link from "next/link";
import { useState } from "react";
import { useGovernance } from "./UserContext";
import { RbacDialog } from "./RbacDialog";
import { Heading, LoadState, Select, fieldClass, panel, primaryClass, secondaryClass, useWorkspaceData, useWorkspaceRequest } from "./WorkspaceData";
import { scopeLabels, subjectLabels, type IAMBinding, type IAMGroup, type IAMUser, type ServiceAccount } from "@/lib/iam";
import type { ClusterConfig, Project, Team } from "@/lib/types";

const blank = { subject_type: "user", subject_id: "", role_id: "", scope_type: "global", scope_ref: "", reason: "" };

export default function IAMBindingsPanel({ clusterId }: { clusterId?: string }) {
  const state = useWorkspaceData<{ bindings: IAMBinding[] }>("iam/bindings");
  return clusterId === undefined
    ? <Bindings {...state} />
    : <section className={panel + " space-y-3"}>
      <Heading title="统一授权绑定"><Link className={secondaryClass} href="/admin/iam/bindings">管理授权绑定 →</Link></Heading>
      <LoadState error={state.error} missing={state.missing} loaded={!!state.data} />
      {state.data && <BindingTable rows={(state.data.bindings || []).filter(row =>
        (row.scope_type === "cluster" && row.scope_ref === String(clusterId)) ||
        (row.scope_type === "namespace" && row.scope_ref.startsWith(clusterId + "/")))} />}
    </section>;
}

function Bindings({ data, error, missing, reload }: {
  data?: { bindings: IAMBinding[] }; error?: string; missing?: boolean; reload: () => void;
}) {
  const send = useWorkspaceRequest();
  const { roles, hasPermission, currentUser } = useGovernance();
  const manage = currentUser?.role === "platform_admin" || hasPermission("grant:manage") || hasPermission("iam:manage");
  const users = useWorkspaceData<{ users: IAMUser[] }>("iam/users");
  const groups = useWorkspaceData<{ groups: IAMGroup[] }>("iam/groups");
  const accounts = useWorkspaceData<{ service_accounts: ServiceAccount[] }>("iam/service-accounts");
  const teams = useWorkspaceData<{ teams: Team[] }>("teams");
  const projects = useWorkspaceData<{ projects: Project[] }>("projects");
  const clusters = useWorkspaceData<{ clusters: ClusterConfig[] }>("clusters");
  const [subject, setSubject] = useState("");
  const [scope, setScope] = useState("");
  const [role, setRole] = useState("");
  const [draft, setDraft] = useState<typeof blank>();
  const [expires, setExpires] = useState("");
  const [revoke, setRevoke] = useState<IAMBinding>();
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  const subjectOptions: Record<string, [string, string][]> = {
    user: (users.data?.users || []).map(user => [String(user.id), `${user.display_name} · ${user.username}`]),
    group: (groups.data?.groups || []).map(group => [String(group.id), `${group.name} · ${group.code}`]),
    team: (teams.data?.teams || []).map(team => [team.id, team.name]),
    service_account: (accounts.data?.service_accounts || []).map(account => [String(account.id), account.display_name || account.name]),
  };
  const subjectState = { user: users, group: groups, team: teams, service_account: accounts };
  const selected = draft && subjectState[draft.subject_type as keyof typeof subjectState];
  const subjectName = (row: IAMBinding) => subjectOptions[row.subject_type]?.find(([id]) => id === row.subject_id)?.[1] || row.subject_id;
  const visible = (data?.bindings || []).filter(row =>
    (!subject.trim() || [subjectName(row), row.subject_id].some(x => x.toLowerCase().includes(subject.trim().toLowerCase()))) &&
    (!scope || row.scope_type === scope) && (!role || row.role_id === role));
  const roleOptions = roles.map(role => [role.code, role.name] as [string, string]);
  async function save() {
    setBusy(true);
    setFailure("");
    try {
      if (revoke) await send(`iam/bindings/${revoke.id}`, "DELETE");
      if (draft) {
        const date = expires ? new Date(expires) : null;
        if (date && date.getTime() <= Date.now()) throw new Error("请选择未来的到期时间。");
        await send("iam/bindings", "POST", { ...draft, expires_at: date?.toISOString() || null });
      }
      setDraft(undefined);
      setRevoke(undefined);
      reload();
    } catch (error) { setFailure((error as Error).message); }
    finally { setBusy(false); }
  }
  return <div className="space-y-5">
    <Heading title="授权绑定">{manage && <button className={primaryClass} disabled={!data} onClick={() => {
      setFailure(""); setExpires(""); setDraft(blank);
    }}>+ 新增授权</button>}</Heading>
    <div className="flex flex-wrap items-end gap-3">
      <label className="text-xs text-slate-400">主体<input className={fieldClass} value={subject} onChange={e => setSubject(e.target.value)} /></label>
      <Select label="角色" value={role} onChange={setRole} options={[["", "全部角色"], ...roleOptions]} />
      <Select label="作用域" value={scope} onChange={setScope} options={[["", "全部作用域"], ...Object.entries(scopeLabels)]} />
    </div>
    <LoadState error={error} missing={missing} loaded={!!data} />
    {data && <div className={panel}><BindingTable rows={visible} name={subjectName} onRevoke={manage ? row => { setFailure(""); setRevoke(row); } : undefined} /></div>}
    {(draft || revoke) && <RbacDialog title={draft ? "新增授权" : "撤销授权"} busy={busy} error={failure} submit="确认"
      onClose={() => { setDraft(undefined); setRevoke(undefined); }} onSubmit={() => void save()}>
      {revoke && <p>撤销 {subjectName(revoke)} 的 {revoke.role_id} 授权？</p>}
      {draft && <>
        <Select label="主体类型" value={draft.subject_type} onChange={subject_type => setDraft({ ...draft, subject_type, subject_id: "" })}
          options={Object.entries(subjectLabels)} />
        <Select label="主体" required value={draft.subject_id} onChange={subject_id => setDraft({ ...draft, subject_id })}
          options={[["", "请选择"], ...subjectOptions[draft.subject_type]]} />
        {selected && <LoadState error={selected.error} missing={selected.missing} loaded={!!selected.data} />}
        <Select label="角色" required value={draft.role_id} onChange={role_id => setDraft({ ...draft, role_id })}
          options={[["", "请选择"], ...roleOptions]} />
        <Select label="授权范围" value={draft.scope_type} onChange={scope_type => setDraft({ ...draft, scope_type, scope_ref: "" })}
          options={Object.entries(scopeLabels)} />
        {draft.scope_type === "project" && <Select label="项目" required value={draft.scope_ref}
          onChange={scope_ref => setDraft({ ...draft, scope_ref })}
          options={[["", "请选择"], ...(projects.data?.projects || []).map(project => [project.code, project.name] as [string,string])]} />}
        {draft.scope_type === "cluster" && <Select label="集群" required value={draft.scope_ref}
          onChange={scope_ref => setDraft({ ...draft, scope_ref })}
          options={[["", "请选择"], ...(clusters.data?.clusters || []).map(cluster => [String(cluster.id), cluster.name] as [string,string])]} />}
        {draft.scope_type === "namespace" && <label className="block">命名空间（集群 ID/命名空间）<input className={fieldClass}
          required pattern="[0-9]+/[^/]+" value={draft.scope_ref} onChange={e => setDraft({ ...draft, scope_ref: e.target.value })} /></label>}
        <label className="block">到期时间（留空为永久）<input type="datetime-local" className={fieldClass} value={expires} onChange={e => setExpires(e.target.value)} /></label>
        <label className="block">授权原因<input className={fieldClass} value={draft.reason} onChange={e => setDraft({ ...draft, reason: e.target.value })} /></label>
      </>}
    </RbacDialog>}
  </div>;
}

function BindingTable({ rows, name, onRevoke }: { rows: IAMBinding[]; name?: (row: IAMBinding) => string; onRevoke?: (row: IAMBinding) => void }) {
  if (!rows.length) return <p className="text-sm text-slate-400">暂无符合条件的授权绑定</p>;
  return <div className="overflow-x-auto"><table className="w-full min-w-[550px] text-left text-sm">
    <thead className="text-slate-400"><tr><th>主体</th><th>角色</th><th>范围</th><th>有效期</th>{onRevoke && <th>操作</th>}</tr></thead>
    <tbody className="divide-y divide-slate-800">{rows.map(row => <tr key={row.id}>
      <td className="py-3">{subjectLabels[row.subject_type] || row.subject_type} · {name?.(row) || row.subject_id}</td>
      <td>{row.role_id}</td><td>{scopeLabels[row.scope_type] || row.scope_type} {row.scope_ref}</td>
      <td>{row.expires_at ? new Date(row.expires_at).toLocaleString("zh-CN") : "永久"}</td>
      {onRevoke && <td><button className={secondaryClass} onClick={() => onRevoke(row)}>撤销</button></td>}
    </tr>)}</tbody>
  </table></div>;
}
