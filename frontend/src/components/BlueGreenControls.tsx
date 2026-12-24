"use client";

import { useState } from "react";
import {
  ArrowLeftRight,
  Check,
  CheckCircle2,
  Copy,
  GitBranch,
  RotateCcw,
  Sparkles,
  Trash2,
} from "lucide-react";
import { ConfirmDialog } from "@/components/ui/ConfirmDialog";
import StatusBadge from "@/components/ui/StatusBadge";
import { useToast } from "@/components/ui/ToastProvider";
import { useGovernance } from "@/components/UserContext";
import { controlBlueGreen } from "@/lib/api";
import type { ReleaseRecord } from "@/lib/types";

type BlueGreenAction = "cutover" | "rollback" | "cleanup";

const STAGES = [
  { key: "deploying_preview", label: "1. 部署预览色" },
  { key: "waiting_cutover", label: "2. 预览验货" },
  { key: "cutover_done", label: "3. 切流观察期" },
  { key: "cleaned_up", label: "4. 清理旧色收尾" },
] as const;

function stageIndex(state: string): number {
  switch (state) {
    case "deploying_preview":
      return 0;
    case "waiting_cutover":
      return 1;
    case "cutover_done":
      return 2;
    case "cleaned_up":
    case "succeeded":
      return 3;
    default:
      return -1;
  }
}

function colorBadgeMeta(color?: string) {
  const normalized = (color || "").toLowerCase();
  if (normalized === "green") {
    return {
      label: "Green (绿)",
      dot: "bg-emerald-500",
      pill: "border-emerald-500/30 bg-emerald-500/10 text-emerald-300",
    };
  }
  return {
    label: "Blue (蓝)",
    dot: "bg-blue-500",
    pill: "border-sky-500/30 bg-sky-500/10 text-sky-300",
  };
}

export default function BlueGreenControls({
  release,
  onUpdate,
  compact = false,
}: {
  release: ReleaseRecord;
  onUpdate: (record: ReleaseRecord) => Promise<void>;
  compact?: boolean;
}) {
  const { actorHeaders } = useGovernance();
  const toast = useToast();
  const [confirmation, setConfirmation] = useState<BlueGreenAction | null>(null);
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [copiedSvc, setCopiedSvc] = useState(false);

  const state = release.bluegreen_state || release.status;
  const activeIdx = stageIndex(state);
  const rolledBack = state === "rolled_back";

  const activeColor = release.active_color || "blue";
  const previewColor =
    release.preview_color || (activeColor === "blue" ? "green" : "blue");
  const activeColorMeta = colorBadgeMeta(activeColor);
  const previewColorMeta = colorBadgeMeta(previewColor);

  const liveImage =
    state === "cutover_done" || state === "cleaned_up"
      ? release.preview_image || release.image
      : release.stable_image || release.previous_image || "—";
  const candidateImage = release.preview_image || release.image || "—";
  const oldColorDuringObservation =
    release.previous_color || (activeColor === "blue" ? "green" : "blue");
  const oldColorMeta = colorBadgeMeta(oldColorDuringObservation);

  async function execute(action: BlueGreenAction) {
    setBusy(true);
    try {
      const record = await controlBlueGreen(
        release.id,
        action,
        reason,
        actorHeaders(),
      );
      await onUpdate(record);
      const messageMap: Record<BlueGreenAction, string> = {
        cutover: `蓝绿主流量已毫秒切至 ${record.active_color || previewColor}，进入观察期`,
        rollback: `已安全回滚，主流量恢复至 ${record.active_color || "旧色"}`,
        cleanup: "旧色副本已缩容至 0，蓝绿发布收尾完成",
      };
      toast("success", messageMap[action]);
    } catch (error) {
      toast(
        "error",
        error instanceof Error ? error.message : "蓝绿发布操作失败",
      );
    } finally {
      setBusy(false);
    }
  }

  const confirmConfig: Record<
    BlueGreenAction,
    { title: string; warning: string; reasonLabel: string }
  > = {
    cutover: {
      title: "毫秒全量切流",
      warning: `主 Service Selector 将立刻切换至 ${previewColor} 版本承载 100% 生产流量；旧色 ${activeColor} 副本将保留在观察期，异常时可秒级切回。`,
      reasonLabel: "切流说明（选填）",
    },
    rollback: {
      title:
        state === "cutover_done" ? "观察期秒级切回旧色" : "放弃预览并回滚",
      warning:
        state === "cutover_done"
          ? `主 Service 流量将立即切回旧色 ${oldColorDuringObservation}，同时缩容新色 ${activeColor} 副本至 0。`
          : `将放弃尚未切流的预览版本（${previewColor}）并将其缩容至 0，主流量继续稳定运行在 ${activeColor}。`,
      reasonLabel: "回滚原因（选填）",
    },
    cleanup: {
      title: "确认收尾（缩容旧色至 0）",
      warning: `观察期验证通过后将缩容旧色 ${oldColorDuringObservation} Deployment 至 0 副本并清理预览 Service，操作不可逆。`,
      reasonLabel: "收尾备注（选填）",
    },
  };

  return (
    <section
      className={`kd-surface space-y-4 rounded-xl border-sky-500/35 ${
        compact ? "p-4" : "p-5"
      }`}
    >
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2.5">
          <div className="flex h-7 w-7 items-center justify-center rounded-lg bg-sky-500/15 text-sky-400">
            <ArrowLeftRight className="h-4 w-4" aria-hidden="true" />
          </div>
          <div>
            <h2 className="text-sm font-semibold tracking-tight text-white">
              Blue-Green 蓝绿发布控制
            </h2>
            <p className="text-[11px] text-slate-400">
              独立预览集群先验货、Service 毫秒全量切流、观察期秒级回切与一键收尾
            </p>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <span
            className={`inline-flex items-center gap-1.5 rounded-md border px-2 py-0.5 font-mono text-[11px] font-medium ${activeColorMeta.pill}`}
          >
            <span
              className={`h-1.5 w-1.5 rounded-full ${activeColorMeta.dot}`}
              aria-hidden="true"
            />
            当前主流量：{activeColorMeta.label}
          </span>
          <StatusBadge status={state} />
        </div>
      </div>

      {/* 4-Stage Blue-Green State Machine Progress Bar */}
      <ol
        aria-label="蓝绿发布阶段"
        className="grid grid-cols-2 gap-2 sm:grid-cols-4"
      >
        {STAGES.map((stage, idx) => {
          const passed =
            !rolledBack &&
            activeIdx >= 0 &&
            (idx < activeIdx || state === "cleaned_up" || state === "succeeded");
          const current =
            !rolledBack &&
            idx === activeIdx &&
            state !== "cleaned_up" &&
            state !== "succeeded";
          return (
            <li
              key={stage.key}
              aria-current={current ? "step" : undefined}
              className={`rounded-xl border px-3 py-2.5 transition ${
                rolledBack
                  ? "border-slate-800 bg-slate-900/40 text-slate-500"
                  : current
                  ? "border-sky-500/50 bg-sky-500/15 text-sky-300"
                  : passed
                  ? "border-emerald-500/35 bg-emerald-500/10 text-emerald-300"
                  : "border-slate-800 bg-slate-900/50 text-slate-400"
              }`}
            >
              <div className="flex items-center gap-1.5 text-xs font-medium">
                {passed ? (
                  <Check className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                ) : (
                  <span
                    className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                      current ? "animate-pulse bg-sky-400" : "bg-slate-600"
                    }`}
                    aria-hidden="true"
                  />
                )}
                <span className="truncate">{stage.label}</span>
              </div>
              <div className="mt-2 h-1 w-full overflow-hidden rounded-full bg-slate-800">
                <div
                  className={`h-full rounded-full transition-all ${
                    rolledBack
                      ? "bg-transparent"
                      : current
                      ? "bg-sky-500"
                      : passed
                      ? "bg-emerald-500"
                      : "bg-transparent"
                  }`}
                  style={{ width: passed || current ? "100%" : "0%" }}
                />
              </div>
            </li>
          );
        })}
      </ol>

      {/* Active Color vs Preview Color Comparison */}
      <div className="grid gap-3 sm:grid-cols-2">
        <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-3.5 text-xs">
          <div className="flex items-center justify-between gap-2">
            <span className="text-[11px] font-medium text-slate-400">
              {state === "cutover_done" || state === "cleaned_up"
                ? "当前线上新色（100% 流量）"
                : "当前线上稳定色（100% 流量）"}
            </span>
            <span
              className={`inline-flex items-center gap-1 rounded border px-1.5 py-0.5 font-mono text-[10px] font-medium ${activeColorMeta.pill}`}
            >
              <span
                className={`h-1.5 w-1.5 rounded-full ${activeColorMeta.dot}`}
                aria-hidden="true"
              />
              {activeColor}
            </span>
          </div>
          <div className="mt-1.5 break-all font-mono text-slate-200">
            {liveImage}
          </div>
          {state === "cutover_done" && (
            <div className="mt-2 flex items-center gap-1.5 text-[11px] text-amber-300">
              <Sparkles className="h-3 w-3 shrink-0" aria-hidden="true" />
              <span>
                旧色 <span className="font-mono">{oldColorMeta.label}</span>{" "}
                热备待命，支持秒级回切
              </span>
            </div>
          )}
        </div>

        <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-3.5 text-xs">
          <div className="flex items-center justify-between gap-2">
            <span className="text-[11px] font-medium text-slate-400">
              {state === "cutover_done"
                ? "保留旧色（观察期热备）"
                : state === "cleaned_up"
                ? "已收尾旧色（0 副本）"
                : "预览新色（独立验货）"}
            </span>
            <span
              className={`inline-flex items-center gap-1 rounded border px-1.5 py-0.5 font-mono text-[10px] font-medium ${
                state === "cutover_done" || state === "cleaned_up"
                  ? oldColorMeta.pill
                  : previewColorMeta.pill
              }`}
            >
              <span
                className={`h-1.5 w-1.5 rounded-full ${
                  state === "cutover_done" || state === "cleaned_up"
                    ? oldColorMeta.dot
                    : previewColorMeta.dot
                }`}
                aria-hidden="true"
              />
              {state === "cutover_done" || state === "cleaned_up"
                ? oldColorDuringObservation
                : previewColor}
            </span>
          </div>
          <div className="mt-1.5 break-all font-mono font-medium text-emerald-300">
            {state === "cutover_done" || state === "cleaned_up"
              ? release.stable_image || release.previous_image || "—"
              : candidateImage}
          </div>
          {release.preview_service && state !== "cleaned_up" && !rolledBack && (
            <div className="mt-2 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-sky-500/25 bg-sky-500/10 px-2.5 py-1.5">
              <div className="min-w-0">
                <span className="text-[10px] text-slate-400">预览验货 Service：</span>
                <span className="break-all font-mono text-[11px] text-sky-300">
                  {release.preview_service}
                </span>
              </div>
              <button
                type="button"
                onClick={async () => {
                  await navigator.clipboard.writeText(release.preview_service || "");
                  setCopiedSvc(true);
                  setTimeout(() => setCopiedSvc(false), 1600);
                }}
                className="inline-flex shrink-0 items-center gap-1 rounded border border-sky-500/30 px-1.5 py-0.5 text-[10px] text-sky-300 hover:bg-sky-500/20"
              >
                {copiedSvc ? (
                  <Check className="h-3 w-3 text-emerald-400" />
                ) : (
                  <Copy className="h-3 w-3" />
                )}
                {copiedSvc ? "已复制" : "复制"}
              </button>
            </div>
          )}
        </div>
      </div>

      {/* Action Buttons by State */}
      {state === "waiting_cutover" && (
        <div className="flex flex-wrap items-center gap-2" aria-busy={busy}>
          <button
            type="button"
            disabled={busy}
            onClick={() => {
              setReason("");
              setConfirmation("cutover");
            }}
            className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-sky-500 px-3.5 text-xs font-medium text-white transition active:scale-[0.985] hover:bg-sky-400 disabled:opacity-50"
          >
            <ArrowLeftRight className="h-3.5 w-3.5" aria-hidden="true" />
            毫秒全量切流
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => {
              setReason("");
              setConfirmation("rollback");
            }}
            className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-rose-500/35 bg-rose-500/10 px-3.5 text-xs font-medium text-rose-300 transition hover:bg-rose-500/20 disabled:opacity-50"
          >
            <RotateCcw className="h-3.5 w-3.5" aria-hidden="true" />
            放弃预览回滚
          </button>
        </div>
      )}

      {state === "cutover_done" && (
        <div className="flex flex-wrap items-center gap-2" aria-busy={busy}>
          <button
            type="button"
            disabled={busy}
            onClick={() => {
              setReason("");
              setConfirmation("cleanup");
            }}
            className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-emerald-500 px-3.5 text-xs font-semibold text-slate-950 transition active:scale-[0.985] hover:bg-emerald-400 disabled:opacity-50"
          >
            <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
            确认收尾（缩容旧色至 0）
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => {
              setReason("");
              setConfirmation("rollback");
            }}
            className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3.5 text-xs font-medium text-amber-300 transition hover:bg-amber-500/20 disabled:opacity-50"
          >
            <RotateCcw className="h-3.5 w-3.5" aria-hidden="true" />
            观察期秒级切回旧色
          </button>
        </div>
      )}

      {state === "cleaned_up" && (
        <div className="flex items-center gap-2 rounded-lg border border-emerald-500/25 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-300">
          <CheckCircle2 className="h-4 w-4 shrink-0" aria-hidden="true" />
          <span>
            蓝绿发布已完成收尾，旧色副本已缩容至 0，当前线上稳定运行在{" "}
            <span className="font-mono font-semibold">{activeColor}</span>。
          </span>
        </div>
      )}

      {release.diagnostic_summary && (
        <div className="rounded-xl border border-slate-800 bg-slate-900/50 px-3.5 py-2.5 text-xs leading-relaxed text-slate-300">
          <div className="mb-1 flex items-center gap-1.5 text-[11px] font-semibold text-slate-400">
            <GitBranch className="h-3 w-3 text-sky-400" aria-hidden="true" />
            蓝绿状态摘要
            {release.bluegreen_actor && (
              <span className="ml-auto font-mono text-[10px] text-slate-500">
                最近操作人：{release.bluegreen_actor}
              </span>
            )}
          </div>
          <p className="whitespace-pre-wrap break-words">{release.diagnostic_summary}</p>
        </div>
      )}

      {confirmation && (
        <ConfirmDialog
          title={confirmConfig[confirmation].title}
          target={`${release.app_code} / ${release.environment} / Release #${release.id}`}
          warning={confirmConfig[confirmation].warning}
          onDecision={(accepted) => {
            const pending = confirmation;
            setConfirmation(null);
            if (accepted) void execute(pending);
          }}
        >
          <label className="mt-4 block text-xs text-slate-300">
            {confirmConfig[confirmation].reasonLabel}
            <textarea
              value={reason}
              onChange={(event) => setReason(event.target.value)}
              rows={3}
              placeholder="例如：预览接口冒烟回归通过 / 观测 15 分钟 P99 与错误率正常"
              className="mt-1.5 w-full rounded-lg border border-slate-700 bg-slate-900 p-2.5 text-xs text-white outline-none focus:border-sky-500 focus:ring-2 focus:ring-sky-500/20"
            />
          </label>
        </ConfirmDialog>
      )}
    </section>
  );
}
