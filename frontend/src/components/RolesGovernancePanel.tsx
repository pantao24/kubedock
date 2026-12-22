"use client";

import { useCallback, useEffect, useState } from "react";
import { Box, Copy, KeyRound, Layers, Lock, Plus, ShieldCheck, Trash2 } from "lucide-react";
import { rbacRequest } from "@/lib/api";
import { getRoleMeta, type PermissionItem, type RoleDefinition } from "@/lib/types";
import { useGovernance } from "./UserContext";
import { fieldClass, primaryClass, RbacDialog, secondaryClass } from "./RbacDialog";

const groups = [
  { id: "apps", name: "应用与交付", icon: Box, tone: "text-sky-300 bg-sky-500/10" },
  { id: "cluster_nonprod", name: "集群非生产空间", icon: Layers, tone: "text-emerald-300 bg-emerald-500/10" },
  { id: "cluster_prod", name: "集群生产空间", icon: Lock, tone: "text-amber-300 bg-amber-500/10" },
  { id: "governance", name: "集群与平台治理", icon: ShieldCheck, tone: "text-indigo-300 bg-indigo-500/10" },
] as const;

type RoleInput = Pick<RoleDefinition, "code" | "name" | "description" | "permissions">;
type EditMode = "create" | "edit" | "view";
const blank: RoleInput = { name: "", code: "", description: "", permissions: [] };

export default function RolesGovernancePanel() {
  const { roles, refreshRoles, hasPermission } = useGovernance();
  const manage = hasPermission("org:manage");
  const [catalog, setCatalog] = useState<PermissionItem[]>([]);
  const [mode, setMode] = useState<EditMode | null>(null);
  const [draft, setDraft] = useState<RoleInput>(blank);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const readOnly = mode === "view" || !manage;
  const load = useCallback(async () => {
    setError("");
    try {
      const [data] = await Promise.all([
        rbacRequest<{ permissions: PermissionItem[] }>("rbac/catalog"),
        refreshRoles(),
      ]);
      setCatalog(data.permissions);
    } catch {
      setError("无法加载角色或权限目录，请重试。");
    }
  }, [refreshRoles]);
  useEffect(() => {
    void load();
  }, [load]);

  function open(next: EditMode, role?: RoleDefinition) {
    setError("");
    setNotice("");
    setMode(next);
    setDraft(
      role
        ? {
            code: next === "create" ? "" : role.code,
            name: next === "create" ? role.name + " 副本" : role.name,
            description: role.description,
            permissions: role.permissions,
          }
        : blank,
    );
  }
  function toggle(codes: string[], checked: boolean) {
    setDraft((prev) => ({
      ...prev,
      permissions: checked
        ? [...new Set([...prev.permissions, ...codes])]
        : prev.permissions.filter((code) => !codes.includes(code)),
    }));
  }
  async function save() {
    if (readOnly || !mode) return;
    if (!/^[a-z][a-z0-9_-]{1,31}$/.test(draft.code)) {
      setError("角色代码需为 2 至 32 位，以小写字母开头，仅可包含小写字母、数字、下划线和连字符。");
      return;
    }
    if (!draft.name.trim()) {
      setError("请填写角色名称。");
      return;
    }
    setSaving(true);
    setError("");
    try {
      const role = await rbacRequest<RoleDefinition>(
        mode === "edit" ? `roles/${draft.code}` : "roles",
        mode === "edit" ? "PUT" : "POST",
        { ...draft, name: draft.name.trim(), description: draft.description.trim() },
      );
      setMode(null);
      setNotice(`已保存「${role.name}」，共 ${role.permissions.length} 项权限。`);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存角色失败。");
    } finally {
      setSaving(false);
    }
  }
  async function remove(role: RoleDefinition) {
    if (!manage || role.is_builtin || !window.confirm(`确认删除角色「${role.name}」？删除后无法恢复。`))
      return;
    setSaving(true);
    setNotice("");
    setError("");
    try {
      await rbacRequest(`roles/${role.code}`, "DELETE");
      setNotice(`已删除角色「${role.name}」。`);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "删除角色失败。");
    } finally {
      setSaving(false);
    }
  }
  return (
    <section className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold text-white">
            角色与权限{" "}
            <span className="ml-1 text-xs font-normal text-slate-400">
              {roles.length} 个角色 · {catalog.length} 项权限
            </span>
          </h2>
          <p className="mt-1 text-xs text-slate-400">
            角色决定可执行的操作，团队归属、项目范围和临时授权决定可访问的命名空间。
          </p>
        </div>
        {manage && (
          <button
            className={primaryClass}
            disabled={saving || !catalog.length}
            onClick={() => open("create")}
          >
            <Plus size={15} />
            新建自定义角色
          </button>
        )}
      </div>
      {!mode && error && (
        <div
          role="alert"
          className="rounded-xl border border-rose-500/30 bg-rose-500/10 p-3 text-xs text-rose-300"
        >
          {error}{" "}
          <button className="ml-2 underline" onClick={load}>
            重新加载
          </button>
        </div>
      )}
      {notice && (
        <p role="status" className="text-xs text-emerald-300">
          {notice}
        </p>
      )}
      {!catalog.length && !error && (
        <p className="py-8 text-center text-xs text-slate-400">正在加载权限目录…</p>
      )}
      <div className="grid gap-4 xl:grid-cols-2">
        {!!catalog.length &&
          roles.map((role) => {
            const meta = getRoleMeta(role.code, roles);
            const view = !manage || role.code === "platform_admin";
            return (
              <article
                key={role.code}
                className="flex min-w-0 flex-col rounded-2xl border border-slate-800 bg-[#0f1629] p-5"
              >
                <div className="flex items-start gap-3">
                  <div
                    className={`grid h-10 w-10 shrink-0 place-items-center rounded-xl border ${meta.color}`}
                  >
                    <KeyRound size={18} />
                  </div>
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <h3 className="break-all text-sm font-semibold text-white">{meta.label}</h3>
                      <span className={`rounded-md border px-1.5 py-0.5 text-[10px] ${meta.color}`}>
                        {role.is_builtin ? "系统内置" : "自定义"}
                      </span>
                    </div>
                    <code className="break-all text-[11px] text-slate-400">{role.code}</code>
                  </div>
                  <span className="shrink-0 text-xs tabular-nums text-slate-400">
                    <strong className="text-base text-white">{role.permissions.length}</strong> /{" "}
                    {catalog.length} 项
                  </span>
                </div>
                <p className="my-3 break-words text-xs leading-5 text-slate-400">
                  {role.description || "暂无角色说明"}
                </p>
                <div className="mb-4 flex-1 space-y-2.5">
                  {groups.map(({ id, name, tone }) => {
                    const selected = catalog.filter(
                      (p) => p.group === id && role.permissions.includes(p.code),
                    );
                    return (
                      selected.length > 0 && (
                        <div key={id} className="flex flex-wrap gap-1.5">
                          <span className="w-24 py-1 text-[11px] text-slate-400">{name}</span>
                          <div className="flex min-w-40 flex-1 flex-wrap gap-1">
                            {selected.map((p) => (
                              <span
                                key={p.code}
                                title={p.description}
                                className={`rounded-md px-2 py-1 text-[11px] ${tone}`}
                              >
                                {p.label}
                              </span>
                            ))}
                          </div>
                        </div>
                      )
                    );
                  })}
                  {!role.permissions.length && <p className="text-xs text-slate-400">尚未分配权限</p>}
                </div>
                <div className="flex flex-wrap items-center gap-2 border-t border-slate-800 pt-3">
                  <button
                    disabled={saving}
                    className={secondaryClass}
                    onClick={() => open(view ? "view" : "edit", role)}
                  >
                    {view ? "查看权限" : "编辑权限"}
                  </button>
                  {manage && (
                    <button disabled={saving} className={secondaryClass} onClick={() => open("create", role)}>
                      <Copy size={13} />
                      复制为模板
                    </button>
                  )}
                  {manage && !role.is_builtin && (
                    <button
                      disabled={saving}
                      className="ml-auto inline-flex items-center gap-1 rounded-lg p-2 text-xs text-rose-300 hover:bg-rose-500/10"
                      onClick={() => remove(role)}
                    >
                      <Trash2 size={13} />
                      删除
                    </button>
                  )}
                </div>
              </article>
            );
          })}
      </div>
      {mode && (
        <RbacDialog
          wide
          title={mode === "create" ? "新建自定义角色" : readOnly ? "查看权限" : "编辑权限"}
          busy={saving}
          error={error}
          onSubmit={save}
          submit={readOnly ? undefined : "保存角色"}
          onClose={() => {
            setMode(null);
            setError("");
          }}
        >
          <div className="grid gap-3 sm:grid-cols-2">
            <label>
              角色代码
              <input
                required
                className={fieldClass}
                disabled={mode !== "create"}
                value={draft.code}
                onChange={(e) => setDraft({ ...draft, code: e.target.value })}
                placeholder="例如 release_ops"
                maxLength={32}
              />
            </label>
            <label>
              角色名称
              <input
                required
                className={fieldClass}
                disabled={readOnly}
                value={draft.name}
                onChange={(e) => setDraft({ ...draft, name: e.target.value })}
                placeholder="例如 发布运维"
              />
            </label>
            <label className="sm:col-span-2">
              角色说明
              <input
                className={fieldClass}
                disabled={readOnly}
                value={draft.description}
                onChange={(e) => setDraft({ ...draft, description: e.target.value })}
                placeholder="说明适用人员和职责"
              />
            </label>
          </div>
          <div className="flex flex-wrap justify-between gap-1">
            <strong>
              已选 {draft.permissions.length} / {catalog.length} 项权限
            </strong>
            {draft.code === "platform_admin" && mode === "view" && (
              <span className="text-amber-300">
                平台管理员必须保留全部 {catalog.length} 项权限，无法取消。
              </span>
            )}
          </div>
          <div className="grid items-start gap-3 md:grid-cols-2">
            {groups.map(({ id, name, icon: Icon, tone }) => {
              const items = catalog.filter((p) => p.group === id);
              const all = items.every((p) => draft.permissions.includes(p.code));
              return (
                <section key={id} className="rounded-xl border border-slate-800 bg-[#0f1629] p-3">
                  <div className="mb-2 flex items-center gap-2">
                    <Icon size={20} className={`rounded p-0.5 ${tone}`} />
                    <h3 className="font-semibold text-white">{name}</h3>
                    {!readOnly && (
                      <button
                        type="button"
                        className="ml-auto text-sky-300"
                        onClick={() =>
                          toggle(
                            items.map((p) => p.code),
                            !all,
                          )
                        }
                      >
                        {all ? "取消全选" : "全选"}
                      </button>
                    )}
                  </div>
                  {items.map((p) => (
                    <label
                      key={p.code}
                      className="flex items-start gap-2.5 rounded-lg px-2 py-1.5 hover:bg-slate-800/50"
                    >
                      <input
                        type="checkbox"
                        className="mt-0.5 accent-sky-500"
                        checked={draft.permissions.includes(p.code)}
                        disabled={readOnly}
                        onChange={(e) => toggle([p.code], e.target.checked)}
                      />
                      <span>
                        <span className="font-medium text-slate-200">{p.label}</span>
                        <span className="mt-0.5 block text-[11px] leading-4 text-slate-400">
                          {p.description}
                        </span>
                      </span>
                    </label>
                  ))}
                </section>
              );
            })}
          </div>
        </RbacDialog>
      )}
    </section>
  );
}
