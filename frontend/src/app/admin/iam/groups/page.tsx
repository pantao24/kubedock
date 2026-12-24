"use client";

import { useState } from "react";
import Modal from "@/components/ui/Modal";
import { useConfirm } from "@/components/ui/ConfirmDialog";
import { useGovernance } from "@/components/UserContext";
import { Heading, LoadState, fieldClass, panel, primaryClass, secondaryClass, useWorkspaceData, useWorkspaceRequest } from "@/components/WorkspaceData";
import { groupSourceLabel, type IAMBinding, type IAMGroup, type IAMUser } from "@/lib/iam";

const path = "iam/groups";
const blank = { id: 0, name: "", code: "", description: "", source_type: "local" };
const badge = "rounded-full border border-sky-500/30 px-2 py-0.5 text-xs text-sky-300";

export default function Page() {
  const state = useWorkspaceData<{ groups: IAMGroup[] }>(path);
  const bindings = useWorkspaceData<{ bindings: IAMBinding[] }>("iam/bindings");
  const send = useWorkspaceRequest();
  const confirm = useConfirm();
  const { currentUser, hasPermission } = useGovernance();
  const manage = currentUser?.role === "platform_admin" || hasPermission("iam:manage");
  const [editor, setEditor] = useState<IAMGroup>();
  const [members, setMembers] = useState<IAMGroup>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const rolesByGroup = new Map<string, Set<string>>();
  for (const row of bindings.data?.bindings || []) {
    if (row.subject_type !== "group") continue;
    const roles = rolesByGroup.get(row.subject_id) ?? new Set<string>();
    roles.add(row.role_id);
    rolesByGroup.set(row.subject_id, roles);
  }

  async function save(group: IAMGroup) {
    setBusy(true);
    setError("");
    try {
      const { id, name, code, description, source_type, external_id } = group;
      await send(id ? `${path}/${id}` : path, id ? "PUT" : "POST", { name: name.trim(), code: code.trim(), description, source_type, external_id });
      setEditor(undefined);
      state.reload();
      bindings.reload();
    } catch (error) { setError((error as Error).message); }
    finally { setBusy(false); }
  }

  async function remove(group: IAMGroup) {
    if (!await confirm({ title: "删除用户组", target: group.name, warning: "删除此组会级联移除该组的所有授权绑定。" })) return;
    setBusy(true);
    setError("");
    try {
      await send(`${path}/${group.id}`, "DELETE");
      state.reload();
      bindings.reload();
    } catch (error) { setError((error as Error).message); }
    finally { setBusy(false); }
  }

  return <div className="space-y-5">
    <Heading title="用户组管理">{manage && <button className={primaryClass} disabled={!state.data || busy}
      onClick={() => { setError(""); setEditor(blank); }}>+ 新建用户组</button>}</Heading>
    <LoadState error={state.error} missing={state.missing} loaded={!!state.data} />
    {error && !editor && <p role="alert" className="text-rose-400">{error}</p>}
    {state.data && <section className={panel + " overflow-x-auto"}>
      <table className="w-full min-w-[620px] text-left text-sm">
        <thead className="text-slate-400"><tr><th>组名</th><th>编码</th><th>来源</th><th>成员数</th><th>已绑定角色数</th><th>操作</th></tr></thead>
        <tbody className="divide-y divide-slate-800">{state.data.groups?.map(group => <tr key={group.id}>
          <td className="py-3 font-medium">{group.name}</td><td><code>{group.code}</code></td>
          <td><span className={badge}>{groupSourceLabel(group.source_type)}</span></td>
          <td>{group.member_count ?? "—"}</td><td>{group.role_count ?? (bindings.data ? rolesByGroup.get(String(group.id))?.size ?? 0 : "—")}</td>
          <td><div className="flex gap-2">
            <button className={secondaryClass} disabled={busy} onClick={() => setMembers(group)}>成员</button>
            {manage && <>
              <button className={secondaryClass} disabled={busy} onClick={() => { setError(""); setEditor(group); }}>编辑</button>
              <button className={secondaryClass} disabled={busy} onClick={() => void remove(group)}>删除</button>
            </>}
          </div></td>
        </tr>)}</tbody>
      </table>
      {!state.data.groups?.length && <p className="mt-4 text-sm text-slate-400">暂无用户组</p>}
    </section>}
    {editor && <Modal title={editor.id ? "编辑用户组" : "新建用户组"} busy={busy} onClose={() => setEditor(undefined)}>
      <form className="space-y-4 p-5" onSubmit={event => { event.preventDefault(); void save(editor); }}>
        <label className="block">组名<input className={fieldClass} required pattern=".*\S.*" value={editor.name}
          onChange={e => setEditor({ ...editor, name: e.target.value })} /></label>
        <label className="block">编码<input className={fieldClass} required pattern="[a-z][a-z0-9_\-]{1,31}" value={editor.code}
          onChange={e => setEditor({ ...editor, code: e.target.value })} /></label>
        <label className="block">描述<textarea className={fieldClass} value={editor.description || ""}
          onChange={e => setEditor({ ...editor, description: e.target.value })} /></label>
        {error && <p role="alert" className="text-rose-400">{error}</p>}
        <button className={primaryClass} disabled={busy}>保存</button>
      </form>
    </Modal>}
    {members && <GroupMembers group={members} manage={manage} onChanged={state.reload} onClose={() => setMembers(undefined)} />}
  </div>;
}

function GroupMembers({ group, manage, onChanged, onClose }: { group: IAMGroup; manage: boolean; onChanged: () => void; onClose: () => void }) {
  const url = `${path}/${group.id}/members`;
  const state = useWorkspaceData<{ members: { user_id: number; username: string; display_name: string }[] }>(url);
  const users = useWorkspaceData<{ users: IAMUser[] }>("iam/users");
  const send = useWorkspaceRequest();
  const [changes, setChanges] = useState<Record<number, boolean>>({});
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const current = (state.data?.members || []).map(member => ({ ...member, id: member.user_id }));
  const existing = new Set(current.map(member => member.id));
  const candidates = [...new Map([...current, ...(manage ? users.data?.users || [] : [])].map(user => [user.id, user])).values()];
  const pending = Object.entries(changes);
  const clear = (ids: number[]) => setChanges(previous => {
    const next = { ...previous };
    for (const id of ids) delete next[id];
    return next;
  });

  async function save() {
    setBusy(true);
    setError("");
    try {
      const added = pending.filter(([, checked]) => checked).map(([id]) => Number(id));
      if (added.length) {
        await send(url, "POST", { user_ids: added });
        clear(added);
      }
      for (const [id, checked] of pending) {
        if (!checked) {
          await send(`${url}/${id}`, "DELETE");
          clear([Number(id)]);
        }
      }
      onClose();
    } catch (error) {
      setError((error as Error).message);
      state.reload();
    } finally {
      onChanged();
      setBusy(false);
    }
  }

  return <Modal title={`${group.name} · 成员`} description={manage ? "勾选要加入的成员，取消勾选要移除的成员。" : undefined}
    busy={busy} onClose={onClose}>
    <div className="space-y-3 p-5">
      <LoadState error={state.error} missing={state.missing} loaded={!!state.data} />
      {manage && <LoadState error={users.error} missing={users.missing} loaded={!!users.data} />}
      <div className="max-h-72 space-y-2 overflow-y-auto">
        {state.data && candidates.map(user => <label key={user.id} className="flex items-center gap-2">
          {manage && <input type="checkbox" checked={changes[user.id] ?? existing.has(user.id)} disabled={busy}
            onChange={e => {
              const checked = e.target.checked;
              setChanges(previous => {
                const next = { ...previous };
                if (checked === existing.has(user.id)) delete next[user.id];
                else next[user.id] = checked;
                return next;
              });
            }} />}
          {user.display_name || user.username} <span className="text-xs text-slate-400">{user.username}</span>
        </label>)}
        {state.data && !candidates.length && <p>暂无成员</p>}
      </div>
      {error && <p role="alert" className="text-rose-400">{error}</p>}
      {manage && <button className={primaryClass} disabled={busy || !state.data || !pending.length} onClick={() => void save()}>保存成员变更</button>}
    </div>
  </Modal>;
}
