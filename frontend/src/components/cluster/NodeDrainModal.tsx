"use client";

import React, { useEffect, useState } from "react";
import {
  AlertCircle,
  AlertTriangle,
  CheckCircle2,
  FlaskConical,
  ShieldAlert,
  SkipForward,
  Trash2,
} from "lucide-react";
import Modal from "@/components/ui/Modal";
import { useToast } from "@/components/ui/ToastProvider";
import { drainClusterNode } from "@/lib/api";
import type { ClusterNodeInfo, NodeDrainResult } from "@/lib/types";

interface Props {
  clusterId: string;
  node: ClusterNodeInfo | null;
  onClose: () => void;
  onDrained: (result: NodeDrainResult) => Promise<void>;
}

export default function NodeDrainModal({
  clusterId,
  node,
  onClose,
  onDrained,
}: Props) {
  const toast = useToast();
  const [ignoreDaemonSets, setIgnoreDaemonSets] = useState(true);
  const [deleteEmptyDirData, setDeleteEmptyDirData] = useState(false);
  const [gracePeriod, setGracePeriod] = useState("30");
  const [busyMode, setBusyMode] = useState<"dry_run" | "execute" | null>(null);
  const [result, setResult] = useState<NodeDrainResult | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!node) return;
    setIgnoreDaemonSets(true);
    setDeleteEmptyDirData(false);
    setGracePeriod("30");
    setBusyMode(null);
    setResult(null);
    setError("");
  }, [node]);

  if (!node) return null;

  const parsedGrace = () => {
    const trimmed = gracePeriod.trim();
    if (!trimmed) return undefined;
    const num = Number(trimmed);
    return Number.isFinite(num) && num >= 0 ? Math.floor(num) : 30;
  };

  const runDrain = async (dryRun: boolean) => {
    setBusyMode(dryRun ? "dry_run" : "execute");
    setError("");
    try {
      const res = await drainClusterNode(clusterId, node.name, {
        ignore_daemonsets: ignoreDaemonSets,
        delete_empty_dir_data: deleteEmptyDirData,
        grace_period_seconds: parsedGrace(),
        dry_run: dryRun,
      });
      setResult(res);
      if (dryRun) {
        toast(
          "info",
          `预检完成：预计驱逐 ${res.evicted_pods.length} 个 Pod，跳过 ${res.skipped_pods.length} 个 Pod`,
        );
      } else {
        toast(
          res.errors.length > 0 ? "info" : "success",
          `节点 ${node.name} 驱逐执行完毕：已驱逐 ${res.evicted_pods.length} 个 Pod，跳过 ${res.skipped_pods.length} 个`,
        );
        await onDrained(res);
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : "节点驱逐请求失败";
      setError(msg);
      toast("error", msg);
    } finally {
      setBusyMode(null);
    }
  };

  const busy = busyMode !== null;

  return (
    <Modal
      title={`安全驱逐节点 (Drain) · ${node.name}`}
      description="自动先将节点标记为不可调度（Cordon），再通过 policy/v1 Eviction API 尊重 PDB 安全驱逐业务 Pod。"
      icon={<ShieldAlert className="h-4 w-4 text-amber-400" />}
      size="xl"
      busy={busy}
      onClose={onClose}
    >
      <div className="flex min-h-0 flex-col overflow-auto">
        <div className="space-y-4 p-5 text-xs">
          {/* Node Snapshot */}
          <div className="grid grid-cols-2 gap-3 rounded-xl border border-slate-800 bg-slate-900/50 p-3.5 sm:grid-cols-4">
            <div>
              <div className="text-[10px] text-slate-500">节点名称</div>
              <div className="mt-0.5 truncate font-mono font-semibold text-white">
                {node.name}
              </div>
            </div>
            <div>
              <div className="text-[10px] text-slate-500">当前状态</div>
              <div className="mt-0.5 font-medium text-slate-200">
                {node.status}
                {node.unschedulable ? " · 已禁止调度" : " · 可调度"}
              </div>
            </div>
            <div>
              <div className="text-[10px] text-slate-500">运行中 Pods</div>
              <div className="mt-0.5 font-mono text-slate-200">
                {node.pod_count} / {node.pod_capacity || "—"}
              </div>
            </div>
            <div>
              <div className="text-[10px] text-slate-500">污点数量 (Taints)</div>
              <div className="mt-0.5 font-mono text-slate-200">
                {node.taints?.length || 0}
              </div>
            </div>
          </div>

          {/* Drain Options */}
          <div className="space-y-3 rounded-xl border border-slate-800 bg-slate-900/50 p-4">
            <div className="text-[11px] font-semibold uppercase tracking-wider text-slate-400">
              驱逐参数配置
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="flex cursor-pointer items-start gap-2.5 rounded-lg border border-slate-800 bg-slate-950/60 p-3">
                <input
                  type="checkbox"
                  checked={ignoreDaemonSets}
                  disabled={busy}
                  onChange={(e) => {
                    setIgnoreDaemonSets(e.target.checked);
                    setResult(null);
                  }}
                  className="mt-0.5 accent-sky-500"
                />
                <div>
                  <div className="font-medium text-slate-200">忽略 DaemonSet</div>
                  <div className="mt-0.5 text-[11px] text-slate-400">
                    跳过由 DaemonSet 托管的系统守护 Pod（强烈建议勾选）
                  </div>
                </div>
              </label>

              <label className="flex cursor-pointer items-start gap-2.5 rounded-lg border border-slate-800 bg-slate-950/60 p-3">
                <input
                  type="checkbox"
                  checked={deleteEmptyDirData}
                  disabled={busy}
                  onChange={(e) => {
                    setDeleteEmptyDirData(e.target.checked);
                    setResult(null);
                  }}
                  className="mt-0.5 accent-amber-500"
                />
                <div>
                  <div className="font-medium text-slate-200">
                    允许驱逐 emptyDir 卷 Pod
                  </div>
                  <div className="mt-0.5 text-[11px] text-slate-400">
                    节点驱逐后 emptyDir 中的本地临时数据将被清空
                  </div>
                </div>
              </label>
            </div>

            <div className="flex flex-wrap items-center gap-3">
              <label className="text-xs text-slate-300" htmlFor="drain-grace-input">
                宽限终止秒数（Grace Period）：
              </label>
              <div className="flex items-center gap-1.5">
                <input
                  id="drain-grace-input"
                  type="number"
                  min={0}
                  max={600}
                  value={gracePeriod}
                  disabled={busy}
                  onChange={(e) => {
                    setGracePeriod(e.target.value);
                    setResult(null);
                  }}
                  className="w-24 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-xs text-white"
                />
                <span className="text-slate-400">秒</span>
              </div>
              <span className="text-[11px] text-slate-500">
                建议先执行 Dry-Run 预检核对待驱逐与跳过 Pod 清单，再正式执行驱逐。
              </span>
            </div>
          </div>

          {error && (
            <div
              role="alert"
              className="flex items-start gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-3.5 py-2.5 text-rose-200"
            >
              <AlertCircle className="mt-0.5 h-4 w-4 shrink-0 text-rose-400" />
              <span>{error}</span>
            </div>
          )}

          {/* Dry-Run Preview or Execution Receipt */}
          {result && (
            <div
              className={`space-y-3 rounded-xl border p-4 ${
                result.dry_run
                  ? "border-sky-500/30 bg-sky-500/10"
                  : result.errors.length > 0
                  ? "border-amber-500/30 bg-amber-500/10"
                  : "border-emerald-500/30 bg-emerald-500/10"
              }`}
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2 font-semibold text-white">
                  {result.dry_run ? (
                    <FlaskConical className="h-4 w-4 text-sky-400" />
                  ) : result.errors.length > 0 ? (
                    <AlertTriangle className="h-4 w-4 text-amber-400" />
                  ) : (
                    <CheckCircle2 className="h-4 w-4 text-emerald-400" />
                  )}
                  <span>
                    {result.dry_run
                      ? "Dry-Run 预检结果（未修改集群状态）"
                      : "节点安全驱逐执行回执"}
                  </span>
                </div>
                <div className="flex flex-wrap items-center gap-1.5 font-mono text-[11px]">
                  {!result.dry_run && (
                    <span className="rounded-full border border-emerald-500/35 bg-emerald-500/15 px-2 py-0.5 text-emerald-300">
                      Cordon: {result.cordoned ? "已锁定" : "未锁定"}
                    </span>
                  )}
                  <span className="rounded-full border border-sky-500/35 bg-sky-500/15 px-2 py-0.5 text-sky-300">
                    {result.dry_run ? "将驱逐" : "已驱逐"} {result.evicted_pods.length}
                  </span>
                  <span className="rounded-full border border-slate-700 bg-slate-900 px-2 py-0.5 text-slate-300">
                    跳过 {result.skipped_pods.length}
                  </span>
                  {result.errors.length > 0 && (
                    <span className="rounded-full border border-rose-500/35 bg-rose-500/15 px-2 py-0.5 text-rose-300">
                      告警/失败 {result.errors.length}
                    </span>
                  )}
                </div>
              </div>

              {result.errors.length > 0 && (
                <div className="space-y-1 rounded-lg border border-rose-500/35 bg-rose-500/10 p-3 text-rose-200">
                  <div className="font-semibold text-rose-300">阻断或失败明细</div>
                  <ul className="list-disc space-y-1 pl-4 font-mono text-[11px]">
                    {result.errors.map((item, idx) => (
                      <li key={idx}>{item}</li>
                    ))}
                  </ul>
                </div>
              )}

              <div className="grid gap-3 md:grid-cols-2">
                <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-3">
                  <div className="mb-2 flex items-center gap-1.5 font-semibold text-slate-200">
                    <Trash2 className="h-3.5 w-3.5 text-amber-400" />
                    {result.dry_run ? "将驱逐 Pod 清单" : "已驱逐 Pod 清单"} (
                    <span className="font-mono">{result.evicted_pods.length}</span>)
                  </div>
                  {result.evicted_pods.length === 0 ? (
                    <p className="text-[11px] text-slate-500">无待驱逐业务 Pod。</p>
                  ) : (
                    <ul className="max-h-44 space-y-1.5 overflow-y-auto pr-1">
                      {result.evicted_pods.map((p) => (
                        <li
                          key={`${p.namespace}/${p.name}`}
                          className="flex items-center justify-between gap-2 rounded border border-slate-800/80 bg-slate-900/60 px-2 py-1 font-mono text-[11px]"
                        >
                          <span className="truncate text-slate-200">
                            {p.namespace}/{p.name}
                          </span>
                          {p.owner_kind && (
                            <span className="shrink-0 rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-400">
                              {p.owner_kind}
                            </span>
                          )}
                        </li>
                      ))}
                    </ul>
                  )}
                </div>

                <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-3">
                  <div className="mb-2 flex items-center gap-1.5 font-semibold text-slate-200">
                    <SkipForward className="h-3.5 w-3.5 text-slate-400" />
                    跳过 Pod 清单 (
                    <span className="font-mono">{result.skipped_pods.length}</span>)
                  </div>
                  {result.skipped_pods.length === 0 ? (
                    <p className="text-[11px] text-slate-500">无跳过 Pod。</p>
                  ) : (
                    <ul className="max-h-44 space-y-1.5 overflow-y-auto pr-1">
                      {result.skipped_pods.map((p) => (
                        <li
                          key={`${p.namespace}/${p.name}`}
                          className="rounded border border-slate-800/80 bg-slate-900/60 px-2 py-1 text-[11px]"
                        >
                          <div className="flex items-center justify-between gap-2 font-mono">
                            <span className="truncate text-slate-300">
                              {p.namespace}/{p.name}
                            </span>
                            {p.owner_kind && (
                              <span className="shrink-0 rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-400">
                                {p.owner_kind}
                              </span>
                            )}
                          </div>
                          {p.reason && (
                            <div className="mt-0.5 text-[10px] text-slate-500">
                              原因：{p.reason}
                            </div>
                          )}
                        </li>
                      ))}
                    </ul>
                  )}
                </div>
              </div>
            </div>
          )}
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-slate-800 px-5 py-3">
          <button
            type="button"
            disabled={busy}
            onClick={() => void runDrain(true)}
            className="inline-flex items-center gap-1.5 rounded-lg border border-sky-500/40 bg-sky-500/10 px-3.5 py-1.5 text-xs font-medium text-sky-300 transition hover:bg-sky-500/20 disabled:opacity-50"
          >
            <FlaskConical className="h-3.5 w-3.5" />
            {busyMode === "dry_run" ? "正在 Dry-Run 预检..." : "Dry-Run 预检"}
          </button>

          <div className="flex items-center gap-2">
            <button
              type="button"
              disabled={busy}
              onClick={onClose}
              className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300 hover:bg-slate-800"
            >
              {result && !result.dry_run ? "关闭" : "取消"}
            </button>
            <button
              type="button"
              disabled={busy || !result || !result.dry_run}
              onClick={() => void runDrain(false)}
              title={!result?.dry_run ? "请先点击左侧「Dry-Run 预检」核对驱逐清单" : undefined}
              className="inline-flex items-center gap-1.5 rounded-lg bg-rose-600 px-4 py-1.5 text-xs font-semibold text-white transition hover:bg-rose-500 disabled:opacity-50"
            >
              <ShieldAlert className="h-3.5 w-3.5" />
              {busyMode === "execute" ? "正在安全驱逐..." : "确认正式驱逐"}
            </button>
          </div>
        </div>
      </div>
    </Modal>
  );
}
