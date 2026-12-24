"use client";

import { matchesSearch } from "@/lib/workspace";
import { Select, fieldClass, secondaryClass } from "@/components/WorkspaceData";
import ChangeRequestCard from "@/components/ChangeRequestCard";
import { apiFetch, rbacRequest } from "@/lib/api";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import {
  AlertCircle,
  CheckCircle2,
  ExternalLink,
  GitBranch,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  User,
  XCircle,
} from "lucide-react";
import { API_BASE, ApprovalItem, ChangeRequest, ClusterConfig, getRoleMeta } from "@/lib/types";
import { useGovernance } from "@/components/UserContext";

export default function ApprovalsCenterPage() {
  const { currentUser, roles, hasPermission, demoAuthEnabled, actorHeaders, refreshGovernance } =
    useGovernance();
  const [approvals, setApprovals] = useState<ApprovalItem[]>([]);
  const [changes, setChanges] = useState<ChangeRequest[]>([]);
  const [clusters, setClusters] = useState<ClusterConfig[]>([]);
  const [filter, setFilter] = useState<"all" | "changes" | "releases">("all");
  const [scope, setScope] = useState("pending_mine");
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState("");
  const [now, setNow] = useState(Date.now);
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);
  const [comments, setComments] = useState<Record<string, string>>({});
  const [busyId, setBusyId] = useState<string>("");
  const [feedback, setFeedback] = useState<{ type: "ok" | "err"; text: string } | null>(null);

  const loadApprovals = useCallback(async () => {
    setLoading(true);
    const [a, c, k] = await Promise.allSettled([
      rbacRequest<{ approvals: ApprovalItem[] }>("approvals"),
      rbacRequest<{ change_requests: ChangeRequest[] }>("change-requests"),
      rbacRequest<{ clusters: ClusterConfig[] }>("clusters"),
    ]);
    if (a.status === "fulfilled") setApprovals(a.value.approvals || []);
    if (c.status === "fulfilled") setChanges(c.value.change_requests || []);
    if (k.status === "fulfilled") setClusters(k.value.clusters || []);
    setFailed(a.status === "rejected" || c.status === "rejected");
    setLoading(false);
    setNow(Date.now());
  }, []);
  useEffect(() => {
    void loadApprovals();
  }, [loadApprovals, currentUser?.username]);
  useEffect(() => {
    const future = changes
      .filter((c) => ["pending", "blocked_freeze", "failed", "succeeded"].includes(c.status))
      .map((c) => Date.parse(c.status === "succeeded" ? c.exec_until ?? "" : c.expires_at))
      .filter((t) => t > now);
    if (!future.length) return;
    const timer = window.setTimeout(
      () => {
        setNow(Date.now());
        void refreshGovernance();
      },
      Math.min(2147483647, Math.max(1, Math.min(...future) - Date.now() + 10)),
    );
    return () => window.clearTimeout(timer);
  }, [changes, now, refreshGovernance]);
  useEffect(() => {
    if (loading || !changes.some((c) => c.status === "executing")) return;
    const timer = window.setTimeout(() => void loadApprovals(), 4000);
    return () => window.clearTimeout(timer);
  }, [changes, loading, loadApprovals]);
  const canSign = (a: ApprovalItem) =>
    !!currentUser &&
    hasPermission("release:approve") &&
    (a.policy.approvers || []).some((name) =>
      [currentUser.display_name, currentUser.username].includes(name),
    ) &&
    !(
      a.policy.forbid_self_approve && [currentUser.display_name, currentUser.username].includes(a.initiator)
    ) &&
    !(a.approved_by || []).some(name => [currentUser.display_name, currentUser.username].includes(name));

  const handleDecide = async (item: ApprovalItem, approved: boolean) => {
    setBusyId(item.id);
    setFeedback(null);
    const comment =
      comments[item.id]?.trim() ||
      (approved ? "核对变更与健康状态无误，审批通过" : "变更风险待确认，暂缓发布");
    try {
      const url = item.is_demo_ticket
        ? `${API_BASE}/approvals/demo/${item.id.replace("demo:", "")}/decide`
        : `${API_BASE}/runs/${item.run_id}/steps/${item.step_key}/approve`;

      const res = await apiFetch(url, {
        method: "POST",
        headers: { "Content-Type": "application/json", ...actorHeaders() },
        body: JSON.stringify({ approved, comment }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setFeedback({ type: "err", text: data.error || "审批操作被安全护栏拦截" });
      } else {
        setFeedback({
          type: "ok",
          text: approved
            ? `已记录「${currentUser?.display_name || "当前用户"}」的审批通过意见！`
            : `已拒绝 ${item.app_name} 的生产发布申请。`,
        });
      }
      await Promise.all([loadApprovals(), refreshGovernance()]);
    } catch {
      setFeedback({ type: "err", text: "未能确认审批结果，请刷新列表核对。" });
    } finally {
      setBusyId("");
    }
  };

  const identities = [currentUser?.username, currentUser?.display_name];
  const visible = filter === "changes" ? [] : approvals.filter(item =>
    (!status || item.status === status) && matchesSearch(search, item.app_name, item.app_code, item.initiator, item.id) &&
    (scope === "all" || (scope === "created_by_me" ? identities.includes(item.initiator)
      : item.status === "pending" && canSign(item))));
  const visibleChanges = filter === "releases" ? [] : changes.filter(item =>
    (!status || item.status === status) && matchesSearch(search, item.app_code, item.requester, item.reason, String(item.id)) &&
    (scope === "all" || (scope === "created_by_me" ? currentUser?.id === item.requester_id
      : !!currentUser && item.status === "pending" && Date.parse(item.expires_at) > now &&
        hasPermission("change:approve") && item.candidate_ids.includes(currentUser.id) &&
        !(item.policy.forbid_self_approve && item.requester_id === currentUser.id) &&
        !item.votes.some(vote => vote.voter_id === currentUser.id))));
  const tabs = [["all", "全部类型"], ["changes", "K8s 变更"], ["releases", "发布审批"]] as const;

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-white">统一工单池</h1>
          <p className="mt-1 text-xs text-slate-400">
            集中处理线上变更与生产发布，查看审批进度和实际执行结果。
          </p>
        </div>
        {currentUser && (
          <div className="flex items-center gap-2 rounded-xl border border-slate-800 bg-[#0f1629] px-3.5 py-2 text-xs">
            <User className="h-3.5 w-3.5 text-sky-400" />
            <span className="text-slate-400">当前身份：</span>
            <span className="font-semibold text-white">{currentUser.display_name}</span>
            <span
              className={`rounded-md border px-2 py-0.5 text-[11px] ${
                getRoleMeta(currentUser.role, roles).color
              }`}
            >
              {getRoleMeta(currentUser.role, roles).label}
            </span>
          </div>
        )}
      </div>

      {demoAuthEnabled && (
        <div className="rounded-xl border border-sky-500/30 bg-sky-500/10 px-4 py-3 text-xs leading-5 text-sky-200">
          可通过左下角的「演示身份切换」查看不同成员负责的审批。会签需要所有指定审批人通过。
        </div>
      )}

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

      <div className="flex flex-wrap gap-2" aria-label="工单范围">
        {[["pending_mine", "待我审批"], ["created_by_me", "我发起的"], ["all", "全部工单"]].map(([key, label]) =>
          <button key={key} className={secondaryClass + (scope === key ? " bg-sky-500/20 text-sky-300" : "")}
            aria-pressed={scope === key} onClick={() => setScope(key)}>{label}</button>)}
      </div>
      <div className="flex flex-wrap items-end gap-3">
        <Select label="工单类型" value={filter} onChange={value => setFilter(value as typeof filter)}
          options={tabs.map(([key, label]) => [key, label])} />
        <Select label="状态" value={status} onChange={setStatus}
          options={[["", "全部状态"], ["pending", "待审批"], ["approved", "已通过"], ["rejected", "已拒绝"], ["blocked_freeze", "封网挂起"], ["failed", "执行失败"]]} />
        <label className="text-xs text-slate-400">搜索工单<input className={fieldClass} value={search} onChange={e => setSearch(e.target.value)} /></label>
        <button
          onClick={() => {
            void loadApprovals();
            void refreshGovernance();
          }}
          disabled={loading}
          className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-3 py-2 text-xs text-slate-300"
        >
          <RefreshCw size={14} className={loading ? "animate-spin" : ""} />
          刷新
        </button>
      </div>
      {failed && (
        <p className="text-xs text-rose-300" role="alert">
          部分工单加载失败，请刷新后核对结果。
        </p>
      )}
      {!visible.length && !visibleChanges.length ? (
        <div className="rounded-2xl border border-dashed border-slate-800 bg-[#0f1629] py-16 text-center">
          <ShieldCheck className="mx-auto h-8 w-8 text-emerald-400" />
          <p className="mt-3 text-sm font-medium text-white">
            {loading ? "正在加载工单…" : failed ? "暂时无法获取工单" : "当前筛选条件下暂无工单"}
          </p>
        </div>
      ) : (
        <div className="space-y-4">
          {visibleChanges.map((c) => (
            <ChangeRequestCard
              key={`change-${c.id}`}
              cr={c}
              now={now}
              cluster={clusters.find((k) => k.id === c.cluster_id)?.name}
              onUpdated={(result) => {
                setScope("all");
                setChanges((items) => items.map((item) => (item.id === result.id ? result : item)));
              }}
            />
          ))}
          {visible.map((item) => (
            <div key={item.id} className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5 shadow-xl">
              <div className="flex flex-wrap items-start justify-between gap-4">
                <div className="space-y-1.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <span
                      className={`inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 text-xs font-medium ${
                        item.status === "pending"
                          ? "bg-amber-500/15 text-amber-300"
                          : item.status === "approved"
                            ? "bg-emerald-500/15 text-emerald-300"
                            : "bg-rose-500/15 text-rose-300"
                      }`}
                    >
                      {item.status === "pending" ? (
                        <ShieldAlert className="h-3.5 w-3.5" />
                      ) : item.status === "approved" ? (
                        <CheckCircle2 className="h-3.5 w-3.5" />
                      ) : (
                        <XCircle className="h-3.5 w-3.5" />
                      )}
                      {item.status === "pending"
                        ? "等待审批"
                        : item.status === "approved"
                          ? "已放行"
                          : "已拒绝"}
                    </span>
                    <span className="text-base font-semibold text-white">{item.app_name}</span>
                    <span className="rounded bg-slate-800 px-2 py-0.5 font-mono text-xs text-sky-300">
                      {item.app_code}
                    </span>
                    <span
                      className={`rounded px-1.5 py-0.5 font-mono text-[11px] font-semibold ${
                        item.tier === "P0" ? "bg-rose-500/15 text-rose-300" : "bg-slate-800 text-slate-300"
                      }`}
                    >
                      {item.tier}
                    </span>
                    <span className="rounded bg-indigo-500/15 px-2 py-0.5 text-xs text-indigo-300">
                      {item.project_name}
                    </span>
                  </div>

                  <div className="flex flex-wrap items-center gap-4 text-xs text-slate-400">
                    <span>审批节点：{item.step_name}</span>
                    <span>发起人：{item.initiator}</span>
                    <span className="inline-flex items-center gap-1 font-mono">
                      <GitBranch className="h-3.5 w-3.5" />
                      {item.branch} ({item.commit})
                    </span>
                  </div>
                </div>

                {!item.is_demo_ticket && item.run_id > 0 && (
                  <Link
                    href={`/runs/${item.run_id}`}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-sky-300 hover:border-sky-500"
                  >
                    查看 DAG 运行大屏
                    <ExternalLink className="h-3.5 w-3.5" />
                  </Link>
                )}
              </div>

              {/* Approval Policy & Co-sign Progress */}
              <div className="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-800 bg-slate-900/60 px-4 py-3 text-xs">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-slate-400">审批策略：</span>
                  <span className="rounded bg-slate-800 px-2 py-0.5 font-medium text-white">
                    {item.policy.mode === "all" ? "多人会签 (AND)" : "任意一人或签 (OR)"}
                  </span>
                  {item.policy.forbid_self_approve && (
                    <span className="rounded bg-rose-500/15 px-2 py-0.5 text-rose-300">强制禁止自审</span>
                  )}
                  <span className="text-slate-500">· 超时 {item.policy.timeout_hours || 24}h 自动失效</span>
                </div>

                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="text-slate-400">指定审批人：</span>
                  {(item.policy.approvers || []).map((ap) => {
                    const done = (item.approved_by || []).includes(ap);
                    return (
                      <span
                        key={ap}
                        className={`rounded-md px-2 py-0.5 text-[11px] font-medium ${
                          done ? "bg-emerald-500/15 text-emerald-300" : "bg-slate-800 text-slate-300"
                        }`}
                      >
                        {ap} {done ? "· 已通过" : "· 待复核"}
                      </span>
                    );
                  })}
                </div>
              </div>

              {item.status === "pending" &&
                item.policy.forbid_self_approve &&
                currentUser &&
                [currentUser.username, currentUser.display_name].includes(item.initiator) && (
                  <p className="mt-3 text-xs text-slate-400">禁止发起人自审，等待其他审批人处理。</p>
                )}
              {item.status === "pending" && canSign(item) && (
                <div className="mt-4 flex flex-wrap items-center gap-3">
                  <input
                    value={comments[item.id] || ""}
                    onChange={(e) => setComments((prev) => ({ ...prev, [item.id]: e.target.value }))}
                    placeholder="填写审批意见（选填，例如：已核对压测报告与 YAML Diff）"
                    className="flex-1 min-w-56 rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white focus:border-sky-500 focus:outline-none"
                  />
                  <button
                    onClick={() => handleDecide(item, true)}
                    disabled={!!busyId || (item.approved_by || []).includes(currentUser?.display_name || "")}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-500 px-4 py-2 text-xs font-semibold text-white hover:bg-emerald-400 disabled:opacity-50"
                  >
                    <CheckCircle2 className="h-3.5 w-3.5" />
                    {(item.approved_by || []).includes(currentUser?.display_name || "")
                      ? "已签署"
                      : item.policy.mode === "all"
                        ? "提交会签"
                        : "审批通过"}
                  </button>
                  <button
                    onClick={() => handleDecide(item, false)}
                    disabled={!!busyId}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-rose-500/80 px-4 py-2 text-xs font-semibold text-white hover:bg-rose-500 disabled:opacity-50"
                  >
                    <XCircle className="h-3.5 w-3.5" />
                    拒绝发布
                  </button>
                </div>
              )}

              {item.comment && item.status !== "pending" && (
                <div className="mt-3 text-xs text-slate-400">审批备注：{item.comment}</div>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
