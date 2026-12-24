import type { TabId, WorkloadSubTab } from "./tabs";
import { formatBytes, formatCores, formatPodUsage, pct } from "./format";
import ClusterCharts from "@/components/ClusterCharts";
import type { InspectedTarget } from "@/components/ClusterInspectorDrawer";
import { hasGlobalPermission } from "@/lib/clusterPermissions";
import {
  ClusterDetailResponse,
  ClusterNodeInfo,
  ClusterPermissionSummary
} from "@/lib/types";
import {
  PauseCircle,
  PlayCircle,
  ShieldAlert
} from "lucide-react";
import React from "react";

interface Props {
  ov: import("@/lib/types").ClusterOverview;
  detail: ClusterDetailResponse;
  autoRefresh: boolean;
  setAutoRefresh: React.Dispatch<React.SetStateAction<boolean>>;
  setSelectedNs: React.Dispatch<React.SetStateAction<string>>;
  setOnlyUnhealthy: React.Dispatch<React.SetStateAction<boolean>>;
  setWorkloadSubTab: React.Dispatch<React.SetStateAction<WorkloadSubTab>>;
  setTab: React.Dispatch<React.SetStateAction<TabId>>;
  setInspected: React.Dispatch<React.SetStateAction<{ target: InspectedTarget; tab: "overview" | "events" | "logs" | "terminal" | "yaml"; } | null>>;
  clusterPerms: ClusterPermissionSummary;
  handleToggleCordon: (nodeName: string, currentlyUnschedulable: boolean) => Promise<void>;
  onOpenDrain: (node: ClusterNodeInfo) => void;
}

export default function ClusterOverviewTab({
  ov,
  detail,
  autoRefresh,
  setAutoRefresh,
  setSelectedNs,
  setOnlyUnhealthy,
  setWorkloadSubTab,
  setTab,
  setInspected,
  clusterPerms,
  handleToggleCordon,
  onOpenDrain,
}: Props) {
  return (
    <div className="space-y-5">
      <ClusterCharts
        overview={ov}
        history={detail.history || []}
        autoRefresh={autoRefresh}
        onToggleAutoRefresh={() => setAutoRefresh((v) => !v)}
        onJumpWorkloads={({ namespace, onlyUnhealthy: unhealthy, subTab }) => {
          if (namespace) setSelectedNs(namespace);
          if (typeof unhealthy === "boolean") setOnlyUnhealthy(unhealthy);
          if (subTab) setWorkloadSubTab(subTab);
          setTab("workloads");
        }}
        onJumpStorage={() => setTab("storage")}
      />

      {/* Nodes Table (click any row to open Lens Inspector Drawer) */}
      <div className="overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
        <div className="flex items-center justify-between border-b border-slate-800 px-4 py-3">
          <div>
            <h2 className="text-sm font-semibold text-white">集群节点列表 (Nodes)</h2>
            <p className="text-[11px] text-slate-400">
              点击任意节点行即可在右侧滑出 Lens 风格检查器（查看节点 Labels、资源水位与关联事件）。
            </p>
          </div>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs">
            <thead className="border-b border-slate-800 bg-slate-900/50 text-[11px] font-medium tracking-wider text-slate-400 uppercase">
              <tr>
                <th className="px-4 py-3 font-medium">节点名称与角色</th>
                <th className="px-4 py-3 font-medium">状态</th>
                <th className="px-4 py-3 font-medium">IP / 架构 / 版本</th>
                <th className="px-4 py-3 font-medium">CPU 申请 / 可分配</th>
                <th className="px-4 py-3 font-medium">内存 申请 / 可分配</th>
                <th className="px-4 py-3 font-medium">实时 CPU / 内存</th>
                <th className="px-4 py-3 font-medium">Pods</th>
                <th className="px-4 py-3 text-right font-medium">调度控制</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/80">
              {detail.nodes.map((n) => (
                <tr
                  key={n.name}
                  onClick={() =>
                    setInspected({ target: { kind: "Node", data: n }, tab: "overview" })
                  }
                  className="cursor-pointer hover:bg-slate-800/30"
                >
                  <td className="px-4 py-3">
                    <div className="font-mono font-medium text-white">{n.name}</div>
                    <div className="mt-1 flex flex-wrap gap-1">
                      {n.roles.map((r) => (
                        <span
                          key={r}
                          className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-300"
                        >
                          {r}
                        </span>
                      ))}
                      {(n.taints || []).map((t, idx) => {
                        const text = t.value
                          ? `${t.key}=${t.value}:${t.effect}`
                          : `${t.key}:${t.effect}`;
                        const style =
                          t.effect === "NoExecute"
                            ? "border-rose-500/30 bg-rose-500/10 text-rose-300"
                            : t.effect === "NoSchedule"
                            ? "border-amber-500/30 bg-amber-500/10 text-amber-300"
                            : "border-indigo-500/30 bg-indigo-500/10 text-indigo-300";
                        return (
                          <span
                            key={`${t.key}-${t.effect}-${idx}`}
                            title={`污点 Taint: ${text}`}
                            className={`max-w-[200px] truncate rounded border px-1.5 py-0.5 font-mono text-[10px] ${style}`}
                          >
                            {text}
                          </span>
                        );
                      })}
                    </div>
                  </td>
                  <td className="whitespace-nowrap px-4 py-3">
                    <div className="flex flex-col items-start gap-1">
                      <span
                        className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] ${
                          n.status === "Ready"
                            ? "bg-emerald-500/15 text-emerald-300"
                            : "bg-rose-500/15 text-rose-300"
                        }`}
                      >
                        {n.status}
                      </span>
                      {n.unschedulable && (
                        <span className="rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] text-amber-300">
                          已禁止调度 (Cordoned)
                        </span>
                      )}
                      {(n.conditions || [])
                        .filter((c) => c.type !== "Ready" && c.status === "True")
                        .map((c) => (
                          <span
                            key={c.type}
                            title={c.message || c.reason || c.type}
                            className="rounded border border-rose-500/30 bg-rose-500/10 px-1.5 py-0.5 font-mono text-[10px] text-rose-300"
                          >
                            {c.type}
                          </span>
                        ))}
                    </div>
                  </td>
                  <td className="whitespace-nowrap px-4 py-3 font-mono text-[11px] text-slate-300">
                    <div>{n.internal_ip || "—"}</div>
                    <div className="text-slate-500">
                      {n.kubelet_version} · {n.architecture}
                    </div>
                  </td>
                  <td className="whitespace-nowrap px-4 py-3">
                    <div className="font-mono text-[11px] text-slate-200">
                      {formatCores(n.cpu_requested_millis)} / {formatCores(n.cpu_allocatable_millis)}
                    </div>
                    <div className="mt-1 h-1.5 w-28 overflow-hidden rounded-full bg-slate-800">
                      <div
                        className="h-full rounded-full bg-[#2563eb]"
                        style={{ width: `${pct(n.cpu_requested_millis, n.cpu_allocatable_millis)}%` }}
                      />
                    </div>
                  </td>
                  <td className="whitespace-nowrap px-4 py-3">
                    <div className="font-mono text-[11px] text-slate-200">
                      {formatBytes(n.memory_requested_bytes)} / {formatBytes(n.memory_allocatable_bytes)}
                    </div>
                    <div className="mt-1 h-1.5 w-28 overflow-hidden rounded-full bg-slate-800">
                      <div
                        className="h-full rounded-full bg-[#0ea5e9]"
                        style={{ width: `${pct(n.memory_requested_bytes, n.memory_allocatable_bytes)}%` }}
                      />
                    </div>
                  </td>
                  <td className="whitespace-nowrap px-4 py-3 font-mono text-slate-200">
                    {formatPodUsage(n)}
                  </td>
                  <td className="whitespace-nowrap px-4 py-3 font-mono text-slate-200">
                    {n.pod_count} / {n.pod_capacity || "—"}
                  </td>
                  <td
                    className="whitespace-nowrap px-4 py-3 text-right"
                    onClick={(e) => e.stopPropagation()}
                  >
                    {hasGlobalPermission(clusterPerms, "cluster:node_cordon") ? (
                      <div className="inline-flex items-center justify-end gap-1.5">
                        <button
                          type="button"
                          onClick={() => handleToggleCordon(n.name, n.unschedulable)}
                          className={`inline-flex items-center gap-1 rounded-lg border px-2.5 py-1 text-[11px] font-medium transition ${
                            n.unschedulable
                              ? "border-emerald-500/40 bg-emerald-500/10 text-emerald-300 hover:bg-emerald-500/20"
                              : "border-amber-500/40 bg-amber-500/10 text-amber-300 hover:bg-amber-500/20"
                          }`}
                        >
                          {n.unschedulable ? (
                            <>
                              <PlayCircle className="h-3.5 w-3.5" />
                              恢复调度
                            </>
                          ) : (
                            <>
                              <PauseCircle className="h-3.5 w-3.5" />
                              禁止调度
                            </>
                          )}
                        </button>
                        <button
                          type="button"
                          onClick={() => onOpenDrain(n)}
                          className="inline-flex items-center gap-1 rounded-lg border border-rose-500/35 bg-rose-500/10 px-2.5 py-1 text-[11px] font-medium text-rose-300 transition hover:bg-rose-500/20"
                        >
                          <ShieldAlert className="h-3.5 w-3.5" />
                          安全驱逐 (Drain)
                        </button>
                      </div>
                    ) : (
                      <span className="text-[11px] text-slate-500">仅管理员可操作</span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
