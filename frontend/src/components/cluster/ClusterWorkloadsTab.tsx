import type { WorkloadSubTab } from "./tabs";
import { formatPodUsage } from "@/components/cluster/format";
import { formatAge, formatBytes, formatCores } from "./format";
import type { InspectedTarget } from "@/components/ClusterInspectorDrawer";
import { ScaleButton } from "@/components/DeploymentScale";
import {
  ClusterCronJobInfo,
  ClusterDaemonSetInfo,
  ClusterDeploymentInfo,
  ClusterJobInfo,
  ClusterNamespaceInfo,
  ClusterPodInfo,
  ClusterStatefulSetInfo
} from "@/lib/types";
import {
  Clock,
  Database,
  FileCode2,
  RotateCcw,
  Search,
  Shield,
  Terminal,
  Trash2,
  Workflow
} from "lucide-react";
import React from "react";

interface Props {
  deployments: ClusterDeploymentInfo[];
  statefulsets: ClusterStatefulSetInfo[];
  daemonsets: ClusterDaemonSetInfo[];
  jobs: ClusterJobInfo[];
  cronjobs: ClusterCronJobInfo[];
  pods: ClusterPodInfo[];
  setWorkloadSubTab: React.Dispatch<React.SetStateAction<WorkloadSubTab>>;
  workloadSubTab: WorkloadSubTab;
  selectedNs: string;
  setSelectedNs: React.Dispatch<React.SetStateAction<string>>;
  namespaces: ClusterNamespaceInfo[];
  searchQuery: string;
  setSearchQuery: React.Dispatch<React.SetStateAction<string>>;
  onlyUnhealthy: boolean;
  setOnlyUnhealthy: React.Dispatch<React.SetStateAction<boolean>>;
  filteredDeployments: ClusterDeploymentInfo[];
  setInspected: React.Dispatch<React.SetStateAction<{ target: InspectedTarget; tab: "overview" | "events" | "logs" | "terminal" | "yaml"; } | null>>;
  decision: (ns: string, code: string) => import("@/lib/types").PolicyDecision;
  setScaleModal: React.Dispatch<React.SetStateAction<ClusterDeploymentInfo | null>>;
  handleRestartDeployment: (dep: ClusterDeploymentInfo) => Promise<void>;
  filteredPods: ClusterPodInfo[];
  handleDeletePod: (p: ClusterPodInfo) => Promise<void>;
}

export default function ClusterWorkloadsTab({
  deployments,
  statefulsets,
  daemonsets,
  jobs,
  cronjobs,
  pods,
  setWorkloadSubTab,
  workloadSubTab,
  selectedNs,
  setSelectedNs,
  namespaces,
  searchQuery,
  setSearchQuery,
  onlyUnhealthy,
  setOnlyUnhealthy,
  filteredDeployments,
  setInspected,
  decision,
  setScaleModal,
  handleRestartDeployment,
  filteredPods,
  handleDeletePod,
}: Props) {
  return (
    <div className="space-y-4">
      {/* Sub-type Switcher */}
      <div className="flex flex-wrap items-center gap-1.5">
        {(
          [
            { id: "all", label: "全部工作负载" },
            { id: "deployments", label: `Deployments (${deployments.length})` },
            { id: "statefulsets", label: `StatefulSets (${statefulsets.length})` },
            { id: "daemonsets", label: `DaemonSets (${daemonsets.length})` },
            { id: "jobs", label: `Jobs & CronJobs (${jobs.length + cronjobs.length})` },
            { id: "pods", label: `Pods (${pods.length})` },
          ] as const
        ).map((st) => (
          <button
            key={st.id}
            type="button"
            onClick={() => setWorkloadSubTab(st.id)}
            className={`rounded-lg border px-2.5 py-1 text-[11px] font-medium transition ${
              workloadSubTab === st.id
                ? "border-sky-500/50 bg-sky-500/15 text-sky-300"
                : "border-slate-800 bg-[#0f1629] text-slate-400 hover:text-white"
            }`}
          >
            {st.label}
          </button>
        ))}
      </div>

      {/* Filter Bar */}
      <div className="kd-surface flex flex-wrap items-center gap-2.5 rounded-xl px-4 py-3">
        <select
          value={selectedNs}
          onChange={(e) => setSelectedNs(e.target.value)}
          className="h-8 rounded-lg border border-slate-700 bg-slate-900 px-2.5 text-xs text-white outline-none focus:border-sky-500 focus:ring-2 focus:ring-sky-500/20"
        >
          <option value="all">全部命名空间 ({namespaces.length})</option>
          {namespaces.map((ns) => (
            <option key={ns.name} value={ns.name}>
              {ns.name} ({ns.pod_count} Pods)
            </option>
          ))}
        </select>
        <div className="relative min-w-[220px] flex-1">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" />
          <input
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="按 Deployment / Pod 名称、镜像或节点筛选…"
            className="h-8 w-full rounded-lg border border-slate-700 bg-slate-900 pr-3 pl-8 text-xs text-white placeholder:text-slate-500 outline-none focus:border-sky-500 focus:ring-2 focus:ring-sky-500/20"
          />
        </div>
        <label className="inline-flex cursor-pointer items-center gap-1.5 text-xs text-slate-300">
          <input
            type="checkbox"
            checked={onlyUnhealthy}
            onChange={(e) => setOnlyUnhealthy(e.target.checked)}
            className="h-3.5 w-3.5 accent-blue-600"
          />
          仅看异常实例
        </label>
      </div>

      {/* Deployments Table */}
      {(workloadSubTab === "all" || workloadSubTab === "deployments") && (
        <div className="overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
          <div className="flex items-center justify-between border-b border-slate-800 px-4 py-3">
            <h2 className="text-sm font-semibold text-white">
              Deployments ({filteredDeployments.length})
            </h2>
            <span className="text-[11px] text-slate-400">点击任意行打开右侧详情检查器</span>
          </div>
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-slate-800 bg-slate-900/60 text-[11px] text-slate-400">
                <tr>
                  <th className="px-4 py-2.5 font-medium">命名空间 / 名称</th>
                  <th className="px-4 py-2.5 font-medium">就绪副本</th>
                  <th className="px-4 py-2.5 font-medium">容器镜像</th>
                  <th className="px-4 py-2.5 font-medium">策略</th>
                  <th className="px-4 py-2.5 text-right font-medium">运维操作</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/80">
                {filteredDeployments.length === 0 ? (
                  <tr>
                    <td colSpan={5} className="px-4 py-8 text-center text-slate-500">
                      当前筛选条件下暂无 Deployment
                    </td>
                  </tr>
                ) : (
                  filteredDeployments.map((d) => {
                    const ok = d.ready_replicas >= d.desired_replicas;
                    return (
                      <tr
                        key={`${d.namespace}/${d.name}`}
                        onClick={() =>
                          setInspected({
                            target: { kind: "Deployment", data: d },
                            tab: "overview",
                          })
                        }
                        className="cursor-pointer hover:bg-slate-800/30"
                      >
                        <td className="px-4 py-3">
                          <div className="flex items-center gap-2">
                            <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
                              {d.namespace}
                            </span>
                            <span className="font-mono font-medium text-white">{d.name}</span>
                            {d.managed_by_kubedock && (
                              <span className="rounded bg-sky-500/15 px-1.5 py-0.5 text-[10px] text-sky-300">
                                KubeDock
                              </span>
                            )}
                          </div>
                        </td>
                        <td className="whitespace-nowrap px-4 py-3 font-mono">
                          <span className={ok ? "text-emerald-400" : "text-amber-300"}>
                            {d.ready_replicas} / {d.desired_replicas}
                          </span>
                        </td>
                        <td
                          className="max-w-xs truncate px-4 py-3 font-mono text-[11px] text-slate-300"
                          title={d.images.join(", ")}
                        >
                          {d.images[0] || "—"}
                        </td>
                        <td className="whitespace-nowrap px-4 py-3 text-slate-400">{d.strategy}</td>
                        <td
                          className="whitespace-nowrap px-4 py-3 text-right"
                          onClick={(e) => e.stopPropagation()}
                        >
                          <div className="inline-flex items-center gap-1.5">
                            <button
                              type="button"
                              onClick={() =>
                                setInspected({
                                  target: { kind: "Deployment", data: d },
                                  tab: "yaml",
                                })
                              }
                              className="inline-flex items-center gap-1 whitespace-nowrap rounded border border-slate-700 bg-slate-900 px-2 py-1 text-[11px] text-slate-300 hover:border-slate-600 hover:text-white"
                            >
                              <FileCode2 className="h-3 w-3 shrink-0" />
                              YAML
                            </button>
                            <ScaleButton decision={decision(d.namespace, "resource:scale")} onClick={() => setScaleModal(d)} />
                            {decision(d.namespace, "resource:restart").decision === "allow" && (
                                <button
                                  type="button"
                                  onClick={() => handleRestartDeployment(d)}
                                  className="inline-flex items-center gap-1 whitespace-nowrap rounded border border-slate-700 bg-slate-900 px-2 py-1 text-[11px] text-slate-300 hover:border-amber-500/50 hover:text-amber-300"
                                >
                                  <RotateCcw className="h-3 w-3 shrink-0" />
                                  滚动重启
                                </button>
                            )}
                          </div>
                        </td>
                      </tr>
                    );
                  })
                )}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {/* StatefulSets & DaemonSets */}
      {(workloadSubTab === "statefulsets" || (workloadSubTab === "all" && statefulsets.length > 0)) && (
        <div className="overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
          <div className="flex items-center gap-2 border-b border-slate-800 px-4 py-3">
            <Database className="h-4 w-4 text-sky-400" />
            <h2 className="text-sm font-semibold text-white">StatefulSets ({statefulsets.length})</h2>
          </div>
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-slate-800 bg-slate-900/60 text-[11px] text-slate-400">
                <tr>
                  <th className="px-4 py-2.5">命名空间 / 名称</th>
                  <th className="px-4 py-2.5">Headless Service</th>
                  <th className="px-4 py-2.5">就绪副本</th>
                  <th className="px-4 py-2.5">镜像</th>
                  <th className="px-4 py-2.5 text-right">时长</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/80">
                {statefulsets.length === 0 ? (
                  <tr>
                    <td colSpan={5} className="px-4 py-6 text-center text-slate-500">暂无 StatefulSet</td>
                  </tr>
                ) : (
                  statefulsets.map((s) => (
                    <tr key={`${s.namespace}/${s.name}`} tabIndex={0} aria-label={`检查 StatefulSet ${s.namespace}/${s.name}`}
                              onClick={() => setInspected({ target: { kind: "StatefulSet", data: s }, tab: "yaml" })}
                              onKeyDown={(event) => {
                                if (event.key === "Enter" || event.key === " ") {
                                  event.preventDefault();
                                  setInspected({ target: { kind: "StatefulSet", data: s }, tab: "yaml" });
                                }
                              }} className="cursor-pointer hover:bg-slate-800/30">
                      <td className="px-4 py-3 font-mono text-white">
                        <span className="mr-2 rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-400">{s.namespace}</span>
                        {s.name}
                      </td>
                      <td className="px-4 py-3 font-mono text-slate-400">{s.service_name || "—"}</td>
                      <td className="px-4 py-3 font-mono text-emerald-400">{s.ready_replicas} / {s.desired_replicas}</td>
                      <td className="max-w-xs truncate px-4 py-3 font-mono text-[11px] text-slate-300">{s.images[0] || "—"}</td>
                      <td className="px-4 py-3 text-right font-mono text-slate-400">{formatAge(s.created_at)}</td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {(workloadSubTab === "daemonsets" || (workloadSubTab === "all" && daemonsets.length > 0)) && (
        <div className="overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
          <div className="flex items-center gap-2 border-b border-slate-800 px-4 py-3">
            <Shield className="h-4 w-4 text-sky-400" />
            <h2 className="text-sm font-semibold text-white">DaemonSets ({daemonsets.length})</h2>
          </div>
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-slate-800 bg-slate-900/60 text-[11px] text-slate-400">
                <tr>
                  <th className="px-4 py-2.5">命名空间 / 名称</th>
                  <th className="px-4 py-2.5">节点就绪</th>
                  <th className="px-4 py-2.5">镜像</th>
                  <th className="px-4 py-2.5 text-right">时长</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/80">
                {daemonsets.length === 0 ? (
                  <tr>
                    <td colSpan={4} className="px-4 py-6 text-center text-slate-500">暂无 DaemonSet</td>
                  </tr>
                ) : (
                  daemonsets.map((ds) => (
                    <tr key={`${ds.namespace}/${ds.name}`} tabIndex={0} aria-label={`检查 DaemonSet ${ds.namespace}/${ds.name}`}
                              onClick={() => setInspected({ target: { kind: "DaemonSet", data: ds }, tab: "yaml" })}
                              onKeyDown={(event) => {
                                if (event.key === "Enter" || event.key === " ") {
                                  event.preventDefault();
                                  setInspected({ target: { kind: "DaemonSet", data: ds }, tab: "yaml" });
                                }
                              }} className="cursor-pointer hover:bg-slate-800/30">
                      <td className="px-4 py-3 font-mono text-white">
                        <span className="mr-2 rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-400">{ds.namespace}</span>
                        {ds.name}
                      </td>
                      <td className="px-4 py-3 font-mono text-emerald-400">{ds.number_ready} / {ds.desired_number_scheduled}</td>
                      <td className="max-w-xs truncate px-4 py-3 font-mono text-[11px] text-slate-300">{ds.images[0] || "—"}</td>
                      <td className="px-4 py-3 text-right font-mono text-slate-400">{formatAge(ds.created_at)}</td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {/* Jobs & CronJobs */}
      {(workloadSubTab === "jobs" || (workloadSubTab === "all" && (jobs.length > 0 || cronjobs.length > 0))) && (
        <div className="grid gap-4 lg:grid-cols-2">
          <div className="overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
            <div className="flex items-center gap-2 border-b border-slate-800 px-4 py-3">
              <Workflow className="h-4 w-4 text-emerald-400" />
              <h2 className="text-sm font-semibold text-white">Jobs ({jobs.length})</h2>
            </div>
            <div className="divide-y divide-slate-800/80 text-xs">
              {jobs.length === 0 ? (
                <div className="py-6 text-center text-slate-500">暂无 Job 任务</div>
              ) : (
                jobs.map((j) => (
                  <div key={`${j.namespace}/${j.name}`} tabIndex={0} aria-label={`检查 Job ${j.namespace}/${j.name}`}
                              onClick={() => setInspected({ target: { kind: "Job", data: j }, tab: "yaml" })}
                              onKeyDown={(event) => {
                                if (event.key === "Enter" || event.key === " ") {
                                  event.preventDefault();
                                  setInspected({ target: { kind: "Job", data: j }, tab: "yaml" });
                                }
                              }} className="cursor-pointer hover:bg-slate-800/30 flex items-center justify-between gap-2 px-4 py-2.5">
                    <div className="min-w-0 truncate font-mono text-white">
                      <span className="mr-2 rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-400">{j.namespace}</span>
                      {j.name}
                    </div>
                    <div className="flex shrink-0 items-center gap-2 font-mono text-[11px]">
                      <span
                        className={`rounded-full px-2 py-0.5 text-[10px] ${
                          j.status === "Complete"
                            ? "bg-emerald-500/15 text-emerald-300"
                            : j.status === "Failed"
                            ? "bg-rose-500/15 text-rose-300"
                            : "bg-sky-500/15 text-sky-300"
                        }`}
                      >
                        {j.status} ({j.succeeded}/{j.completions})
                      </span>
                      <span className="text-slate-500">{formatAge(j.created_at)}</span>
                    </div>
                  </div>
                ))
              )}
            </div>
          </div>

          <div className="overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
            <div className="flex items-center gap-2 border-b border-slate-800 px-4 py-3">
              <Clock className="h-4 w-4 text-amber-400" />
              <h2 className="text-sm font-semibold text-white">CronJobs ({cronjobs.length})</h2>
            </div>
            <div className="divide-y divide-slate-800/80 text-xs">
              {cronjobs.length === 0 ? (
                <div className="py-6 text-center text-slate-500">暂无 CronJob 定时任务</div>
              ) : (
                cronjobs.map((cj) => (
                  <div key={`${cj.namespace}/${cj.name}`} tabIndex={0} aria-label={`检查 CronJob ${cj.namespace}/${cj.name}`}
                              onClick={() => setInspected({ target: { kind: "CronJob", data: cj }, tab: "yaml" })}
                              onKeyDown={(event) => {
                                if (event.key === "Enter" || event.key === " ") {
                                  event.preventDefault();
                                  setInspected({ target: { kind: "CronJob", data: cj }, tab: "yaml" });
                                }
                              }} className="cursor-pointer hover:bg-slate-800/30 flex items-center justify-between gap-2 px-4 py-2.5">
                    <div className="min-w-0 truncate font-mono text-white">
                      <span className="mr-2 rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-400">{cj.namespace}</span>
                      {cj.name}
                    </div>
                    <div className="flex shrink-0 items-center gap-2 font-mono text-[11px]">
                      <span className="rounded bg-slate-800 px-2 py-0.5 text-sky-300">{cj.schedule}</span>
                      <span className="text-slate-400">{cj.suspend ? "已暂停" : "启用"}</span>
                    </div>
                  </div>
                ))
              )}
            </div>
          </div>
        </div>
      )}

      {/* Pods Table */}
      {(workloadSubTab === "all" || workloadSubTab === "pods") && (
        <div className="overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
          <div className="flex items-center justify-between border-b border-slate-800 px-4 py-3">
            <h2 className="text-sm font-semibold text-white">Pods ({filteredPods.length})</h2>
            <span className="text-[11px] text-slate-400">点击任意 Pod 打开右侧检查器（日志 / 事件 / YAML）</span>
          </div>
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-slate-800 bg-slate-900/60 text-[11px] text-slate-400">
                <tr>
                  <th className="px-4 py-2.5 font-medium">命名空间 / Pod 名称</th>
                  <th className="px-4 py-2.5 font-medium">状态与就绪</th>
                  <th className="px-4 py-2.5 font-medium">重启</th>
                  <th className="px-4 py-2.5 font-medium">节点 / IP</th>
                  <th className="px-4 py-2.5 font-medium">配额 (Req)</th>
                  <th className="px-4 py-2.5 text-right font-medium">排查与操作</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/80">
                {filteredPods.length === 0 ? (
                  <tr>
                    <td colSpan={6} className="px-4 py-8 text-center text-slate-500">
                      当前筛选条件下暂无 Pod
                    </td>
                  </tr>
                ) : (
                  filteredPods.map((p) => {
                    const healthy = p.ready && p.phase === "Running";
                    return (
                      <tr
                        key={`${p.namespace}/${p.name}`}
                        onClick={() =>
                          setInspected({ target: { kind: "Pod", data: p }, tab: "overview" })
                        }
                        className="cursor-pointer hover:bg-slate-800/30"
                      >
                        <td className="px-4 py-3">
                          <div className="flex items-center gap-2">
                            <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
                              {p.namespace}
                            </span>
                            <span className="font-mono font-medium text-white">{p.name}</span> <span className="font-mono text-slate-400" title="实时 CPU / 内存">{formatPodUsage(p)}</span>
                          </div>
                          {!healthy && p.diagnosis && (
                            <div className="mt-1.5 rounded-lg border border-amber-500/30 bg-amber-500/10 px-2.5 py-1.5 text-[11px] text-amber-200">
                              <div className="font-medium">中文诊断：{p.diagnosis}</div>
                              {p.suggestion && (
                                <div className="mt-0.5 kd-tone-warning">{p.suggestion}</div>
                              )}
                            </div>
                          )}
                        </td>
                        <td className="whitespace-nowrap px-4 py-3">
                          <span
                            className={`inline-block whitespace-nowrap rounded-full px-2 py-0.5 text-[11px] ${
                              healthy
                                ? "bg-emerald-500/15 text-emerald-300"
                                : p.phase === "Succeeded"
                                ? "bg-slate-800 text-slate-300"
                                : "bg-amber-500/15 text-amber-300"
                            }`}
                          >
                            {p.reason || p.phase} ({p.ready_count})
                          </span>
                        </td>
                        <td className="whitespace-nowrap px-4 py-3 font-mono">
                          <span className={p.restarts > 0 ? "text-amber-300" : "text-slate-400"}>
                            {p.restarts}
                          </span>
                        </td>
                        <td className="whitespace-nowrap px-4 py-3 font-mono text-[11px] text-slate-300">
                          <div>{p.node_name || "—"}</div>
                          <div className="text-slate-500">{p.pod_ip || "—"}</div>
                        </td>
                        <td className="whitespace-nowrap px-4 py-3 font-mono text-[11px] text-slate-400">
                          {formatCores(p.cpu_request_millis)} / {formatBytes(p.memory_request_bytes)}
                        </td>
                        <td
                          className="whitespace-nowrap px-4 py-3 text-right"
                          onClick={(e) => e.stopPropagation()}
                        >
                          <div className="inline-flex items-center gap-1.5">
                            {decision(p.namespace, "resource:logs").decision === "allow" && (
                              <button
                                type="button"
                                onClick={() =>
                                  setInspected({ target: { kind: "Pod", data: p }, tab: "logs" })
                                }
                                className="inline-flex items-center gap-1 whitespace-nowrap rounded border border-slate-700 bg-slate-900 px-2 py-1 text-[11px] text-slate-300 hover:border-sky-500/50 hover:text-sky-300"
                              >
                                <FileCode2 className="h-3 w-3 shrink-0" />
                                日志
                              </button>
                            )}
                            {decision(p.namespace, "resource:exec").decision !== "deny" && p.phase === "Running" && (
                                <button
                                  type="button"
                                  onClick={() =>
                                    setInspected({ target: { kind: "Pod", data: p }, tab: "terminal" })
                                  }
                                  className="inline-flex items-center gap-1 whitespace-nowrap rounded border border-emerald-500/40 bg-emerald-500/10 px-2 py-1 text-[11px] text-emerald-300 hover:bg-emerald-500/20"
                                >
                                  <Terminal className="h-3 w-3 shrink-0" />
                                  终端
                                </button>
                              )}
                            <button
                              type="button"
                              onClick={() =>
                                setInspected({ target: { kind: "Pod", data: p }, tab: "yaml" })
                              }
                              className="inline-flex items-center gap-1 whitespace-nowrap rounded border border-slate-700 bg-slate-900 px-2 py-1 text-[11px] text-slate-300 hover:border-slate-600 hover:text-white"
                            >
                              <FileCode2 className="h-3 w-3 shrink-0" />
                              YAML
                            </button>
                            {decision(p.namespace, "resource:delete_pod").decision === "allow" && (
                              <button
                                type="button"
                                onClick={() => handleDeletePod(p)}
                                className="inline-flex items-center gap-1 whitespace-nowrap rounded border border-slate-700 bg-slate-900 px-2 py-1 text-[11px] text-slate-400 hover:border-rose-500/50 hover:text-rose-300"
                                title="删除并重建 Pod"
                              >
                                <Trash2 className="h-3 w-3 shrink-0" />
                                重建
                              </button>
                            )}
                          </div>
                        </td>
                      </tr>
                    );
                  })
                )}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
}
