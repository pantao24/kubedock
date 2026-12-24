"use client";

import { useState } from "react";
import { ArrowRight, Check, FastForward, RotateCcw, Split } from "lucide-react";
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

export default function CanaryControls({
  release,
  onUpdate,
}: {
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

  async function execute(action: Action) {
    setBusy(true);
    try {
      const record =
        action === "abort"
          ? await abortCanary(release.id, reason.trim(), actorHeaders())
          : await promoteCanary(release.id, action === "full" ? { full: true } : {}, actorHeaders());
      await onUpdate(record);
      toast(
        "success",
        action === "abort" ? "灰度已中止并回滚" : `灰度已推进至 ${record.canary_weight ?? 0}%`,
      );
    } catch (error) {
      toast("error", error instanceof Error ? error.message : "灰度操作失败");
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="kd-surface space-y-5 rounded-xl border-sky-500/35 p-5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <div className="flex h-7 w-7 items-center justify-center rounded-lg bg-sky-500/15 text-sky-400">
            <Split className="h-4 w-4" aria-hidden="true" />
          </div>
          <div>
            <h2 className="text-sm font-semibold tracking-tight text-white">Canary 渐进灰度控制</h2>
            <p className="text-[11px] text-slate-400">按预设流量阶梯安全推进，异常时可秒级止血回滚</p>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {release.canary_mode && (
            <span className="rounded-md border border-sky-500/25 bg-sky-500/10 px-2.5 py-0.5 text-[11px] font-medium text-sky-300">
              {modes[release.canary_mode]}
            </span>
          )}
          <StatusBadge status={stateLabels[state] ?? state} weight={weight} />
        </div>
      </div>

      {/* Connected Canary Step Progress Bar */}
      {!!steps.length && (
        <ol aria-label="灰度阶段" className="grid gap-2" style={{ gridTemplateColumns: `repeat(${steps.length}, minmax(0, 1fr))` }}>
          {steps.map((step) => {
            const passed = step < weight || state === "succeeded";
            const current = step === weight && state !== "succeeded";
            return (
              <li
                key={step}
                aria-current={current ? "step" : undefined}
                className={`relative rounded-xl border px-3 py-2.5 text-center transition ${
                  current
                    ? "border-sky-500/60 bg-sky-500/15 text-sky-300"
                    : passed
                    ? "border-emerald-500/35 bg-emerald-500/10 text-emerald-300"
                    : "border-slate-800 bg-slate-900/50 text-slate-400"
                }`}
              >
                <div className="kd-num flex items-center justify-center gap-1 font-mono text-sm font-semibold">
                  {passed && <Check className="h-3.5 w-3.5" aria-hidden="true" />}
                  <span>{step}%</span>
                </div>
                <div className="mt-1 h-1 w-full overflow-hidden rounded-full bg-slate-800">
                  <div
                    className={`h-full rounded-full ${
                      current ? "bg-sky-500" : passed ? "bg-emerald-500" : "bg-transparent"
                    }`}
                    style={{ width: passed || current ? "100%" : "0%" }}
                  />
                </div>
              </li>
            );
          })}
        </ol>
      )}

      {/* Metadata Grid */}
      <dl className="grid gap-3 rounded-xl border border-slate-800 bg-slate-900/50 p-3.5 text-xs sm:grid-cols-2">
        <div>
          <dt className="text-[11px] font-medium text-slate-400">稳定版镜像</dt>
          <dd className="mt-0.5 break-all font-mono text-slate-200">
            {release.stable_image || release.previous_image || "—"}
          </dd>
        </div>
        <div>
          <dt className="text-[11px] font-medium text-slate-400">灰度版镜像</dt>
          <dd className="mt-0.5 break-all font-mono font-medium text-emerald-300">
            {release.canary_image || release.image || "—"}
          </dd>
        </div>
        {release.canary_preview_service && (
          <div>
            <dt className="text-[11px] font-medium text-slate-400">集群内预览服务</dt>
            <dd className="mt-0.5 break-all font-mono text-sky-300">{release.canary_preview_service}</dd>
          </div>
        )}
        {release.canary_state && (
          <div>
            <dt className="text-[11px] font-medium text-slate-400">异常自动回滚</dt>
            <dd className="mt-0.5 font-medium text-slate-200">
              {release.auto_rollback === false ? "已关闭" : "已开启"}
            </dd>
          </div>
        )}
      </dl>

      {/* Action Buttons */}
      {state === "waiting_promote" && (
        <div className="flex flex-wrap items-center gap-2" aria-busy={busy}>
          <button
            type="button"
            disabled={busy}
            onClick={() => void execute("next")}
            className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-sky-500 px-3.5 text-xs font-medium text-white transition active:scale-[0.985] hover:bg-sky-400 disabled:opacity-50"
          >
            <ArrowRight className="h-3.5 w-3.5" aria-hidden="true" />
            推进至下一档{next !== undefined && `（${next}%）`}
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => setConfirmation("full")}
            className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900/60 px-3.5 text-xs font-medium text-slate-200 transition hover:border-slate-600 hover:bg-slate-800 hover:text-white disabled:opacity-50"
          >
            <FastForward className="h-3.5 w-3.5" aria-hidden="true" />
            一键全量（100%）
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => {
              setReason("");
              setConfirmation("abort");
            }}
            className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-rose-500/35 bg-rose-500/10 px-3.5 text-xs font-medium text-rose-300 transition hover:bg-rose-500/20 disabled:opacity-50"
          >
            <RotateCcw className="h-3.5 w-3.5" aria-hidden="true" />
            中止并回滚
          </button>
        </div>
      )}

      {confirmation && (
        <ConfirmDialog
          title={confirmation === "full" ? "全量发布" : "中止并回滚"}
          target={`${release.app_code} / ${release.environment} / #${release.id}`}
          warning={
            confirmation === "full"
              ? "将灰度镜像部署为稳定版并切换全部流量。"
              : "将清理灰度实例并恢复稳定版流量。"
          }
          onDecision={(accepted) => {
            setConfirmation(null);
            if (accepted) void execute(confirmation);
          }}
        >
          {confirmation === "abort" && (
            <label className="mt-4 block text-xs text-slate-300">
              中止原因（选填）
              <textarea
                value={reason}
                onChange={(event) => setReason(event.target.value)}
                rows={3}
                className="mt-1.5 w-full rounded-lg border border-slate-700 bg-slate-900 p-2.5 text-xs text-white outline-none focus:border-sky-500 focus:ring-2 focus:ring-sky-500/20"
              />
            </label>
          )}
        </ConfirmDialog>
      )}

      {(release.diagnostic_summary || release.canary_logs) && (
        <div className="space-y-3 rounded-xl border border-amber-500/30 bg-amber-500/10 p-4">
          <h3 className="text-xs font-semibold text-amber-300">灰度诊断与日志</h3>
          {release.diagnostic_summary && (
            <p className="text-xs leading-relaxed whitespace-pre-wrap break-words text-slate-200">
              {release.diagnostic_summary}
            </p>
          )}
          {release.canary_logs && (
            <LogViewer
              lines={release.canary_logs.trimEnd().split(/\r?\n/)}
              filename={`canary-${release.id}.log`}
            />
          )}
        </div>
      )}
    </section>
  );
}
