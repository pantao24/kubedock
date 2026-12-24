"use client";

import { useState } from "react";
import { ConfirmDialog } from "@/components/ui/ConfirmDialog";
import LogViewer from "@/components/ui/LogViewer";
import StatusBadge from "@/components/ui/StatusBadge";
import { useToast } from "@/components/ui/ToastProvider";
import { useGovernance } from "@/components/UserContext";
import { abortCanary, promoteCanary } from "@/lib/api";
import type { ReleaseRecord } from "@/lib/types";

type Action = "next" | "full" | "abort";

const stateLabels: Record<string, string> = {
  canary_deploying: "部署灰度实例中",
  promoting: "正在推进灰度",
  aborting: "正在回滚灰度",
};

export default function CanaryControls({ release, onUpdate }: {
  release: ReleaseRecord;
  onUpdate: (record: ReleaseRecord) => Promise<void>;
}) {
  const { actorHeaders } = useGovernance();
  const toast = useToast();
  const [confirmation, setConfirmation] = useState<"full" | "abort" | null>(null);
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const state = release.canary_state || release.status;
  const weight = release.canary_weight ?? 0;
  const steps = release.canary_steps ?? [];
  const next = steps.find((step) => step > weight);
  const modes = { ingress_weight: "Ingress 精准权重", replica_ratio: "副本比例降级" };
  const button = "rounded-lg border px-3 py-2 text-sm font-semibold disabled:opacity-50";

  async function execute(action: Action) {
    setBusy(true);
    try {
      const record = action === "abort"
        ? await abortCanary(release.id, reason.trim(), actorHeaders())
        : await promoteCanary(release.id, action === "full" ? { full: true } : {}, actorHeaders());
      await onUpdate(record);
      toast("success", action === "abort" ? "灰度已中止并回滚" : `灰度已推进至 ${record.canary_weight ?? 0}%`);
    } catch (error) {
      toast("error", error instanceof Error ? error.message : "灰度操作失败");
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="kd-surface space-y-4 rounded-2xl border border-sky-500/50 p-5">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="mr-auto text-lg font-semibold">Canary 渐进灰度控制</h2>
        {release.canary_mode && <span className="kd-tone-info kd-tinted rounded-full px-3 py-1 text-xs">{modes[release.canary_mode]}</span>}
        <StatusBadge status={stateLabels[state] ?? state} weight={weight} />
      </div>
      {!!steps.length && (
        <ol aria-label="灰度阶段" className="flex flex-wrap gap-2">
          {steps.map((step) => (
            <li key={step} aria-current={step === weight ? "step" : undefined}
              className={`flex-1 rounded-lg border px-2 py-2 text-center text-sm ${step === weight ? "kd-tone-info kd-tinted border-current font-bold" : "border-slate-700"}`}>
              {step}%
            </li>
          ))}
        </ol>
      )}
      <dl className="grid gap-3 text-sm sm:grid-cols-2">
        <div><dt className="text-slate-400">稳定版镜像</dt><dd className="break-all font-mono">{release.stable_image || release.previous_image || "—"}</dd></div>
        <div><dt className="text-slate-400">灰度版镜像</dt><dd className="break-all font-mono">{release.canary_image || release.image || "—"}</dd></div>
        {release.canary_preview_service && <div><dt className="text-slate-400">集群内预览服务</dt><dd className="break-all font-mono">{release.canary_preview_service}</dd></div>}
        {release.canary_state && <div><dt className="text-slate-400">自动回滚</dt><dd>{release.auto_rollback === false ? "已关闭" : "已开启"}</dd></div>}
      </dl>
      {state === "waiting_promote" && (
        <div className="flex flex-wrap gap-2" aria-busy={busy}>
          <button disabled={busy} onClick={() => void execute("next")} className={`${button} kd-tone-info kd-tinted`}>推进至下一档{next !== undefined && `（${next}%）`}</button>
          <button disabled={busy} onClick={() => setConfirmation("full")} className={button}>一键全量（100%）</button>
          <button disabled={busy} onClick={() => { setReason(""); setConfirmation("abort"); }} className={`${button} kd-tone-error kd-tinted`}>中止并回滚</button>
        </div>
      )}
      {confirmation && (
        <ConfirmDialog
          title={confirmation === "full" ? "全量发布" : "中止并回滚"}
          target={`${release.app_code} / ${release.environment} / #${release.id}`}
          warning={confirmation === "full" ? "将灰度镜像部署为稳定版并切换全部流量。" : "将清理灰度实例并恢复稳定版流量。"}
          onDecision={(accepted) => {
            setConfirmation(null);
            if (accepted) void execute(confirmation);
          }}
        >
          {confirmation === "abort" && (
            <label className="mt-4 block text-sm">
              中止原因（选填）
              <textarea value={reason} onChange={(event) => setReason(event.target.value)}
                className="mt-1 w-full rounded-lg border bg-transparent p-2" />
            </label>
          )}
        </ConfirmDialog>
      )}
      {(release.diagnostic_summary || release.canary_logs) && (
        <div className="kd-tone-warning kd-tinted space-y-3 rounded-xl border p-4">
          <h3 className="font-semibold">灰度诊断</h3>
          {release.diagnostic_summary && <p className="whitespace-pre-wrap break-words text-sm">{release.diagnostic_summary}</p>}
          {release.canary_logs && (
            <div className="rounded-xl bg-[#070b14] p-3">
              <LogViewer lines={release.canary_logs.trimEnd().split(/\r?\n/)} filename={`canary-${release.id}.log`} />
            </div>
          )}
        </div>
      )}
    </section>
  );
}
