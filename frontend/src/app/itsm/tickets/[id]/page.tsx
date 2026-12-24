"use client";

import React, { useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import {
  AlertTriangle,
  ArrowLeft,
  BadgeCheck,
  CalendarClock,
  Check,
  Clock,
  GitBranch,
  KeyRound,
  MessageSquare,
  Play,
  RefreshCw,
  RotateCw,
  Send,
  Snowflake,
  Terminal,
  Undo2,
  User,
  UserCheck,
  Users,
  X,
} from "lucide-react";
import StatusBadge from "@/components/ui/StatusBadge";
import LogViewer from "@/components/ui/LogViewer";
import { useConfirm } from "@/components/ui/ConfirmDialog";
import { useToast } from "@/components/ui/ToastProvider";
import { useGovernance } from "@/components/UserContext";
import {
  LoadState,
  fieldClass,
  primaryClass,
  secondaryClass,
  useWorkspaceData,
  useWorkspaceRequest,
} from "@/components/WorkspaceData";
import WorkflowGraphCanvas from "@/components/itsm/WorkflowGraphCanvas";
import {
  PRIORITY_META,
  RISK_LEVEL_META,
  WORKFLOW_NODE_META,
  WorkflowInstanceDetail,
  formatDateTime,
  formatSlaRemaining,
  getActivityActionLabel,
  getCategoryMeta,
} from "@/lib/itsmWorkflow";

export default function TicketDetailPage() {
  const params = useParams<{ id: string }>();
  const id = params?.id || "";
  const { currentUser, members } = useGovernance();
  const send = useWorkspaceRequest();
  const toast = useToast();
  const confirm = useConfirm();

  const state = useWorkspaceData<WorkflowInstanceDetail>(`itsm/instances/${encodeURIComponent(id)}`);
  const detail = state.data;

  const [selectedNodeKey, setSelectedNodeKey] = useState<string | null>(null);
  const [decisionComment, setDecisionComment] = useState("");
  const [transferTarget, setTransferTarget] = useState("");
  const [showTransfer, setShowTransfer] = useState(false);
  const [commentText, setCommentText] = useState("");
  const [actionBusy, setActionBusy] = useState(false);
  const [now, setNow] = useState(Date.now);

  useEffect(() => {
    const t = window.setInterval(() => setNow(Date.now()), 30000);
    return () => window.clearInterval(t);
  }, []);

  useEffect(() => {
    if (!detail) return;
    setSelectedNodeKey((prev) => {
      if (prev && detail.definition_snapshot?.graph?.nodes?.some((n) => n.key === prev)) {
        return prev;
      }
      if (detail.current_node_keys?.length) return detail.current_node_keys[0];
      const lastExec = detail.node_executions?.[detail.node_executions.length - 1];
      return lastExec?.node_key || detail.definition_snapshot?.graph?.nodes?.[0]?.key || null;
    });
  }, [detail]);

  const selectedNode = useMemo(
    () => detail?.definition_snapshot?.graph?.nodes?.find((n) => n.key === selectedNodeKey) || null,
    [detail, selectedNodeKey],
  );

  const selectedExecution = useMemo(() => {
    if (!detail || !selectedNodeKey) return null;
    const matches = (detail.node_executions || []).filter((ex) => ex.node_key === selectedNodeKey);
    return matches.length ? matches[matches.length - 1] : null;
  }, [detail, selectedNodeKey]);

  const formVars = useMemo(() => {
    const raw = detail?.variables?.form;
    return raw && typeof raw === "object" && !Array.isArray(raw)
      ? (raw as Record<string, unknown>)
      : {};
  }, [detail]);

  const runAction = async (
    endpoint: string,
    payload: Record<string, unknown> | undefined,
    successMsg: string,
  ) => {
    setActionBusy(true);
    try {
      await send<WorkflowInstanceDetail>(
        `itsm/instances/${encodeURIComponent(id)}/${endpoint}`,
        "POST",
        payload,
      );
      toast("success", successMsg);
      setDecisionComment("");
      setShowTransfer(false);
      setTransferTarget("");
      state.reload();
    } catch (err) {
      toast("error", (err as Error).message);
    } finally {
      setActionBusy(false);
    }
  };

  const handleWithdraw = async () => {
    if (!detail) return;
    const ok = await confirm({
      title: "撤回工单",
      target: `${detail.ticket_no} · ${detail.title}`,
      warning: "撤回后该工单将立即终止流转且不可恢复，是否确认撤回？",
    });
    if (!ok) return;
    await runAction("withdraw", { reason: decisionComment.trim() || "申请人主动撤回" }, "工单已撤回");
  };

  const handlePostComment = async (e: React.FormEvent) => {
    e.preventDefault();
    const content = commentText.trim();
    if (!content) return;
    setActionBusy(true);
    try {
      await send(`itsm/instances/${encodeURIComponent(id)}/comment`, "POST", { content });
      setCommentText("");
      toast("success", "评论已发布");
      state.reload();
    } catch (err) {
      toast("error", (err as Error).message);
    } finally {
      setActionBusy(false);
    }
  };

  if (!detail) {
    return (
      <div className="space-y-4">
        <Link
          href="/itsm/tickets"
          className="inline-flex items-center gap-1.5 text-xs text-slate-400 hover:text-white"
        >
          <ArrowLeft className="h-3.5 w-3.5" aria-hidden="true" />
          返回统一工单池
        </Link>
        <LoadState error={state.error} loaded={!!state.data} />
      </div>
    );
  }

  const cat = getCategoryMeta(detail.category);
  const risk = RISK_LEVEL_META[detail.risk_level] || RISK_LEVEL_META.medium;
  const prio = PRIORITY_META[detail.priority] || PRIORITY_META.normal;
  const sla = formatSlaRemaining(detail.sla_due_at, now, detail.finished_at, detail.status);
  const isTerminal = ["succeeded", "rejected", "withdrawn"].includes(detail.status);
  const canWithdraw =
    !isTerminal &&
    (currentUser?.username === detail.requester || currentUser?.role === "platform_admin");

  const iamOutput =
    selectedNode?.type === "service_task" &&
    selectedNode.service_task?.action === "iam_temp_binding" &&
    selectedExecution?.output
      ? selectedExecution.output
      : null;

  return (
    <div className="space-y-5">
      {/* Top Breadcrumb & Title Header */}
      <div className="space-y-3">
        <Link
          href="/itsm/tickets"
          className="inline-flex items-center gap-1.5 text-xs text-slate-400 transition hover:text-white"
        >
          <ArrowLeft className="h-3.5 w-3.5" aria-hidden="true" />
          返回统一工单池
        </Link>

        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="min-w-0 space-y-2">
            <div className="flex flex-wrap items-center gap-2">
              <span className="rounded-md border border-sky-500/35 bg-sky-500/10 px-2 py-0.5 font-mono text-xs font-semibold text-sky-300">
                {detail.ticket_no}
              </span>
              <span className={`rounded-md border px-2 py-0.5 text-[11px] font-medium ${cat.badgeClass}`}>
                {cat.label}
              </span>
              <span className={`rounded-md border px-2 py-0.5 text-[11px] font-medium ${risk.cls}`}>
                {risk.label}
              </span>
              <span className={`rounded-md border px-2 py-0.5 text-[11px] font-medium ${prio.cls}`}>
                优先级：{prio.label}
              </span>
              {detail.environment && (
                <span className="rounded-md border border-slate-700 bg-slate-900 px-2 py-0.5 font-mono text-[11px] text-slate-300">
                  {detail.environment}
                </span>
              )}
            </div>
            <h1 className="text-xl font-semibold tracking-tight text-white">{detail.title}</h1>
            <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-slate-400">
              <span className="inline-flex items-center gap-1">
                <User className="h-3.5 w-3.5 text-slate-500" aria-hidden="true" />
                申请人 <strong className="font-medium text-slate-200">{detail.requester}</strong>
              </span>
              <span className="inline-flex items-center gap-1 font-mono text-[11px]">
                <GitBranch className="h-3.5 w-3.5 text-slate-500" aria-hidden="true" />
                {detail.definition_snapshot?.name || detail.definition_code} ({detail.definition_code}@v{detail.definition_version})
              </span>
              {sla && (
                <span
                  className={`inline-flex items-center gap-1 font-mono text-[11px] font-medium ${
                    sla.breached ? "text-rose-400" : sla.urgent ? "text-amber-300" : "text-slate-300"
                  }`}
                >
                  <Clock className="h-3.5 w-3.5" aria-hidden="true" />
                  {sla.text}
                </span>
              )}
            </div>
          </div>

          <div className="flex items-center gap-2.5">
            <StatusBadge status={detail.status} />
            <button type="button" onClick={state.reload} className={secondaryClass}>
              <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
              刷新状态
            </button>
          </div>
        </div>
      </div>

      {/* Live Illuminated Workflow Graph */}
      <WorkflowGraphCanvas
        graph={detail.definition_snapshot?.graph || { nodes: [], edges: [] }}
        mode="runtime"
        selectedNodeKey={selectedNodeKey}
        instance={detail}
        nodeExecutions={detail.node_executions || []}
        onSelectNode={setSelectedNodeKey}
      />

      {/* Two-Column Main Detail Body */}
      <div className="grid gap-5 lg:grid-cols-[minmax(0,1fr)_340px]">
        {/* Left: Selected Node Detail + Form Data + Timeline & Comments */}
        <div className="min-w-0 space-y-5">
          {/* Selected Node Inspector */}
          {selectedNode && (
            <section className="kd-surface space-y-4 rounded-xl p-5">
              <div className="flex flex-wrap items-start justify-between gap-2 border-b border-slate-800 pb-3.5">
                <div className="space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span
                      className={`rounded-md border px-2 py-0.5 font-mono text-[10px] font-medium ${
                        (WORKFLOW_NODE_META[selectedNode.type] || WORKFLOW_NODE_META.service_task)
                          .badgeClass
                      }`}
                    >
                      {(WORKFLOW_NODE_META[selectedNode.type] || WORKFLOW_NODE_META.service_task).label}
                    </span>
                    <h2 className="text-sm font-semibold text-white">{selectedNode.name}</h2>
                    <span className="font-mono text-[11px] text-slate-500">({selectedNode.key})</span>
                  </div>
                  {selectedExecution && (
                    <div className="flex flex-wrap items-center gap-3 font-mono text-[11px] text-slate-400">
                      <span>开始：{formatDateTime(selectedExecution.started_at)}</span>
                      {selectedExecution.finished_at && (
                        <span>结束：{formatDateTime(selectedExecution.finished_at)}</span>
                      )}
                      {selectedExecution.external_ref && (
                        <span className="text-sky-300">ref: {selectedExecution.external_ref}</span>
                      )}
                    </div>
                  )}
                </div>
                {selectedExecution ? (
                  <StatusBadge status={selectedExecution.status} />
                ) : (
                  <span className="rounded-full border border-slate-700 bg-slate-800 px-2.5 py-0.5 text-[11px] text-slate-400">
                    尚未执行
                  </span>
                )}
              </div>

              {selectedExecution?.error_message && (
                <div
                  role="alert"
                  className="flex items-start gap-2 rounded-xl border border-rose-500/35 bg-rose-500/10 px-3.5 py-2.5 text-xs text-rose-300"
                >
                  <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" aria-hidden="true" />
                  <span>{selectedExecution.error_message}</span>
                </div>
              )}

              {/* Approval Node Details */}
              {selectedNode.type === "approval" && (
                <div className="space-y-3 text-xs">
                  <div className="grid gap-3 rounded-xl border border-slate-800 bg-slate-900/40 p-3.5 sm:grid-cols-2">
                    <div>
                      <span className="kd-section-eyebrow">审批模式</span>
                      <p className="mt-1 font-medium text-white">
                        {selectedNode.approval?.mode === "all"
                          ? "会签（全部候选人通过）"
                          : "或签（任一候选人通过）"}
                        {selectedNode.approval?.forbid_self_approve ? " · 禁止自审" : ""}
                      </p>
                    </div>
                    <div>
                      <span className="kd-section-eyebrow">候选审批人</span>
                      <div className="mt-1 flex flex-wrap gap-1.5">
                        {(selectedExecution?.assignees || selectedNode.approval?.approvers || []).length ? (
                          (selectedExecution?.assignees || selectedNode.approval?.approvers || []).map(
                            (u) => (
                              <span
                                key={u}
                                className="inline-flex items-center gap-1 rounded border border-slate-700 bg-slate-900 px-2 py-0.5 font-mono text-[11px] text-slate-200"
                              >
                                <Users className="h-3 w-3 text-slate-400" aria-hidden="true" />
                                {u}
                              </span>
                            ),
                          )
                        ) : (
                          <span className="text-slate-400">按角色/Owner 动态解析</span>
                        )}
                      </div>
                    </div>
                  </div>

                  {selectedExecution?.votes && selectedExecution.votes.length > 0 && (
                    <div className="space-y-1.5">
                      <span className="kd-section-eyebrow">审批投票记录</span>
                      {selectedExecution.votes.map((v, i) => (
                        <div
                          key={i}
                          className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-900/40 px-3 py-2"
                        >
                          <div className="flex items-center gap-2">
                            <span className="font-medium text-white">{v.actor}</span>
                            <StatusBadge status={v.decision === "approve" ? "approved" : "rejected"} />
                            {v.comment && <span className="text-slate-300">「{v.comment}」</span>}
                          </div>
                          <span className="font-mono text-[11px] text-slate-500">
                            {formatDateTime(v.at)}
                          </span>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              )}

              {/* IAM Temp Binding Highlighted Card */}
              {iamOutput && (
                <div className="space-y-3 rounded-xl border border-emerald-500/35 bg-emerald-500/[0.06] p-4 text-xs">
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2 font-semibold text-emerald-300">
                      <KeyRound className="h-4 w-4" aria-hidden="true" />
                      IAM 临时权限已自动签发生效
                    </div>
                    <span className="rounded border border-emerald-500/35 bg-emerald-500/10 px-2 py-0.5 font-mono text-[11px] text-emerald-300">
                      Binding #{String(iamOutput.binding_id ?? "0")}
                    </span>
                  </div>
                  <div className="grid gap-3 sm:grid-cols-3">
                    <div>
                      <span className="kd-section-eyebrow">被授权用户</span>
                      <p className="mt-1 font-mono font-medium text-white">
                        {String(iamOutput.username || "—")}
                      </p>
                    </div>
                    <div>
                      <span className="kd-section-eyebrow">临时角色</span>
                      <p className="mt-1 font-mono font-medium text-sky-300">
                        {String(iamOutput.role_id || "—")}
                      </p>
                    </div>
                    <div>
                      <span className="kd-section-eyebrow">作用域</span>
                      <p className="mt-1 font-mono text-slate-200">
                        {String(iamOutput.scope_type || "global")}
                        {iamOutput.scope_ref ? ` / ${String(iamOutput.scope_ref)}` : ""}
                      </p>
                    </div>
                    <div>
                      <span className="kd-section-eyebrow">有效期至 (TTL)</span>
                      <p className="mt-1 font-mono font-semibold text-amber-300">
                        {formatDateTime(String(iamOutput.expires_at || ""))}
                      </p>
                    </div>
                    <div>
                      <span className="kd-section-eyebrow">签发人</span>
                      <p className="mt-1 text-slate-200">{String(iamOutput.granted_by || "—")}</p>
                    </div>
                    <div>
                      <span className="kd-section-eyebrow">签发模式</span>
                      <p className="mt-1 font-mono text-slate-300">{String(iamOutput.mode || "—")}</p>
                    </div>
                  </div>
                </div>
              )}

              {/* Script Task Logs & Exit Code */}
              {selectedNode.type === "script_task" && (
                <div className="space-y-3 text-xs">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="inline-flex items-center gap-1.5 font-medium text-slate-300">
                      <Terminal className="h-3.5 w-3.5 text-emerald-400" aria-hidden="true" />
                      脚本：{selectedNode.script_task?.script_code || "inline"}
                    </span>
                    {selectedExecution?.output?.exit_code !== undefined && (
                      <span
                        className={`rounded-full border px-2 py-0.5 font-mono text-[11px] font-semibold ${
                          Number(selectedExecution.output.exit_code) === 0
                            ? "border-emerald-500/35 bg-emerald-500/10 text-emerald-300"
                            : "border-rose-500/35 bg-rose-500/10 text-rose-300"
                        }`}
                      >
                        exit_code = {String(selectedExecution.output.exit_code)}
                      </span>
                    )}
                    {selectedExecution?.output?.mode ? (
                      <span className="rounded border border-slate-700 bg-slate-900 px-2 py-0.5 font-mono text-[11px] text-sky-300">
                        {String(selectedExecution.output.mode)}
                      </span>
                    ) : null}
                  </div>
                  <LogViewer
                    lines={(selectedExecution?.logs_text || "").split("\n").filter(Boolean)}
                    filename={`${detail.ticket_no}-${selectedNode.key}.log`}
                    empty="该脚本节点尚未产生执行日志"
                  />
                </div>
              )}

              {/* Structured Input / Output Variables for Any Executed Node */}
              {selectedExecution &&
                ((selectedExecution.input && Object.keys(selectedExecution.input).length > 0) ||
                  (selectedExecution.output && Object.keys(selectedExecution.output).length > 0)) && (
                  <div className="grid gap-3 sm:grid-cols-2">
                    {selectedExecution.input && Object.keys(selectedExecution.input).length > 0 && (
                      <div className="rounded-xl border border-slate-800 bg-slate-900/40 p-3">
                        <p className="kd-section-eyebrow mb-2">节点输入变量 (Input)</p>
                        <pre className="max-h-44 overflow-auto font-mono text-[11px] text-slate-300">
                          {JSON.stringify(selectedExecution.input, null, 2)}
                        </pre>
                      </div>
                    )}
                    {selectedExecution.output && Object.keys(selectedExecution.output).length > 0 && (
                      <div className="rounded-xl border border-slate-800 bg-slate-900/40 p-3">
                        <p className="kd-section-eyebrow mb-2">节点输出变量 (Output)</p>
                        <pre className="max-h-44 overflow-auto font-mono text-[11px] text-emerald-300">
                          {JSON.stringify(selectedExecution.output, null, 2)}
                        </pre>
                      </div>
                    )}
                  </div>
                )}
            </section>
          )}

          {/* Ticket Form Parameters */}
          <section className="kd-surface space-y-3 rounded-xl p-5">
            <h2 className="text-sm font-semibold tracking-tight text-white">工单提交参数</h2>
            {Object.keys(formVars).length === 0 ? (
              <p className="text-xs text-slate-400">无表单提交参数。</p>
            ) : (
              <dl className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                {Object.entries(formVars).map(([k, v]) => {
                  const schemaField = detail.definition_snapshot?.form_schema?.find(
                    (f) => f.key === k,
                  );
                  return (
                    <div
                      key={k}
                      className="rounded-lg border border-slate-800 bg-slate-900/40 px-3 py-2.5"
                    >
                      <dt className="flex items-center justify-between text-[11px] text-slate-400">
                        <span>{schemaField?.label || k}</span>
                        <span className="font-mono text-[10px] text-slate-500">{k}</span>
                      </dt>
                      <dd className="mt-1 break-all font-mono text-xs font-medium text-white">
                        {typeof v === "object" ? JSON.stringify(v) : String(v ?? "—")}
                      </dd>
                    </div>
                  );
                })}
              </dl>
            )}
          </section>

          {/* Activity Timeline & Collaborative Comments */}
          <section className="kd-surface space-y-4 rounded-xl p-5">
            <div className="flex items-center justify-between">
              <h2 className="inline-flex items-center gap-2 text-sm font-semibold tracking-tight text-white">
                <MessageSquare className="h-4 w-4 text-sky-400" aria-hidden="true" />
                流转时间轴与协同评论 ({detail.activities?.length || 0})
              </h2>
            </div>

            <ol className="space-y-3 border-l border-slate-800 pl-4">
              {(detail.activities || []).map((act) => (
                <li key={act.id} className="relative space-y-1">
                  <span
                    className={`absolute top-1.5 -left-[21px] h-2.5 w-2.5 rounded-full border-2 border-[#090d16] ${
                      act.action.includes("failed") || act.action === "rejected"
                        ? "bg-rose-500"
                        : act.action.includes("freeze")
                        ? "bg-amber-500"
                        : act.action.includes("approved") ||
                          act.action.includes("succeeded") ||
                          act.action === "completed"
                        ? "bg-emerald-500"
                        : "bg-sky-500"
                    }`}
                  />
                  <div className="flex flex-wrap items-center gap-2 text-xs">
                    <span className="font-semibold text-white">{act.actor}</span>
                    <span className="rounded border border-slate-700 bg-slate-900 px-1.5 py-0.5 text-[10px] font-medium text-slate-300">
                      {getActivityActionLabel(act.action)}
                    </span>
                    {act.node_key && (
                      <span className="font-mono text-[10px] text-sky-400">@{act.node_key}</span>
                    )}
                    <span className="ml-auto font-mono text-[11px] text-slate-500">
                      {formatDateTime(act.created_at)}
                    </span>
                  </div>
                  {act.content && (
                    <p className="rounded-lg border border-slate-800/80 bg-slate-900/40 px-3 py-2 text-xs leading-relaxed text-slate-300">
                      {act.content}
                    </p>
                  )}
                </li>
              ))}
            </ol>

            {/* Comment Composer */}
            <form onSubmit={handlePostComment} className="flex gap-2 border-t border-slate-800 pt-3.5">
              <input
                aria-label="发表协同评论"
                placeholder="补充排查记录、审批说明或 @相关人…"
                value={commentText}
                onChange={(e) => setCommentText(e.target.value)}
                className={`${fieldClass} mt-0 flex-1`}
              />
              <button
                type="submit"
                disabled={actionBusy || !commentText.trim()}
                className={primaryClass}
              >
                <Send className="h-3.5 w-3.5" aria-hidden="true" />
                发表评论
              </button>
            </form>
          </section>
        </div>

        {/* Right Sticky Action & Metadata Rail */}
        <aside className="space-y-4">
          {/* Contextual Action Panel */}
          <section className="kd-surface space-y-3.5 rounded-xl p-4">
            <h2 className="text-sm font-semibold tracking-tight text-white">工单处置操作</h2>

            {detail.status === "waiting_approval" && (
              <div className="space-y-3">
                <p className="text-xs text-slate-400">
                  当前停留在审批节点{" "}
                  <code className="kd-inline-code rounded px-1 font-mono">
                    {detail.current_node_keys?.join(", ")}
                  </code>
                  ，请填写意见后选择处置动作。
                </p>
                <textarea
                  rows={3}
                  aria-label="审批意见"
                  placeholder="填写同意/驳回/转交意见（选填）…"
                  value={decisionComment}
                  onChange={(e) => setDecisionComment(e.target.value)}
                  className={fieldClass}
                />
                <div className="grid grid-cols-2 gap-2">
                  <button
                    type="button"
                    disabled={actionBusy}
                    onClick={() =>
                      void runAction(
                        "approve",
                        { comment: decisionComment.trim() },
                        "已同意该审批节点，流程继续推进",
                      )
                    }
                    className="inline-flex h-9 items-center justify-center gap-1.5 rounded-lg bg-emerald-500 px-3 text-xs font-semibold text-white transition hover:bg-emerald-400 disabled:opacity-50"
                  >
                    <Check className="h-3.5 w-3.5" aria-hidden="true" />
                    同意通过
                  </button>
                  <button
                    type="button"
                    disabled={actionBusy}
                    onClick={() =>
                      void runAction(
                        "reject",
                        { comment: decisionComment.trim() || "审批驳回" },
                        "已驳回该工单",
                      )
                    }
                    className="inline-flex h-9 items-center justify-center gap-1.5 rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 text-xs font-semibold text-rose-300 transition hover:bg-rose-500/20 disabled:opacity-50"
                  >
                    <X className="h-3.5 w-3.5" aria-hidden="true" />
                    驳回工单
                  </button>
                </div>

                {/* Transfer Sub-Panel */}
                <button
                  type="button"
                  onClick={() => setShowTransfer((v) => !v)}
                  className={`${secondaryClass} w-full`}
                >
                  <UserCheck className="h-3.5 w-3.5" aria-hidden="true" />
                  转交他人审批 (Transfer)
                </button>
                {showTransfer && (
                  <div className="space-y-2 rounded-lg border border-slate-800 bg-slate-900/50 p-3">
                    <label className="block text-[11px] font-medium text-slate-400">
                      选择或输入转交目标用户
                      {members.length > 0 ? (
                        <select
                          className={fieldClass}
                          value={transferTarget}
                          onChange={(e) => setTransferTarget(e.target.value)}
                        >
                          <option value="">选择成员…</option>
                          {members
                            .filter((m) => (m.status || "active") === "active")
                            .map((m) => (
                              <option key={m.username} value={m.username}>
                                {m.display_name} ({m.username})
                              </option>
                            ))}
                        </select>
                      ) : (
                        <input
                          className={`${fieldClass} font-mono`}
                          placeholder="输入用户名"
                          value={transferTarget}
                          onChange={(e) => setTransferTarget(e.target.value)}
                        />
                      )}
                    </label>
                    <button
                      type="button"
                      disabled={actionBusy || !transferTarget.trim()}
                      onClick={() =>
                        void runAction(
                          "transfer",
                          {
                            target_user: transferTarget.trim(),
                            comment: decisionComment.trim(),
                          },
                          `已转交给 ${transferTarget.trim()} 审批`,
                        )
                      }
                      className={`${primaryClass} w-full`}
                    >
                      确认转交
                    </button>
                  </div>
                )}
              </div>
            )}

            {detail.status === "blocked_by_freeze" && (
              <div className="space-y-3">
                <div className="rounded-xl border border-amber-500/35 bg-amber-500/10 p-3 text-xs text-amber-300">
                  <div className="flex items-center gap-1.5 font-semibold">
                    <Snowflake className="h-4 w-4" aria-hidden="true" />
                    当前命中生产封网门禁，流程已自动挂起
                  </div>
                  <p className="mt-1 leading-relaxed opacity-90">
                    待全局或定时封网窗口解除后，可点击下方按钮从当前门禁节点继续向后执行。
                  </p>
                </div>
                <button
                  type="button"
                  disabled={actionBusy}
                  onClick={() =>
                    void runAction(
                      "resume",
                      { comment: "封网解除，恢复流程执行" },
                      "已触发恢复执行",
                    )
                  }
                  className={`${primaryClass} h-9 w-full`}
                >
                  <Play className="h-3.5 w-3.5" aria-hidden="true" />
                  封网解除后继续执行 (Resume)
                </button>
              </div>
            )}

            {detail.status === "failed" && (
              <div className="space-y-3">
                <div className="rounded-xl border border-rose-500/35 bg-rose-500/10 p-3 text-xs text-rose-300">
                  <div className="font-semibold">自动化节点执行失败</div>
                  <p className="mt-1 text-[11px] opacity-90">
                    {detail.error_message || "请排查上方失败节点日志，修复后可从当前失败节点幂等重试。"}
                  </p>
                </div>
                <button
                  type="button"
                  disabled={actionBusy}
                  onClick={() =>
                    void runAction("retry", { comment: "排查完成，重试失败节点" }, "已发起单节点重试")
                  }
                  className={`${primaryClass} h-9 w-full`}
                >
                  <RotateCw className="h-3.5 w-3.5" aria-hidden="true" />
                  失败单节点重试 (Retry)
                </button>
              </div>
            )}

            {isTerminal && (
              <div className="flex items-center gap-2 rounded-xl border border-slate-800 bg-slate-900/50 px-3.5 py-3 text-xs text-slate-300">
                <BadgeCheck className="h-4 w-4 shrink-0 text-emerald-400" aria-hidden="true" />
                <span>
                  该工单已到达终态（<strong className="text-white">{detail.status}</strong>），全部执行快照与审计记录已永久归档。
                </span>
              </div>
            )}

            {canWithdraw && (
              <button
                type="button"
                disabled={actionBusy}
                onClick={() => void handleWithdraw()}
                className="inline-flex h-8 w-full items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900/60 text-xs font-medium text-slate-300 transition hover:border-rose-500/40 hover:bg-rose-500/10 hover:text-rose-300 disabled:opacity-50"
              >
                <Undo2 className="h-3.5 w-3.5" aria-hidden="true" />
                申请人撤回工单 (Withdraw)
              </button>
            )}
          </section>

          {/* Metadata Card */}
          <section className="kd-surface space-y-2.5 rounded-xl p-4 text-xs">
            <h2 className="kd-section-eyebrow">流程快照与时间信息</h2>
            <dl className="divide-y divide-slate-800">
              <div className="flex justify-between py-2">
                <dt className="text-slate-400">工单编号</dt>
                <dd className="font-mono font-medium text-white">{detail.ticket_no}</dd>
              </div>
              <div className="flex justify-between py-2">
                <dt className="text-slate-400">冻结流程版本</dt>
                <dd className="font-mono text-sky-300">
                  {detail.definition_code}@v{detail.definition_version}
                </dd>
              </div>
              {detail.trigger_event && (
                <div className="flex justify-between py-2">
                  <dt className="text-slate-400">触发事件</dt>
                  <dd className="font-mono text-indigo-300">{detail.trigger_event}</dd>
                </div>
              )}
              <div className="flex justify-between py-2">
                <dt className="text-slate-400">创建时间</dt>
                <dd className="font-mono text-slate-300">{formatDateTime(detail.created_at)}</dd>
              </div>
              {detail.sla_due_at && (
                <div className="flex justify-between py-2">
                  <dt className="text-slate-400">SLA 截止</dt>
                  <dd className={`font-mono ${detail.sla_breached ? "text-rose-400" : "text-slate-300"}`}>
                    {formatDateTime(detail.sla_due_at)}
                  </dd>
                </div>
              )}
              {detail.planned_start_at && (
                <div className="py-2">
                  <dt className="flex items-center gap-1 text-slate-400">
                    <CalendarClock className="h-3.5 w-3.5" aria-hidden="true" />
                    计划变更窗口
                  </dt>
                  <dd className="mt-1 font-mono text-[11px] text-slate-200">
                    {formatDateTime(detail.planned_start_at)} ~ {formatDateTime(detail.planned_end_at)}
                  </dd>
                </div>
              )}
              {detail.finished_at && (
                <div className="flex justify-between py-2">
                  <dt className="text-slate-400">办结时间</dt>
                  <dd className="font-mono text-emerald-300">{formatDateTime(detail.finished_at)}</dd>
                </div>
              )}
            </dl>
          </section>
        </aside>
      </div>
    </div>
  );
}
