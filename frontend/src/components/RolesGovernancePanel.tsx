"use client";

import { useCallback, useEffect, useState } from "react";
import { Box, Copy, KeyRound, Layers, Lock, Plus, ShieldCheck, Trash2 } from "lucide-react";
import { rbacRequest } from "@/lib/api";
import {
  getRoleMeta,
  type ActionState,
  type Rules,
  type RoleInput,
  type PermissionItem,
  type RoleDefinition,
} from "@/lib/types";
import { useWorkspaceData } from "./WorkspaceData";
import type { IAMBinding } from "@/lib/iam";
import { useGovernance } from "./UserContext";
import { fieldClass, primaryClass, RbacDialog, secondaryClass } from "./RbacDialog";

const groups = [
  { id: "apps", name: "应用交付", icon: Box, tone: "text-sky-300 bg-sky-500/10" },
  { id: "resources", name: "资源操作", icon: Layers, tone: "text-emerald-300 bg-emerald-500/10" },
  { id: "cluster_ops", name: "集群运维", icon: Lock, tone: "text-amber-300 bg-amber-500/10" },
  { id: "governance", name: "平台治理", icon: ShieldCheck, tone: "text-indigo-300 bg-indigo-500/10" },
] as const;

const states = {
  allow: { label: "允许", style: "text-emerald-300 border-emerald-500/30 bg-emerald-500/10" },
  approve: { label: "需审批", style: "text-amber-300 border-amber-500/30 bg-amber-500/10" },
  deny: { label: "显式禁止", style: "text-rose-300 border-rose-500/30 bg-rose-500/10" },
};
function supportsProd(code: string) {
  return (
    code.startsWith("resource:") ||
    [
      "release:deploy",
      "release:rollback",
      "cluster:yaml_apply",
      "cluster:drift_sync",
      "cluster:drift_adopt",
    ].includes(code)
  );
}
function Counts({ title, rules }: { title: string; rules: Rules }) {
  return (
    <div className="flex flex-wrap items-center gap-2 text-[11px]">
      <span className="w-24 text-slate-400">{title}</span>
      {(Object.keys(states) as ActionState[]).map((key) => (
        <span key={key} className={`rounded-md border px-2 py-1 tabular-nums ${states[key].style}`}>
          {states[key].label} {Object.values(rules).filter((v) => v === key).length}
        </span>
      ))}
    </div>
  );
}
type EditMode = "create" | "edit" | "view";
const blank: RoleInput = { name: "", code: "", description: "", rules: {}, prod_rules: {} };

export default function RolesGovernancePanel() {
  const { currentUser, roles, refreshRoles, hasPermission } = useGovernance();
  const bindings = useWorkspaceData<{ bindings: IAMBinding[] }>("iam/bindings");
  const manage = hasPermission("role:define");
  const [catalog, setCatalog] = useState<PermissionItem[]>([]);
  const [permissionQuery, setPermissionQuery] = useState("");
  const [mode, setMode] = useState<EditMode | null>(null);
  const [draft, setDraft] = useState<RoleInput>(blank);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const query = permissionQuery.trim().toLowerCase();
  const visibleGroups = groups.map((group) => {
    const groupItems = catalog.filter((item) => item.group === group.id);
    const items = groupItems.filter((item) =>
      [item.code, item.label, item.group, item.group_label, group.name]
        .some((value) => value.toLowerCase().includes(query)),
    );
    return { ...group, groupItems, items };
  }).filter(({ items }) => items.length > 0);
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
    setPermissionQuery("");
    setDraft(
      role
        ? {
            code: next === "create" ? "" : role.code,
            name: next === "create" ? role.name + " 副本" : role.name,
            description: role.description,
            rules: { ...role.rules },
            prod_rules: { ...role.prod_rules },
          }
        : blank,
    );
  }
  function selector(item: PermissionItem, field: "rules" | "prod_rules") {
    const value = draft[field][item.code];
    return (
      <select
        aria-label={item.label + (field === "rules" ? " 非生产或全局" : " 生产环境")}
        disabled={readOnly || saving}
        value={value ?? ""}
        className={`w-full rounded-lg border px-2 py-2 text-xs font-medium outline-none focus:ring-2 focus:ring-sky-500/50 ${value ? states[value].style : "border-slate-700 bg-slate-900 text-slate-400"}`}
        onChange={(e) => {
          const next = { ...draft[field] };
          if (e.target.value) next[item.code] = e.target.value as ActionState;
          else delete next[item.code];
          setDraft({ ...draft, [field]: next });
        }}
      >
        <option className="bg-slate-900 text-white" value="">
          未授予（默认拒绝）
        </option>
        <option className="bg-slate-900 text-white" value="allow">
          直接允许
        </option>
        {item.supports_approve && (
          <option className="bg-slate-900 text-white" value="approve">
            需审批
          </option>
        )}
        <option className="bg-slate-900 text-white" value="deny">
          显式禁止
        </option>
      </select>
    );
  }
  function setGroupState(items: PermissionItem[], state: ActionState) {
    setDraft((previous) => {
      const rules = { ...previous.rules };
      const prod_rules = { ...previous.prod_rules };
      for (const item of items) {
        if (state === "approve" && !item.supports_approve) continue;
        rules[item.code] = state;
        if (supportsProd(item.code)) prod_rules[item.code] = state;
      }
      return { ...previous, rules, prod_rules };
    });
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
      setNotice(`已保存「${role.name}」。`);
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
            const boundCount = new Set(bindings.data?.bindings?.filter(binding => binding.role_id === role.code)
              .map(binding => binding.subject_type + ":" + binding.subject_id)).size;
            const meta = getRoleMeta(role.code, roles);
            const view = !manage || role.code === "platform_admin" || currentUser?.role === role.code;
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
                    <span className="ml-2 text-xs text-slate-400">已绑定主体 {bindings.data ? boundCount : "—"}</span>
                    {role.all_namespaces && <span className="ml-2 text-[11px] text-sky-300">全部命名空间</span>}
                  </div>
                </div>
                <p className="my-3 break-words text-xs leading-5 text-slate-400">
                  {role.description || "暂无角色说明"}
                </p>
                <div className="mb-4 flex-1 space-y-2.5">
                  <Counts title="非生产 / 全局" rules={role.rules} />
                  <Counts title="生产环境" rules={role.prod_rules} />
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
                  {!view && !role.is_builtin && (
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
          <div className="rounded-xl border border-sky-500/20 bg-sky-500/10 px-4 py-3 leading-5 text-sky-200">
            {draft.code === "platform_admin" && readOnly
              ? "平台管理员必须保留全部 48 项权限，仍须遵守强制审批策略。"
              : "生产规则独立生效。未授予时可通过临时授权补充权限，显式禁止会阻止临时授权。"}
            {manage && readOnly && draft.code === currentUser?.role && draft.code !== "platform_admin" && (
              <p>无法修改自己当前使用的角色，请由其他角色管理员处理。</p>
            )}
            <p className="text-slate-400">
              当前仅支持生产扩缩容和生产发布审批。非生产操作设置为需审批时将被阻止。
            </p>
          </div>
          <input
            type="search"
            aria-label="搜索权限"
            placeholder="搜索动作代码、名称或分组"
            className={fieldClass}
            value={permissionQuery}
            onChange={(event) => setPermissionQuery(event.target.value)}
          />
          <div className="max-h-[48dvh] overflow-auto rounded-xl border border-slate-800">
            <table className="w-full min-w-[570px] text-left">
              <thead className="sticky top-0 z-10 bg-slate-900 text-slate-400">
                <tr>
                  <th scope="col" className="px-4 py-2">操作与范围</th>
                  <th scope="col" className="w-44 px-2 py-2">非生产 / 全局</th>
                  <th scope="col" className="w-44 px-2 py-2">生产环境</th>
                </tr>
              </thead>
              {query && visibleGroups.length === 0 && (
                <tbody>
                  <tr><td colSpan={3} className="px-4 py-3 text-slate-400">未找到匹配的权限</td></tr>
                </tbody>
              )}
              {visibleGroups.map(({ id, name, icon: Icon, tone, groupItems, items }) => (
                <tbody key={id} className="divide-y divide-slate-800">
                  <tr>
                    <th colSpan={3} scope="rowgroup" className="border-y border-slate-800 bg-[#0f1629] px-4 py-3 text-white">
                      <div className="flex flex-wrap items-center gap-2">
                        <h3 className="flex items-center gap-2 font-semibold">
                          <Icon size={22} aria-hidden="true" className={`rounded p-1 ${tone}`} />
                          {name}
                          <span className="text-slate-400">{items.length} / {groupItems.length}</span>
                        </h3>
                        {!readOnly && (Object.keys(states) as ActionState[]).map((state) => (
                          <button
                            key={state}
                            type="button"
                            className={secondaryClass}
                            aria-label={`${name}整组${states[state].label}`}
                            disabled={saving || (state === "approve" && !groupItems.some((item) => item.supports_approve))}
                            onClick={() => setGroupState(groupItems, state)}
                          >
                            整组{states[state].label}
                          </button>
                        ))}
                        </div>
                      </th>
                    </tr>
                    {items.map((item) => (
                      <tr key={item.code} className="hover:bg-slate-800/30">
                        <td className="px-4 py-2">
                          <span className="font-semibold text-white">{item.label}</span>{" "}
                          <code className="text-[10px] text-slate-400">{item.code}</code>
                          <p className="mt-1 text-[11px] text-slate-400">{item.description}</p>
                        </td>
                        <td className="p-2">{selector(item, "rules")}</td>
                        <td className="p-2">
                          {supportsProd(item.code) ? (
                            selector(item, "prod_rules")
                          ) : (
                            <span className="block text-center text-[11px] text-slate-400">全局生效</span>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
              ))}
            </table>
          </div>
        </RbacDialog>
      )}
    </section>
  );
}
