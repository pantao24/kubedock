"use client";

import { useEffect, useState } from "react";
import {
  ArrowRight,
  Check,
  CheckCircle2,
  Clock,
  FileDiff,
  RefreshCw,
  RotateCw,
  Search,
  User,
  Users,
  X,
} from "lucide-react";
import LegacyTickets from "@/components/LegacyTickets";
import StatusBadge from "@/components/ui/StatusBadge";
import {
  Heading,
  LoadState,
  fieldClass,
  secondaryClass,
  useWorkspaceData,
  useWorkspaceRequest,
} from "@/components/WorkspaceData";
import { ticketQuery } from "@/lib/workspace";

interface Ticket {
  ticket_id: string;
  title: string;
  category: string;
  status: string;
  requester?: string;
  votes?: { username: string; decision: string }[];
  approvers?: string[];
  summary?: string;
  required_approvals?: number;
  expires_at?: string;
  payload?: {
    diff?: unknown;
    base_replicas?: number;
    desired_replicas?: number;
    target_replicas?: number;
    run_id?: number;
  };
  can_approve?: boolean;
  can_retry?: boolean;
  app_code?: string;
}

const categoryLabels: Record<string, { label: string; cls: string }> = {
  release_approval: {
    label: "发布审批",
    cls: "border-sky-500/25 bg-sky-500/10 text-sky-300",
  },
  k8s_change: {
    label: "K8s 变更",
    cls: "border-indigo-500/25 bg-indigo-500/10 text-indigo-300",
  },
};

export default function Page() {
  const [scope, setScope] = useState("pending_mine");
  const [category, setCategory] = useState("");
  const [status, setStatus] = useState("");
  const [search, setSearch] = useState("");
  const state = useWorkspaceData<{ tickets: Ticket[] }>(
    "itsm/tickets?" + ticketQuery(scope, category, status, search),
  );
  if (state.missing) return <LegacyTickets />;

  const selectClass =
    "h-8 rounded-lg border border-slate-700 bg-slate-900 px-2.5 text-xs text-white outline-none transition focus:border-sky-500 focus:ring-2 focus:ring-sky-500/20";

  return (
    <div className="space-y-5">
      <Heading
        title="统一工单池"
        subtitle="集中处理生产发布审批、K8s 生产扩缩容与高危变更会签，完整保留 Diff 与审批审计链路。"
      >
        <button type="button" className={secondaryClass} onClick={state.reload}>
          <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
          刷新队列
        </button>
      </Heading>

      {/* Unified Scope + Filter Toolbar */}
      <div className="kd-surface flex flex-wrap items-center justify-between gap-3 rounded-xl px-4 py-3">
        <div
          className="inline-flex items-center gap-0.5 rounded-lg border border-slate-800 bg-slate-900/70 p-0.5"
          role="group"
          aria-label="工单范围"
        >
          {[
            ["pending_mine", "待我审批"],
            ["created_by_me", "我发起的"],
            ["all", "全部工单"],
          ].map(([key, label]) => (
            <button
              key={key}
              type="button"
              aria-pressed={scope === key}
              onClick={() => setScope(key)}
              className={`h-7 rounded-md px-3 text-xs font-medium transition ${
                scope === key
                  ? "bg-slate-800 text-white shadow-2xs"
                  : "text-slate-400 hover:text-white"
              }`}
            >
              {label}
            </button>
          ))}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <select
            aria-label="工单类型"
            value={category}
            onChange={(e) => setCategory(e.target.value)}
            className={selectClass}
          >
            <option value="">全部类型</option>
            <option value="release_approval">发布审批</option>
            <option value="k8s_change">K8s 变更</option>
          </select>

          <select
            aria-label="工单状态"
            value={status}
            onChange={(e) => setStatus(e.target.value)}
            className={selectClass}
          >
            <option value="">全部状态</option>
            <option value="pending">待审批</option>
            <option value="approved">已通过</option>
            <option value="rejected">已拒绝</option>
            <option value="blocked_freeze">封网挂起</option>
            <option value="failed">执行失败</option>
          </select>

          <div className="relative w-48">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" aria-hidden="true" />
            <input
              aria-label="搜索工单"
              placeholder="搜标题、应用或单号…"
              className="h-8 w-full rounded-lg border border-slate-700 bg-slate-900 pr-3 pl-8 text-xs text-white placeholder:text-slate-500 outline-none transition focus:border-sky-500 focus:ring-2 focus:ring-sky-500/20"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>
        </div>
      </div>

      <LoadState error={state.error} loaded={!!state.data} />

      {state.data && !state.data.tickets?.length && (
        <div className="kd-surface flex flex-col items-center justify-center rounded-xl border-dashed py-14 text-center">
          <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-emerald-500/10 text-emerald-400">
            <CheckCircle2 className="h-5 w-5" aria-hidden="true" />
          </div>
          <p className="mt-3 text-sm font-medium text-white">当前筛选条件下暂无工单</p>
          <p className="mt-1 text-xs text-slate-400">
            切换上方范围（如「全部工单」）或清空筛选条件可查看历史审批记录。
          </p>
        </div>
      )}

      <div className="space-y-3.5">
        {state.data?.tickets?.map((ticket) => (
          <TicketCard key={ticket.ticket_id} ticket={ticket} reload={state.reload} />
        ))}
      </div>
    </div>
  );
}

function TicketCard({ ticket, reload }: { ticket: Ticket; reload: () => void }) {
  const send = useWorkspaceRequest();
  const [comment, setComment] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [now, setNow] = useState(Date.now);

  useEffect(() => {
    if (!ticket.expires_at) return;
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [ticket.expires_at]);

  const expires = ticket.expires_at ? Date.parse(ticket.expires_at) : Infinity;
  const expired = Number.isFinite(expires) && expires <= now;
  const approvedVotes = ticket.votes?.filter((vote) => vote.decision === "approve").length ?? 0;
  const reqVotes = ticket.required_approvals ?? 0;
  const progressPct = reqVotes > 0 ? Math.min(100, Math.round((approvedVotes / reqVotes) * 100)) : 0;
  const catMeta = categoryLabels[ticket.category] || {
    label: ticket.category,
    cls: "border-slate-700 bg-slate-800/80 text-slate-300",
  };

  async function decide(action: "approve" | "reject" | "retry") {
    setBusy(true);
    setError("");
    try {
      await send(
        `itsm/tickets/${encodeURIComponent(ticket.ticket_id)}/${action === "retry" ? "retry" : "decide"}`,
        "POST",
        action === "retry" ? undefined : { decision: action, comment: comment.trim() },
      );
      reload();
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <article
      id={`ticket-${ticket.ticket_id}`}
      className="kd-surface scroll-mt-20 space-y-4 rounded-xl p-5"
    >
      {/* Header Row */}
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 space-y-1.5">
          <div className="flex flex-wrap items-center gap-2">
            <span className={`rounded-md border px-2 py-0.5 text-[11px] font-medium ${catMeta.cls}`}>
              {catMeta.label}
            </span>
            <h2 className="text-[15px] font-semibold tracking-tight text-white">
              {ticket.title || ticket.app_code || ticket.ticket_id}
            </h2>
            <span className="rounded-md border border-slate-800 bg-slate-900/70 px-1.5 py-0.5 font-mono text-[11px] text-slate-400">
              #{ticket.ticket_id}
            </span>
          </div>

          <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-slate-400">
            {ticket.requester && (
              <span className="inline-flex items-center gap-1">
                <User className="h-3.5 w-3.5 text-slate-500" aria-hidden="true" />
                发起人 <strong className="font-medium text-slate-200">{ticket.requester}</strong>
              </span>
            )}
            {ticket.approvers?.length ? (
              <span className="inline-flex items-center gap-1">
                <Users className="h-3.5 w-3.5 text-slate-500" aria-hidden="true" />
                审批人 {ticket.approvers.join("、")}
              </span>
            ) : null}
            {Number.isFinite(expires) && (
              <span
                className={`inline-flex items-center gap-1 font-mono text-[11px] ${
                  expired ? "text-rose-400" : "text-amber-300"
                }`}
              >
                <Clock className="h-3.5 w-3.5" aria-hidden="true" />
                {expired ? "已超时" : `剩余 ${Math.max(1, Math.ceil((expires - now) / 60000))} 分钟`}
              </span>
            )}
          </div>
        </div>

        <StatusBadge status={ticket.status} />
      </div>

      {/* Summary & Payload Delta */}
      {(ticket.summary || ticket.payload?.base_replicas != null) && (
        <div className="space-y-2 rounded-lg border border-slate-800 bg-slate-900/50 px-3.5 py-3 text-xs text-slate-300">
          {ticket.summary && <p className="leading-relaxed">{ticket.summary}</p>}
          {ticket.payload?.base_replicas != null && (
            <div className="inline-flex items-center gap-2 font-mono text-xs">
              <span className="text-slate-400">副本变更</span>
              <span className="rounded bg-slate-800 px-2 py-0.5 text-slate-300">
                {ticket.payload.base_replicas}
              </span>
              <ArrowRight className="h-3.5 w-3.5 text-slate-500" aria-hidden="true" />
              <span className="rounded bg-sky-500/15 px-2 py-0.5 font-semibold text-sky-300">
                {ticket.payload.desired_replicas ?? ticket.payload.target_replicas}
              </span>
            </div>
          )}
        </div>
      )}

      {/* Approval Progress */}
      {reqVotes > 0 && (
        <div className="space-y-1.5">
          <div className="flex items-center justify-between text-xs">
            <span className="text-slate-400">会签进度</span>
            <span className="kd-num font-mono font-medium text-slate-200">
              {approvedVotes} / {reqVotes} 已通过
            </span>
          </div>
          <div className="h-1.5 w-full overflow-hidden rounded-full bg-slate-800">
            <div
              className="h-full rounded-full bg-emerald-500 transition-all"
              style={{ width: `${progressPct}%` }}
            />
          </div>
        </div>
      )}

      {/* K8s Change Diff */}
      {ticket.category === "k8s_change" && ticket.payload != null && (
        <details className="rounded-lg border border-slate-800 bg-slate-900/40">
          <summary className="inline-flex w-full cursor-pointer items-center gap-1.5 px-3.5 py-2 text-xs font-medium text-sky-400 hover:text-sky-300">
            <FileDiff className="h-3.5 w-3.5" aria-hidden="true" />
            查看变更 Diff 详情
          </summary>
          <pre className="kd-code-surface m-3 mt-1 max-h-60 overflow-auto rounded-lg border p-3 font-mono text-xs whitespace-pre-wrap text-slate-200">
            {JSON.stringify(ticket.payload.diff ?? ticket.payload, null, 2)}
          </pre>
        </details>
      )}

      {/* Decision Bar */}
      {(ticket.can_approve || ticket.can_retry) && (
        <div className="flex flex-wrap items-center gap-2 border-t border-slate-800 pt-3.5">
          {ticket.can_approve && (
            <>
              <input
                aria-label="审批意见"
                placeholder="填写审批意见（选填）…"
                className={`${fieldClass} mt-0 h-8 min-w-[220px] flex-1`}
                value={comment}
                onChange={(e) => setComment(e.target.value)}
              />
              <button
                type="button"
                disabled={busy || expired}
                onClick={() => void decide("approve")}
                className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-emerald-500 px-3.5 text-xs font-medium text-white transition active:scale-[0.985] hover:bg-emerald-400 disabled:opacity-50"
              >
                <Check className="h-3.5 w-3.5" aria-hidden="true" />
                通过
              </button>
              <button
                type="button"
                disabled={busy || expired}
                onClick={() => void decide("reject")}
                className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-rose-500/35 bg-rose-500/10 px-3.5 text-xs font-medium text-rose-300 transition hover:bg-rose-500/20 disabled:opacity-50"
              >
                <X className="h-3.5 w-3.5" aria-hidden="true" />
                拒绝
              </button>
            </>
          )}
          {ticket.can_retry && (
            <button
              type="button"
              disabled={busy || expired}
              onClick={() => void decide("retry")}
              className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-sky-500 px-3.5 text-xs font-medium text-white transition hover:bg-sky-400 disabled:opacity-50"
            >
              <RotateCw className="h-3.5 w-3.5" aria-hidden="true" />
              重试执行
            </button>
          )}
        </div>
      )}

      {error && (
        <p role="alert" className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
          {error}
        </p>
      )}
    </article>
  );
}
