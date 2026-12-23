"use client";
import { useState } from "react";
import { ArrowRight, ClipboardCheck, SlidersHorizontal } from "lucide-react";
import { rbacRequest } from "@/lib/api";
import type { PolicyDecision, ClusterDeploymentInfo, ChangeRequest, ScaleInput } from "@/lib/types";
import { fieldClass, RbacDialog } from "./RbacDialog";

export function ScaleButton({ decision, onClick }: { decision: PolicyDecision; onClick: () => void }) {
  if (decision.decision === "deny") return null;
  const approval = decision.decision === "approve";
  const Icon = approval ? ClipboardCheck : SlidersHorizontal;
  return (
    <button
      type="button"
      title={decision.policy_name || decision.reason}
      onClick={onClick}
      className={`inline-flex items-center gap-1 whitespace-nowrap rounded-lg border px-2.5 py-1 text-[11px] font-medium ${approval ? "border-amber-500/40 bg-amber-500/10 text-amber-300 hover:bg-amber-500/20" : "border-slate-700 bg-slate-900 text-slate-200 hover:border-sky-500/50 hover:text-sky-300"}`}
    >
      <Icon size={13} />
      {approval ? "申请扩缩容" : "扩缩容"}
    </button>
  );
}

export function ReplicaDiff({ before, after }: { before: number; after: number | null }) {
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-xl border border-slate-800 bg-slate-900/60 px-4 py-3 text-sm font-semibold tabular-nums">
      <span className="text-slate-300">{before} 副本</span>
      <ArrowRight size={16} className="text-slate-400" />
      <span className="rounded-lg bg-sky-500/10 px-2 py-1 text-sky-300">{after ?? "—"} 副本</span>
    </div>
  );
}

export function ScaleDialog({
  clusterId,
  dep,
  decision,
  onClose,
  onSuccess,
}: {
  clusterId: string;
  dep: ClusterDeploymentInfo;
  decision: PolicyDecision;
  onClose: () => void;
  onSuccess: (replicas: number, request?: ChangeRequest) => void;
}) {
  const [value, setValue] = useState(String(dep.desired_replicas));
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  if (decision.decision === "deny") return null;
  const approval = decision.decision === "approve";
  const count = Number(value);
  const valid = value !== "" && Number.isInteger(count) && count >= 0 && count <= 100;
  async function save() {
    if (!valid || count === dep.desired_replicas) {
      setError("请输入与当前副本数不同的整数，范围为 0 至 100。");
      return;
    }
    if (approval && !reason.trim()) {
      setError("请填写变更原因。");
      return;
    }
    if (decision.expires_at && Date.parse(decision.expires_at) <= Date.now()) {
      setError("授权已过期，请刷新权限。");
      return;
    }
    setBusy(true);
    setError("");
    try {
      if (approval) {
        const input: ScaleInput = {
          kind: "prod_scale",
          cluster_id: Number(clusterId),
          namespace: dep.namespace,
          resource_kind: "Deployment",
          resource_name: dep.name,
          target_replicas: count,
          reason: reason.trim(),
        };
        const result = await rbacRequest<ChangeRequest>("change-requests", "POST", input);
        if (!result?.id) throw new Error("未能确认提交结果，请在审批中心核对。");
        onSuccess(count, result);
      } else {
        await rbacRequest(
          `clusters/${clusterId}/deployments/${encodeURIComponent(dep.namespace)}/${encodeURIComponent(dep.name)}/scale`,
          "PUT",
          { replicas: count },
        );
        onSuccess(count);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "操作失败，请稍后重试。");
      setBusy(false);
    }
  }
  return (
    <RbacDialog
      busy={busy}
      title={approval ? "提交线上扩缩容审批申请" : "调整 Deployment 副本数"}
      submit={approval ? "提交审批申请" : "确认扩缩容"}
      error={error}
      onSubmit={save}
      onClose={onClose}
    >
      <p className="break-all font-mono text-slate-300">
        {dep.namespace} / {dep.name}
      </p>
      {approval && (
        <p className="rounded-xl border border-amber-500/30 bg-amber-500/10 p-3 leading-5 text-amber-300">
          审批策略 · {decision.policy_name || decision.reason}，通过后自动执行。
        </p>
      )}
      <p>
        当前副本数 {dep.desired_replicas} · 已就绪 {dep.ready_replicas}
      </p>
      <label className="block">
        目标副本数（0 至 100）
        <input
          className={fieldClass}
          type="number"
          required
          min={0}
          max={100}
          step={1}
          value={value}
          onChange={(e) => {
            setValue(e.target.value);
            setError("");
          }}
        />
      </label>
      <ReplicaDiff before={dep.desired_replicas} after={valid ? count : null} />
      {count === 0 && valid && <p className="text-rose-300">缩容至 0 将停止该服务的全部副本。</p>}
      {approval && (
        <label className="block">
          变更原因（必填）
          <textarea
            className={fieldClass}
            rows={3}
            required
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            placeholder="说明变更原因和预期影响，请勿填写密码、令牌等敏感信息。"
          />
        </label>
      )}
    </RbacDialog>
  );
}
