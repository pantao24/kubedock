"use client";

import { useEffect, useState } from "react";
import LegacyTickets from "@/components/LegacyTickets";
import { Heading, LoadState, Select, fieldClass, panel, secondaryClass, useWorkspaceData, useWorkspaceRequest } from "@/components/WorkspaceData";
import { ticketQuery } from "@/lib/workspace";

interface Ticket {
  ticket_id: string; title: string; category: string; status: string; requester?: string;
  votes?: { username: string; decision: string }[]; approvers?: string[]; summary?: string;
  required_approvals?: number; expires_at?: string; payload?: { diff?: unknown; base_replicas?: number; desired_replicas?: number; target_replicas?: number; run_id?: number };
  can_approve?: boolean; can_retry?: boolean; app_code?: string;
}

export default function Page() {
  const [scope, setScope] = useState("pending_mine");
  const [category, setCategory] = useState("");
  const [status, setStatus] = useState("");
  const [search, setSearch] = useState("");
  const state = useWorkspaceData<{ tickets: Ticket[] }>("itsm/tickets?" + ticketQuery(scope, category, status, search));
  if (state.missing) return <LegacyTickets />;
  return <div className="space-y-5">
    <Heading title="统一工单池" />
    <div className="flex flex-wrap gap-2" aria-label="工单范围">
      {[["pending_mine", "待我审批"], ["created_by_me", "我发起的"], ["all", "全部工单"]].map(([key, label]) =>
        <button key={key} className={secondaryClass + (scope === key ? " bg-sky-500/20 text-sky-300" : "")}
          aria-pressed={scope === key} onClick={() => setScope(key)}>{label}</button>)}
    </div>
    <div className="flex flex-wrap items-end gap-3">
      <Select label="工单类型" value={category} onChange={setCategory}
        options={[["", "全部类型"], ["release_approval", "发布审批"], ["k8s_change", "K8s 变更"]]} />
      <Select label="状态" value={status} onChange={setStatus}
        options={[["", "全部状态"], ["pending", "待审批"], ["approved", "已通过"], ["rejected", "已拒绝"], ["blocked_freeze", "封网挂起"], ["failed", "执行失败"]]} />
      <label className="text-xs text-slate-400">搜索工单<input className={fieldClass} value={search} onChange={e => setSearch(e.target.value)} /></label>
      <button className={secondaryClass} onClick={state.reload}>刷新</button>
    </div>
    <LoadState error={state.error} loaded={!!state.data} />
    {state.data && !state.data.tickets?.length && <p className={panel}>当前筛选条件下暂无工单</p>}
    {state.data?.tickets?.map(ticket => <TicketCard key={ticket.ticket_id} ticket={ticket} reload={state.reload} />)}
  </div>;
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
  async function decide(action: "approve" | "reject" | "retry") {
    setBusy(true);
    setError("");
    try {
      await send(`itsm/tickets/${encodeURIComponent(ticket.ticket_id)}/${action === "retry" ? "retry" : "decide"}`,
        "POST", action === "retry" ? undefined : { decision: action, comment: comment.trim() });
      reload();
    } catch (error) { setError((error as Error).message); }
    finally { setBusy(false); }
  }
  return <article id={`ticket-${ticket.ticket_id}`} className={panel + " scroll-mt-20 space-y-3 text-sm"}>
    <h2 className="font-semibold text-white">{ticket.title || ticket.app_code || ticket.ticket_id}</h2>
    <p className="text-slate-400">#{ticket.ticket_id} · {ticket.category} · {ticket.status}{ticket.requester && ` · 发起人 ${ticket.requester}`}</p>
    {ticket.required_approvals != null && <p>会签进度 {ticket.votes?.filter(vote => vote.decision === "approve").length ?? 0} / {ticket.required_approvals}</p>}
    {Number.isFinite(expires) && <p>{expires <= now ? "已超时" : `截止时间 ${Math.ceil((expires - now) / 60000) + " 分钟后截止"}`}</p>}
    {ticket.summary && <p>{ticket.summary}</p>}
    {ticket.approvers?.length ? <p className="text-slate-400">审批人 {ticket.approvers.join("、")}</p> : null}
    {ticket.payload?.base_replicas != null && <p>副本数 {ticket.payload.base_replicas} → {ticket.payload.desired_replicas ?? ticket.payload.target_replicas}</p>}
    {ticket.category === "k8s_change" && ticket.payload != null && <details><summary className="cursor-pointer text-sky-300">变更 Diff</summary>
      <pre className="mt-2 overflow-x-auto whitespace-pre-wrap text-xs">{JSON.stringify(ticket.payload.diff ?? ticket.payload, null, 2)}</pre>
    </details>}
    {ticket.can_approve && <input aria-label="审批意见" placeholder="审批意见" className={fieldClass} value={comment} onChange={e => setComment(e.target.value)} />}
    <div className="flex gap-2">
      {ticket.can_approve && <><button className={secondaryClass} disabled={busy || expires <= now} onClick={() => void decide("approve")}>通过</button>
        <button className={secondaryClass} disabled={busy || expires <= now} onClick={() => void decide("reject")}>拒绝</button></>}
      {ticket.can_retry && <button className={secondaryClass} disabled={busy || expires <= now} onClick={() => void decide("retry")}>重试</button>}
    </div>
    {error && <p role="alert" className="text-rose-300">{error}</p>}
  </article>;
}
