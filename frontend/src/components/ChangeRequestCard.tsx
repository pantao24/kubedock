"use client";

import Link from "next/link";
import { useState } from "react";
import { CheckCircle2, Clock3, RefreshCw, SlidersHorizontal, XCircle } from "lucide-react";
import { rbacRequest } from "@/lib/api";
import type { ChangeRequest, ChangeStatus, VoteInput, ChangeKind, ComputeChange } from "@/lib/types";
import { ReplicaDiff } from "./DeploymentScale";
import { useGovernance } from "./UserContext";
import { secondaryClass } from "./RbacDialog";

const labels: Record<ChangeStatus, string> = {
  pending: "待审批",
  executing: "执行中",
  succeeded: "已自动执行",
  rejected: "已驳回",
  blocked_freeze: "封网挂起",
  stale: "Diff 已过期",
  failed: "执行失败",
};
export const changeKindLabels: Record<ChangeKind, string> = {
  prod_scale: "线上扩缩容",
  prod_exec: "生产终端放行",
  prod_edit_compute: "生产容器配额",
  prod_edit_env: "生产环境变量",
  prod_configmap_write: "生产 ConfigMap",
};

const computeFields: [keyof ComputeChange, string][] = [
  ["cpu_request", "CPU Request"], ["cpu_limit", "CPU Limit"],
  ["memory_request", "内存 Request"], ["memory_limit", "内存 Limit"],
];

function ChangeDetails({ cr, now }: { cr: ChangeRequest; now: number }) {
  const keys = cr.kind === "prod_edit_env" ? cr.env_vars?.map(({ name }) => name) : cr.config_keys;
  switch (cr.kind) {
    case "prod_scale":
      return <ReplicaDiff before={cr.base_replicas} after={cr.target_replicas ?? cr.base_replicas} />;
    case "prod_exec": {
      const until = Date.parse(cr.exec_until ?? "");
      return <p>{cr.status === "succeeded" && until > 0 && (until > now ? `已放行，有效至 ${formatTime(cr.exec_until!)}` : "放行已过期")}</p>;
    }
    case "prod_edit_compute":
      return <dl className="space-y-1">{computeFields.map(([key, label]) => (
        <div key={key} className="flex gap-2"><dt>{label}</dt><dd className="font-mono">{cr.write_base?.compute?.[key] || "-"} → {cr[key] || "-"}</dd></div>
      ))}</dl>;
    default:
      return <div className="min-w-0 break-words space-y-1">
        <p>原有键 · {cr.write_base?.keys?.join("、") || "-"}</p>
        <p>提交后 · {keys?.join("、") || "-"}</p>
      </div>;
  }
}

const formatTime = (s: string) => new Date(s).toLocaleString("zh-CN", { hour12: false });

export default function ChangeRequestCard({
  cr,
  cluster,
  now,
  onUpdated,
}: {
  cr: ChangeRequest;
  cluster?: string;
  now: number;
  onUpdated: (result: ChangeRequest) => void;
}) {
  const { currentUser, members, hasPermission, refreshGovernance } = useGovernance();
  const [comment, setComment] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [recorded, setRecorded] = useState(false);
  if (!currentUser) return null;
  const id = currentUser.id;
  const isApplicant = id === cr.requester_id;
  const selfBlocked = cr.policy.forbid_self_approve && isApplicant;
  const candidate = cr.candidate_ids.includes(id);
  const voted = cr.votes.some((v) => v.voter_id === id);
  const expired = Date.parse(cr.expires_at) <= now;
  const pending = cr.status === "pending";
  const canVote =
    pending && !expired && candidate && !selfBlocked && !voted && hasPermission("change:approve");
  const retry =
    (cr.status === "blocked_freeze" || cr.status === "failed") &&
    !expired &&
    (isApplicant || candidate || currentUser.role === "platform_admin");
  const status = expired && pending ? "已超时" : labels[cr.status];
  const tone =
    cr.status === "succeeded"
      ? "bg-emerald-500/10 text-emerald-300"
      : cr.status === "failed" || cr.status === "rejected"
        ? "bg-rose-500/10 text-rose-300"
        : cr.status === "executing"
          ? "bg-sky-500/10 text-sky-300"
          : "bg-amber-500/10 text-amber-300";
  async function decide(action: VoteInput["decision"] | "retry") {
    if (busy || Date.parse(cr.expires_at) <= Date.now()) {
      setError("工单已超时，请重新申请。");
      return;
    }
    setBusy(true);
    setError("");
    setRecorded(false);
    try {
      const result = await rbacRequest<ChangeRequest>(
        `change-requests/${cr.id}/${action === "retry" ? "retry" : "decide"}`,
        "POST",
        action === "retry" ? undefined : ({ decision: action, comment: comment.trim() } satisfies VoteInput),
      );
      if (result?.id !== cr.id || !labels[result.status]) throw new Error("未能确认执行结果，请刷新核对。");
      onUpdated(result);
      setRecorded(true);
      setComment("");
      void refreshGovernance();
    } catch (e) {
      setError(e instanceof Error ? e.message : "提交失败，请刷新后重试。");
    } finally {
      setBusy(false);
    }
  }
  return (
    <article className="space-y-4 rounded-2xl border border-slate-800 bg-[#0f1629] p-5 text-xs text-slate-300 shadow-sm">
      <header className="flex flex-wrap items-center gap-2">
        <span className="inline-flex items-center gap-1.5 rounded-lg bg-sky-500/10 px-2.5 py-1.5 font-semibold text-sky-300">
          <SlidersHorizontal size={14} />
          {changeKindLabels[cr.kind]}
        </span>
        <h2 className="text-sm font-semibold text-white">
          #{cr.id} {cr.app_code}
        </h2>
        <span className={`rounded-full px-2.5 py-1 font-semibold ${tone}`}>{status}</span>
        <span className="ml-auto inline-flex items-center gap-1 text-slate-400">
          <Clock3 size={13} />
          {formatTime(cr.created_at)}
        </span>
      </header>
      <div className="grid gap-3 md:grid-cols-[1fr_auto] md:items-center">
        <div className="min-w-0 space-y-2">
          <p className="flex flex-wrap items-center gap-2 break-all">
            <Link href={`/clusters/${cr.cluster_id}`} className="font-medium text-sky-300 hover:underline">
              {cluster || "集群 #" + cr.cluster_id}
            </Link>{" "}
            · {cr.namespace} · <code className="text-white">{cr.resource_kind} / {cr.resource_name}{cr.container && ` / ${cr.container}`}</code>
          </p>
          <p className="break-words leading-5">
            <span className="mr-2 text-slate-400">发起人</span>
            {cr.requester}
            <span className="mx-2 text-slate-500">·</span>
            <span className="mr-2 text-slate-400">变更原因</span>
            {cr.reason}
          </p>
        </div>
        <ChangeDetails cr={cr} now={now} />
      </div>
      <div className="space-y-2.5 rounded-xl border border-slate-800 bg-[#0d1425] px-4 py-3">
        <div className="flex flex-wrap items-center gap-2">
          <span className="font-medium text-white">{cr.policy.name}</span>
          <span className="rounded-md bg-slate-800 px-2 py-1">
            {cr.policy.mode === "all" ? "会签" : "或签"}
          </span>
          {cr.policy.forbid_self_approve && <span className="text-rose-300">禁止自审</span>}
          <span className="ml-auto text-slate-400">{formatTime(cr.expires_at)} 截止</span>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-slate-400">候选审批人</span>
          {cr.candidate_ids.map((uid) => {
            const person = members.find((m) => m.id === uid);
            const vote = cr.votes.find((v) => v.voter_id === uid);
            return (
              <span
                key={uid}
                className={`rounded-md px-2 py-1 ${vote?.decision === "approve" ? "text-emerald-300 bg-emerald-500/10" : vote ? "text-rose-300 bg-rose-500/10" : "bg-slate-800"}`}
              >
                {person?.display_name || vote?.username || "成员 #" + uid}{" "}
                {vote ? (vote.decision === "approve" ? "· 已批准" : "· 已驳回") : ""}
              </span>
            );
          })}
        </div>
        {cr.votes.map((v) => (
          <p key={v.voter_id} className="break-words border-t border-slate-800 pt-2 leading-5">
            <span className="text-slate-400">{formatTime(v.created_at)}</span> · {v.username}{" "}
            {v.decision === "approve" ? "批准" : "驳回"}
            {v.comment && " · " + v.comment}
          </p>
        ))}
      </div>
      {(recorded || cr.message) && (
        <p role="status" className={`rounded-lg px-3 py-2 leading-5 ${tone}`}>
          {recorded && pending ? "已记录你的会签意见，等待其他审批人。" : status}
          {cr.message && " · " + cr.message}
        </p>
      )}
      {cr.status === "stale" && (
        <p className="text-amber-300">
          审批期间目标资源、权限或配置已变动，工单已作废。请
          <Link className="underline" href={`/clusters/${cr.cluster_id}`}>
            返回集群页
          </Link>
          重新生成 Diff 发起申请。
        </p>
      )}
      {pending && !expired && selfBlocked && (
        <p className="text-slate-400">禁止发起人自审，等待其他审批人处理。</p>
      )}
      {expired && (pending || cr.status === "blocked_freeze") && (
        <p className="text-amber-300">工单已超时，请重新提交申请。</p>
      )}
      {canVote && (
        <div className="flex flex-wrap items-center gap-2">
          <input
            aria-label="变更审批意见"
            disabled={busy}
            placeholder="填写审批意见（可选，请勿包含敏感信息）"
            value={comment}
            onChange={(e) => setComment(e.target.value)}
            className="min-w-48 flex-1 rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-white outline-none focus:border-sky-500"
          />
          <button
            disabled={busy}
            onClick={() => decide("approve")}
            className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-500 px-4 py-2 font-semibold text-white hover:bg-emerald-400 disabled:opacity-50"
          >
            <CheckCircle2 size={14} />
            {busy ? "处理中…" : "批准并自动执行"}
          </button>
          <button
            disabled={busy}
            onClick={() => decide("reject")}
            className="inline-flex items-center gap-1.5 rounded-lg border border-rose-500/40 px-4 py-2 text-rose-300 hover:bg-rose-500/10 disabled:opacity-50"
          >
            <XCircle size={14} />
            驳回
          </button>
        </div>
      )}
      {canVote && cr.policy.mode === "all" && (
        <p className="text-slate-400">全部候选人批准后才会自动执行。</p>
      )}
      {retry && (
        <button disabled={busy} className={secondaryClass} onClick={() => decide("retry")}>
          <RefreshCw size={14} className={busy ? "animate-spin" : ""} />
          {busy ? "执行中…" : "重试执行"}
        </button>
      )}
      {error && (
        <p role="alert" className="text-rose-300">
          {error}
        </p>
      )}
    </article>
  );
}
