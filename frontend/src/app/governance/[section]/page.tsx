"use client";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import {
  AlertCircle,
  CheckCircle2,
  FileSearch,
  FolderKanban,
  Lock,
  Plus,
  ShieldAlert,
  Trash2,
  Unlock,
  Users,
} from "lucide-react";
import {
  API_BASE,
  AuditLog,
  Project,
  ROLE_META,
  Role,
  TeamMember,
} from "@/lib/types";
import { useGovernance } from "@/components/UserContext";

const TABS = [
  { id: "projects", label: "项目与业务线", icon: FolderKanban },
  { id: "members", label: "成员与权限 (RBAC)", icon: Users },
  { id: "audit", label: "生产封网与审计日志", icon: FileSearch },
];

export default function GovernanceSectionPage() {
  const params = useParams<{ section: string }>();
  const section = params?.section || "projects";
  const { currentUser, freeze, actorHeaders, refreshGovernance } = useGovernance();

  const [projects, setProjects] = useState<Project[]>([]);
  const [members, setMembers] = useState<TeamMember[]>([]);
  const [auditLogs, setAuditLogs] = useState<AuditLog[]>([]);
  const [showForm, setShowForm] = useState(false);
  const [feedback, setFeedback] = useState<{ type: "ok" | "err"; text: string } | null>(null);

  // Project form
  const [pCode, setPCode] = useState("supply-chain");
  const [pName, setPName] = useState("供应链履约");
  const [pDesc, setPDesc] = useState("仓储、库存与物流调度核心微服务集群");
  const [pLead, setPLead] = useState("李敏");

  // Member form
  const [mUsername, setMUsername] = useState("wangfang");
  const [mName, setMName] = useState("王芳");
  const [mEmail, setMEmail] = useState("wangfang@acme.dev");
  const [mRole, setMRole] = useState<Role>("app_owner");
  const [mScope, setMScope] = useState("growth-web");

  // Freeze reason
  const [freezeReason, setFreezeReason] = useState("双11大促核心保障封网：禁止常规生产发布，仅放行紧急回滚");

  const loadData = useCallback(async () => {
    try {
      const [pRes, mRes, aRes] = await Promise.all([
        fetch(`${API_BASE}/projects`).then((r) => r.json()),
        fetch(`${API_BASE}/members`).then((r) => r.json()),
        fetch(`${API_BASE}/audit-logs`).then((r) => r.json()),
      ]);
      setProjects(pRes.projects || []);
      setMembers(mRes.members || []);
      setAuditLogs(aRes.logs || []);
    } catch {
      // ignore
    }
  }, []);

  useEffect(() => {
    loadData();
    setShowForm(false);
    setFeedback(null);
  }, [section, loadData]);

  const handleCreateProject = async (e: React.FormEvent) => {
    e.preventDefault();
    setFeedback(null);
    const res = await fetch(`${API_BASE}/projects`, {
      method: "POST",
      headers: { "Content-Type": "application/json", ...actorHeaders() },
      body: JSON.stringify({
        code: pCode,
        name: pName,
        description: pDesc,
        lead: pLead,
        namespaces: [`dev-${pCode}`, `prod-${pCode}`],
      }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setFeedback({ type: "err", text: data.error || "创建失败" });
    } else {
      setShowForm(false);
      setFeedback({ type: "ok", text: `已成功新建业务线项目「${data.name}」` });
      await loadData();
    }
  };

  const handleAddMember = async (e: React.FormEvent) => {
    e.preventDefault();
    setFeedback(null);
    const res = await fetch(`${API_BASE}/members`, {
      method: "POST",
      headers: { "Content-Type": "application/json", ...actorHeaders() },
      body: JSON.stringify({
        username: mUsername,
        display_name: mName,
        email: mEmail,
        role: mRole,
        project_scope: mScope,
        owned_apps: [],
      }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setFeedback({ type: "err", text: data.error || "添加成员失败" });
    } else {
      setShowForm(false);
      setFeedback({ type: "ok", text: `已授予「${data.display_name}」角色权限` });
      await Promise.all([loadData(), refreshGovernance()]);
    }
  };

  const handleDeleteMember = async (id: number) => {
    setFeedback(null);
    const res = await fetch(`${API_BASE}/members/${id}`, {
      method: "DELETE",
      headers: actorHeaders(),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      setFeedback({ type: "err", text: data.error || "移除成员被拦截" });
    } else {
      await Promise.all([loadData(), refreshGovernance()]);
    }
  };

  const handleToggleFreeze = async (enable: boolean) => {
    setFeedback(null);
    const res = await fetch(`${API_BASE}/governance/freeze`, {
      method: "PUT",
      headers: { "Content-Type": "application/json", ...actorHeaders() },
      body: JSON.stringify({
        enabled: enable,
        reason: enable ? freezeReason : "封网窗口已解除，恢复正常生产审批发布",
      }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setFeedback({ type: "err", text: data.error || "操作被拒绝" });
    } else {
      setFeedback({
        type: "ok",
        text: enable
          ? "已开启全局生产封网！所有常规生产发布审批将被自动拦截（紧急回滚仍放行）。"
          : "已解除全局生产封网，恢复常态化生产审批流程。",
      });
      await Promise.all([loadData(), refreshGovernance()]);
    }
  };

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-white">组织与发布治理中心</h1>
          <p className="mt-1 text-xs text-slate-400">
            面向 500+ 微服务规模的项目空间隔离、四级 RBAC 权限红线、全局生产封网开关与不可篡改操作审计。
          </p>
        </div>
        {section !== "audit" && (
          <button
            onClick={() => setShowForm((v) => !v)}
            className="inline-flex items-center gap-1.5 rounded-xl bg-sky-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-sky-400"
          >
            <Plus className="h-4 w-4" />
            {section === "projects" ? "新建业务线项目" : "添加成员授权"}
          </button>
        )}
      </div>

      {/* Tabs */}
      <div className="flex gap-1.5 overflow-x-auto border-b border-slate-800 pb-3">
        {TABS.map((t) => {
          const Icon = t.icon;
          const active = section === t.id;
          return (
            <Link
              key={t.id}
              href={`/governance/${t.id}`}
              className={`inline-flex shrink-0 items-center gap-1.5 rounded-lg px-3.5 py-2 text-xs font-medium transition ${
                active
                  ? "bg-sky-500/15 text-sky-300 ring-1 ring-sky-500/30"
                  : "text-slate-400 hover:bg-slate-800/60 hover:text-white"
              }`}
            >
              <Icon className="h-3.5 w-3.5" />
              {t.label}
            </Link>
          );
        })}
      </div>

      {feedback && (
        <div
          className={`flex items-center gap-2 rounded-xl border px-4 py-3 text-xs ${
            feedback.type === "ok"
              ? "border-emerald-500/40 bg-emerald-500/10 text-emerald-300"
              : "border-rose-500/40 bg-rose-500/10 text-rose-200"
          }`}
        >
          {feedback.type === "ok" ? (
            <CheckCircle2 className="h-4 w-4 shrink-0" />
          ) : (
            <AlertCircle className="h-4 w-4 shrink-0" />
          )}
          {feedback.text}
        </div>
      )}

      {/* --- PROJECTS --- */}
      {section === "projects" && (
        <div className="space-y-4">
          {showForm && (
            <form
              onSubmit={handleCreateProject}
              className="grid gap-4 rounded-2xl border border-sky-500/40 bg-[#0f1629] p-5 sm:grid-cols-2"
            >
              <div>
                <label className="mb-1 block text-xs text-slate-300">项目英文标识</label>
                <input
                  value={pCode}
                  onChange={(e) => setPCode(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">业务线 / 项目名称</label>
                <input
                  value={pName}
                  onChange={(e) => setPName(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">项目技术负责人</label>
                <input
                  value={pLead}
                  onChange={(e) => setPLead(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">项目说明</label>
                <input
                  value={pDesc}
                  onChange={(e) => setPDesc(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                />
              </div>
              <div className="flex justify-end gap-2 sm:col-span-2">
                <button
                  type="button"
                  onClick={() => setShowForm(false)}
                  className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300"
                >
                  取消
                </button>
                <button
                  type="submit"
                  className="rounded-lg bg-emerald-500 px-4 py-1.5 text-xs font-semibold text-slate-950"
                >
                  确认创建项目
                </button>
              </div>
            </form>
          )}

          <div className="grid gap-4 md:grid-cols-3">
            {projects.map((p) => (
              <div
                key={p.code}
                className="flex flex-col justify-between rounded-2xl border border-slate-800 bg-[#0f1629] p-5"
              >
                <div>
                  <div className="flex items-center justify-between">
                    <span className="text-base font-semibold text-white">{p.name}</span>
                    <span className="rounded bg-slate-800 px-2 py-0.5 font-mono text-xs text-sky-300">
                      {p.code}
                    </span>
                  </div>
                  <p className="mt-2 text-xs leading-5 text-slate-400">{p.description}</p>
                  <div className="mt-3 space-y-1 text-xs text-slate-400">
                    <div>项目负责人：{p.lead}</div>
                    <div>纳管应用数：{p.app_count} 个服务</div>
                  </div>
                  <div className="mt-3 flex flex-wrap gap-1.5">
                    {(p.namespaces || []).map((ns) => (
                      <span
                        key={ns}
                        className="rounded bg-slate-900 px-2 py-0.5 font-mono text-[11px] text-slate-300"
                      >
                        ns: {ns}
                      </span>
                    ))}
                  </div>
                </div>
                <div className="mt-4 border-t border-slate-800 pt-3">
                  <Link href="/apps" className="text-xs font-medium text-sky-400 hover:underline">
                    前往应用总览筛选此项目 →
                  </Link>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* --- MEMBERS & RBAC --- */}
      {section === "members" && (
        <div className="space-y-5">
          {/* 4-Role Matrix Summary */}
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
            {(Object.keys(ROLE_META) as Role[]).map((r) => (
              <div key={r} className="rounded-2xl border border-slate-800 bg-[#0f1629] p-4">
                <span className={`inline-block rounded-md border px-2 py-0.5 text-xs font-semibold ${ROLE_META[r].color}`}>
                  {ROLE_META[r].label}
                </span>
                <p className="mt-2 text-xs leading-5 text-slate-400">{ROLE_META[r].desc}</p>
              </div>
            ))}
          </div>

          {showForm && (
            <form
              onSubmit={handleAddMember}
              className="grid gap-4 rounded-2xl border border-sky-500/40 bg-[#0f1629] p-5 sm:grid-cols-3"
            >
              <div>
                <label className="mb-1 block text-xs text-slate-300">英文登录名</label>
                <input
                  value={mUsername}
                  onChange={(e) => setMUsername(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">成员姓名</label>
                <input
                  value={mName}
                  onChange={(e) => setMName(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">邮箱</label>
                <input
                  value={mEmail}
                  onChange={(e) => setMEmail(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">授予角色</label>
                <select
                  value={mRole}
                  onChange={(e) => setMRole(e.target.value as Role)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                >
                  <option value="platform_admin">平台管理员 (Platform Admin)</option>
                  <option value="app_owner">应用负责人 (App Owner)</option>
                  <option value="developer">普通研发 (Developer)</option>
                  <option value="viewer">只读观察者 (Viewer)</option>
                </select>
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">作用项目范围</label>
                <select
                  value={mScope}
                  onChange={(e) => setMScope(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                >
                  <option value="*">全平台所有项目 (*)</option>
                  {projects.map((p) => (
                    <option key={p.code} value={p.code}>
                      {p.name} ({p.code})
                    </option>
                  ))}
                </select>
              </div>
              <div className="flex items-end justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setShowForm(false)}
                  className="rounded-lg border border-slate-700 px-3 py-2 text-xs text-slate-300"
                >
                  取消
                </button>
                <button
                  type="submit"
                  className="rounded-lg bg-emerald-500 px-4 py-2 text-xs font-semibold text-slate-950"
                >
                  确认授权
                </button>
              </div>
            </form>
          )}

          {/* Members Table */}
          <div className="overflow-hidden rounded-2xl border border-slate-800 bg-[#0f1629]">
            <div className="divide-y divide-slate-800/80">
              {members.map((m) => (
                <div
                  key={m.id}
                  className="flex flex-wrap items-center justify-between gap-4 px-5 py-3.5 text-xs"
                >
                  <div className="flex flex-wrap items-center gap-3">
                    <div>
                      <div className="flex items-center gap-2">
                        <span className="font-semibold text-white">{m.display_name}</span>
                        <span className="font-mono text-slate-400">@{m.username}</span>
                        {currentUser?.username === m.username && (
                          <span className="rounded bg-sky-500/15 px-1.5 py-0.5 text-[10px] text-sky-300">
                            当前模拟身份
                          </span>
                        )}
                      </div>
                      <div className="mt-0.5 text-[11px] text-slate-500">{m.email}</div>
                    </div>
                  </div>
                  <div className="flex flex-wrap items-center gap-3">
                    <span className={`rounded-md border px-2 py-0.5 text-[11px] font-medium ${ROLE_META[m.role]?.color || ""}`}>
                      {ROLE_META[m.role]?.label || m.role}
                    </span>
                    <span className="rounded bg-slate-900 px-2 py-0.5 font-mono text-[11px] text-slate-300">
                      范围：{m.project_scope === "*" ? "全平台" : m.project_scope}
                    </span>
                    {m.owned_apps?.length > 0 && (
                      <span className="font-mono text-[11px] text-emerald-300">
                        负责：{m.owned_apps.join(", ")}
                      </span>
                    )}
                    <button
                      onClick={() => handleDeleteMember(m.id)}
                      className="rounded p-1 text-slate-500 hover:bg-slate-800 hover:text-rose-400"
                      title="移除权限"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                </div>
              ))}
            </div>
          </div>
        </div>
      )}

      {/* --- GLOBAL FREEZE & AUDIT LOGS --- */}
      {section === "audit" && (
        <div className="space-y-5">
          {/* Global Freeze Card */}
          <div
            className={`rounded-2xl border p-5 ${
              freeze?.enabled
                ? "border-rose-500/50 bg-rose-500/10"
                : "border-slate-800 bg-[#0f1629]"
            }`}
          >
            <div className="flex flex-wrap items-center justify-between gap-4">
              <div>
                <div className="flex items-center gap-2">
                  {freeze?.enabled ? (
                    <Lock className="h-5 w-5 text-rose-400" />
                  ) : (
                    <Unlock className="h-5 w-5 text-emerald-400" />
                  )}
                  <h2 className="text-base font-semibold text-white">
                    全局生产封网控制（大促 / 重大保障护栏）
                  </h2>
                  <span
                    className={`rounded-full px-2.5 py-0.5 text-xs font-medium ${
                      freeze?.enabled
                        ? "bg-rose-500/20 text-rose-300"
                        : "bg-emerald-500/15 text-emerald-300"
                    }`}
                  >
                    {freeze?.enabled ? "封网生效中" : "正常开放"}
                  </span>
                </div>
                <p className="mt-1.5 text-xs text-slate-400">
                  开启封网后，全公司所有应用的常规生产审批与发布均会被自动拦下，但「一键紧急回滚」仍保持放行。仅平台管理员可操作。
                </p>
              </div>

              {freeze?.enabled ? (
                <button
                  onClick={() => handleToggleFreeze(false)}
                  className="inline-flex items-center gap-1.5 rounded-xl bg-emerald-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-emerald-400"
                >
                  <Unlock className="h-4 w-4" />
                  解除全局封网
                </button>
              ) : (
                <button
                  onClick={() => handleToggleFreeze(true)}
                  className="inline-flex items-center gap-1.5 rounded-xl bg-rose-500/80 px-4 py-2 text-xs font-semibold text-white hover:bg-rose-500"
                >
                  <Lock className="h-4 w-4" />
                  一键开启生产封网
                </button>
              )}
            </div>
            {!freeze?.enabled && (
              <div className="mt-3">
                <input
                  value={freezeReason}
                  onChange={(e) => setFreezeReason(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                  placeholder="填写封网公告原因（将全站横幅展示给所有研发）"
                />
              </div>
            )}
          </div>

          {/* Audit Logs */}
          <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
            <div className="mb-3 flex items-center justify-between">
              <h3 className="text-sm font-semibold text-white">
                全链路不可篡改审计日志 ({auditLogs.length})
              </h3>
              <span className="text-[11px] text-slate-400">
                记录所有发布、审批、回滚、角色变更以及被安全护栏拦截的越权操作
              </span>
            </div>
            <div className="divide-y divide-slate-800/80">
              {auditLogs.map((log) => (
                <div
                  key={log.id}
                  className="flex flex-wrap items-start justify-between gap-3 py-3 text-xs"
                >
                  <div className="space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span
                        className={`inline-flex items-center gap-1 rounded px-2 py-0.5 text-[11px] font-medium ${
                          log.status === "blocked"
                            ? "bg-rose-500/15 text-rose-300"
                            : "bg-emerald-500/15 text-emerald-300"
                        }`}
                      >
                        {log.status === "blocked" ? (
                          <ShieldAlert className="h-3 w-3" />
                        ) : (
                          <CheckCircle2 className="h-3 w-3" />
                        )}
                        {log.status === "blocked" ? "已拦截" : "已放行"}
                      </span>
                      <span className="font-semibold text-white">{log.actor}</span>
                      <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-300">
                        {log.action}
                      </span>
                      <span className="font-mono text-sky-300">{log.resource}</span>
                    </div>
                    <p className="text-slate-400">{log.detail}</p>
                  </div>
                  <span className="font-mono text-[11px] text-slate-500">
                    #{log.id}
                  </span>
                </div>
              ))}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
