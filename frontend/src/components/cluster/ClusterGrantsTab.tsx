"use client";

import IAMBindingsPanel from "../IAMBindingsPanel";

import { useCallback, useEffect, useState } from "react";
import { Ban, Clock, KeyRound, Plus, User, Users } from "lucide-react";
import { rbacRequest } from "@/lib/api";
import { systemNamespaces } from "@/lib/clusterPermissions";
import {
  getRoleMeta,
  type ClusterNamespaceGrant,
  type ClusterNamespaceInfo,
  type Team,
  type TeamMember,
} from "@/lib/types";
import { useGovernance } from "@/components/UserContext";
import { RbacDialog, fieldClass, primaryClass, secondaryClass } from "@/components/RbacDialog";

const presets = [
  [2, "2 小时"],
  [24, "24 小时"],
  [168, "7 天"],
  [720, "30 天"],
  [0, "长期有效"],
] as const;
const date = (value: string) =>
  new Date(value).toLocaleString("zh-CN", { dateStyle: "medium", timeStyle: "short", hour12: false });

interface Props {
  clusterId: string;
  namespaces: ClusterNamespaceInfo[];
  onChange: () => void;
}

export default function ClusterGrantsTab({ clusterId, namespaces, onChange }: Props) {
  const { roles, refreshRoles } = useGovernance();
  const [members, setMembers] = useState<TeamMember[]>([]);
  const [teams, setTeams] = useState<Team[]>([]);
  const [grants, setGrants] = useState<ClusterNamespaceGrant[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [open, setOpen] = useState(false);
  const [namespace, setNamespace] = useState("");
  const [subjectType, setSubjectType] = useState<"member" | "team">("member");
  const [subjectId, setSubjectId] = useState("");
  const [role, setRole] = useState("");
  const [hours, setHours] = useState(24);
  const [reason, setReason] = useState("");
  const [now, setNow] = useState(Date.now);
  const available = namespaces.filter((ns) => !systemNamespaces.has(ns.name));
  const path = `clusters/${clusterId}/grants`;
  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const [g, m, t] = await Promise.all([
        rbacRequest<{ grants: ClusterNamespaceGrant[] }>(path),
        rbacRequest<{ members: TeamMember[] }>("members"),
        rbacRequest<{ teams: Team[] }>("teams"),
        refreshRoles(),
      ]);
      setGrants(g.grants);
      setMembers(m.members.filter((item) => item.status === "active"));
      setTeams(t.teams);
      setNow(Date.now());
    } catch (err) {
      setError(err instanceof Error ? err.message : "授权列表加载失败。");
    } finally {
      setLoading(false);
    }
  }, [path, refreshRoles]);
  useEffect(() => {
    void load();
  }, [load]);

  const nextExpiry = grants.reduce((next, g) => {
    const at = g.expires_at ? Date.parse(g.expires_at) : 0;
    return !g.expired && at > now ? Math.min(next, at) : next;
  }, Infinity);
  useEffect(() => {
    if (!Number.isFinite(nextExpiry)) return;
    const timer = setTimeout(() => setNow(Date.now()), Math.min(nextExpiry - Date.now() + 50, 2147483647));
    return () => clearTimeout(timer);
  }, [nextExpiry, now]);

  function start() {
    setNamespace("");
    setSubjectId("");
    setSubjectType("member");
    setRole("");
    setHours(24);
    setReason("");
    setError("");
    setNotice("");
    setOpen(true);
  }
  async function create() {
    if (!available.some((item) => item.name === namespace) || !subjectId || !role || !reason.trim()) {
      setError("请选择授权范围、对象和角色，并填写授权原因。");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const grant = await rbacRequest<ClusterNamespaceGrant>(path, "POST", {
        namespace,
        subject_type: subjectType,
        subject_id: subjectId,
        role_code: role,
        reason: reason.trim(),
        ...(hours ? { ttl_hours: hours } : {}),
      });
      setGrants((prev) => [grant, ...prev]);
      setOpen(false);
      setNotice(`已为「${grant.subject_name}」授予 ${grant.namespace} 的访问权限。`);
      onChange();
    } catch (err) {
      setError(err instanceof Error ? err.message : "新增授权失败。");
    } finally {
      setBusy(false);
    }
  }
  async function revoke(grant: ClusterNamespaceGrant) {
    if (
      !window.confirm(
        `立即撤销「${grant.subject_name}」在 ${grant.namespace} 的这条授权？其他来源的权限将保留。`,
      )
    )
      return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await rbacRequest(`${path}/${grant.id}`, "DELETE");
      setGrants((prev) => prev.filter((g) => g.id !== grant.id));
      setNotice(`已撤销「${grant.subject_name}」的授权。`);
      onChange();
    } catch (err) {
      setError(err instanceof Error ? err.message : "撤销授权失败。");
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="space-y-4">
    <IAMBindingsPanel clusterId={clusterId} />
    <section className="overflow-hidden rounded-2xl border border-slate-800 bg-[#0f1629]">
      <div className="flex flex-wrap items-center justify-between gap-3 p-5">
        <div>
          <h2 className="flex items-center gap-2 text-sm font-semibold text-white">
            <KeyRound className="text-sky-300" size={16} />
            命名空间授权
          </h2>
          <p className="mt-1 text-xs text-slate-400">
            授权仅在选定的命名空间内生效。到期或撤销后，成员仍保留其他来源的权限。
          </p>
        </div>
        <button
          className={primaryClass}
          disabled={loading || busy || !available.length || !roles.length}
          onClick={start}
        >
          <Plus size={15} />
          新增临时特批授权
        </button>
      </div>
      {!loading && !available.length && (
        <p className="px-5 pb-4 text-xs text-amber-300">
          暂无可授权的业务命名空间，请先确认集群连接和命名空间。
        </p>
      )}
      {!open && error && (
        <p role="alert" className="px-5 pb-4 text-xs text-rose-300">
          {error}{" "}
          <button onClick={load} className="ml-2 underline">
            重新加载
          </button>
        </p>
      )}
      {notice && (
        <p role="status" className="px-5 pb-4 text-xs text-emerald-300">
          {notice}
        </p>
      )}
      <div className="overflow-x-auto">
        <table className="w-full min-w-[880px] text-left text-xs text-slate-300">
          <thead className="border-y border-slate-800 bg-slate-900/60 text-slate-400">
            <tr>
              {["授权对象", "命名空间", "授予角色", "有效期 / 状态", "授权原因", "操作人", "操作"].map(
                (title) => (
                  <th className="whitespace-nowrap px-4 py-3 font-medium" key={title}>
                    {title}
                  </th>
                ),
              )}
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-800">
            {grants.map((g) => {
              const expired = g.expired || (!!g.expires_at && Date.parse(g.expires_at) <= now);
              const Icon = g.subject_type === "member" ? User : Users;
              const meta = getRoleMeta(g.role_code, roles);
              return (
                <tr key={g.id} className="hover:bg-slate-900/50">
                  <td className="px-4 py-4">
                    <div className="flex items-center gap-2 font-medium text-white">
                      <Icon size={15} className="text-sky-300" />
                      {g.subject_name}
                    </div>
                    <div className="mt-1 text-[11px] text-slate-400">
                      {g.subject_type === "member" ? "成员" : "团队"} · {g.subject_id}
                    </div>
                  </td>
                  <td className="break-all px-4 py-4 font-mono">{g.namespace}</td>
                  <td className="px-4 py-4">
                    <span className={`inline-block rounded-md border px-2 py-1 ${meta.color}`}>
                      {meta.label}
                    </span>
                  </td>
                  <td className="whitespace-nowrap px-4 py-4">
                    <span
                      className={`inline-flex items-center gap-1 ${expired ? "text-slate-400" : "text-emerald-300"}`}
                    >
                      <Clock size={12} />
                      {expired ? "已过期" : "有效"}
                    </span>
                    <div className="mt-1 text-[11px] text-slate-400">
                      {g.expires_at ? date(g.expires_at) : "长期有效"}
                    </div>
                  </td>
                  <td className="max-w-60 break-words px-4 py-4">{g.reason || "—"}</td>
                  <td className="px-4 py-4" title={date(g.created_at)}>
                    {members.find((m) => m.username === g.granted_by)?.display_name || g.granted_by}
                  </td>
                  <td className="whitespace-nowrap px-4 py-4">
                    <button
                      disabled={busy}
                      className="inline-flex items-center gap-1 text-rose-300 hover:underline disabled:opacity-50"
                      onClick={() => revoke(g)}
                    >
                      <Ban size={13} />
                      {expired ? "移除记录" : "立即撤销"}
                    </button>
                  </td>
                </tr>
              );
            })}
            {!grants.length && (
              <tr>
                <td colSpan={7} className="py-12 text-center text-slate-400">
                  {loading ? "正在加载授权…" : error ? "无法显示授权记录" : "暂无特批授权"}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
      {open && (
        <RbacDialog
          title="新增临时特批授权"
          onClose={() => {
            setOpen(false);
            setError("");
          }}
          busy={busy}
          onSubmit={create}
          submit="确认授权"
          error={error}
        >
          <label className="block">
            业务命名空间
            <select
              className={fieldClass}
              required
              value={namespace}
              onChange={(e) => setNamespace(e.target.value)}
            >
              <option value="">请选择命名空间</option>
              {available.map((ns) => (
                <option key={ns.name}>{ns.name}</option>
              ))}
            </select>
          </label>
          <div className="flex gap-2">
            {(["member", "team"] as const).map((type) => (
              <button
                key={type}
                type="button"
                aria-pressed={subjectType === type}
                className={subjectType === type ? primaryClass : secondaryClass}
                onClick={() => {
                  setSubjectType(type);
                  setSubjectId("");
                }}
              >
                {type === "member" ? (
                  <>
                    <User size={14} />
                    成员
                  </>
                ) : (
                  <>
                    <Users size={14} />
                    团队
                  </>
                )}
              </button>
            ))}
          </div>
          <label className="block">
            授权对象
            <select
              className={fieldClass}
              value={subjectId}
              required
              onChange={(e) => setSubjectId(e.target.value)}
            >
              <option value="">请选择{subjectType === "member" ? "在职成员" : "团队"}</option>
              {subjectType === "member"
                ? members.map((m) => (
                    <option key={m.id} value={m.username}>
                      {m.display_name} · {m.username}
                    </option>
                  ))
                : teams.map((t) => (
                    <option key={t.id} value={t.id}>
                      {t.department} · {t.name}
                    </option>
                  ))}
            </select>
          </label>
          <label className="block">
            授予角色
            <select className={fieldClass} value={role} required onChange={(e) => setRole(e.target.value)}>
              <option value="">请选择角色</option>
              {roles.map((r) => (
                <option key={r.code} value={r.code}>
                  {r.name} · {r.code}
                </option>
              ))}
            </select>
          </label>
          <p className="text-[11px] text-slate-400">
            只授予该角色在此命名空间内的操作权限，不会更改平台角色或授予集群管理权限。
          </p>
          <fieldset>
            <legend className="mb-2">有效期</legend>
            <div className="flex flex-wrap gap-1.5">
              {presets.map(([value, label]) => (
                <button
                  type="button"
                  key={value}
                  aria-pressed={hours === value}
                  className={hours === value ? primaryClass : secondaryClass}
                  onClick={() => setHours(value)}
                >
                  {label}
                </button>
              ))}
            </div>
          </fieldset>
          <label className="block">
            授权原因
            <textarea
              className={fieldClass}
              required
              rows={3}
              value={reason}
              onChange={(e) => setReason(e.target.value)}
              placeholder="说明授权用途，可附工单编号。请勿填写密码或密钥。"
            />
          </label>
        </RbacDialog>
      )}
    </section>
    </div>
  );
}
