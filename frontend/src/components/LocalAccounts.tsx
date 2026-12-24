"use client";

import { useCallback, useEffect, useState } from "react";
import { rbacRequest } from "@/lib/api";
import type { RoleDefinition } from "@/lib/types";
import Modal from "./ui/Modal";
import ConfirmDialog from "./ui/ConfirmDialog";
import { useToast } from "./ui/Toast";

type Account = { username: string; display_name?: string; role: string; disabled: boolean };
type Action =
  | { kind: "create" }
  | { kind: "role" | "password" | "toggle"; account: Account };

const field = "mb-3 mt-1 block w-full rounded-lg border border-slate-700 bg-slate-900 p-2";
const button = "rounded-lg border border-slate-700 px-3 py-2 text-xs text-sky-300 disabled:opacity-50";

export default function LocalAccounts({ roles }: { roles: RoleDefinition[] }) {
  const [users, setUsers] = useState<Account[]>([]);
  const [action, setAction] = useState<Action>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [loadError, setLoadError] = useState("");
  const { toast, notify } = useToast();
  const load = useCallback(async () => {
    try {
      const result = await rbacRequest<Account[]>("users");
      setUsers(result ?? []);
      setLoadError("");
    } catch (err) {
      setLoadError(err instanceof Error ? err.message : "无法读取本地账号");
    }
  }, []);
  useEffect(() => { void load(); }, [load]);

  function open(next: Action) {
    setError("");
    setAction(next);
  }

  async function save(body: Record<string, FormDataEntryValue | boolean>) {
    if (!action || busy) return;
    setBusy(true);
    setError("");
    try {
      if (action.kind === "create") await rbacRequest("users", "POST", body);
      else await rbacRequest(`users/${encodeURIComponent(action.account.username)}`, "PUT", body);
      setAction(undefined);
      notify("本地账号已更新");
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "账号更新失败");
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="space-y-3 rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
      <header className="flex items-center justify-between gap-2">
        <h3 className="text-sm font-semibold text-white">本地登录账号管理</h3>
        <button className={button} onClick={() => open({ kind: "create" })}>新建本地账号</button>
      </header>
      {toast}
      {loadError && <p role="alert" className="text-sm text-rose-400">{loadError}</p>}
      {users.map((account) => (
        <div key={account.username} className="flex flex-wrap items-center justify-between gap-2 border-t border-slate-800 pt-3 text-sm">
          <div>{account.username} · {account.role} · {!account.disabled ? "已启用" : "已禁用"}</div>
          <div className="flex gap-2">
            <button className={button} onClick={() => open({ kind: "toggle", account })}>{!account.disabled ? "禁用" : "启用"}</button>
            <button className={button} onClick={() => open({ kind: "role", account })}>更改角色</button>
            <button className={button} onClick={() => open({ kind: "password", account })}>重置密码</button>
          </div>
        </div>
      ))}
      {action?.kind === "toggle" && <ConfirmDialog
        title={`${!action.account.disabled ? "禁用" : "启用"} ${action.account.username}？`}
        busy={busy} error={error} onClose={() => setAction(undefined)}
        onConfirm={() => save({ disabled: !action.account.disabled })} />}
      {action && action.kind !== "toggle" && (
        <Modal title={action.kind === "create" ? "新建本地账号" : action.kind === "role" ? "更改角色" : "重置密码"}
          description={action.kind === "create" ? undefined : action.account.username}
          busy={busy} onClose={() => setAction(undefined)}>
          <form className="p-5 text-sm" onSubmit={(event) => {
            event.preventDefault();
            void save(Object.fromEntries(new FormData(event.currentTarget)));
          }}>
            {action.kind === "create" && <>
              <label>用户名<input className={field} name="username" autoComplete="off" required /></label>
              <label>显示名称<input className={field} name="display_name" /></label>
            </>}
            {action.kind !== "role" && <label>新密码<input className={field} name="password" type="password" autoComplete="new-password" required /></label>}
            {action.kind !== "password" && <label>角色<select className={field} name="role" required
              defaultValue={action.kind === "role" ? action.account.role : "developer"}>
              <option value="" disabled>选择角色</option>
              {roles.map((role) => <option key={role.code} value={role.code}>{role.name}</option>)}
            </select></label>}
            {error && <p role="alert" className="mb-3 text-rose-400">{error}</p>}
            <button className={button} disabled={busy}>保存</button>
          </form>
        </Modal>
      )}
    </section>
  );
}
