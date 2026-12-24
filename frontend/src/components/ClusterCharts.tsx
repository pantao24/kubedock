"use client";

import { formatCores, formatBytes, pct } from "@/lib/format";

import React, { useMemo, useState } from "react";
import {
  Area,
  AreaChart,
  Bar,
  BarChart,
  CartesianGrid,
  Cell,
  Pie,
  PieChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";
import {
  Activity,
  Box,
  Clock,
  Cpu,
  Database,
  HardDrive,
  Layers,
  Pause,
  Play,
  Server,
  Shield,
  Workflow,
} from "lucide-react";
import { ClusterMetricPoint, ClusterOverview } from "@/lib/types";

export interface ClusterChartsProps {
  overview: ClusterOverview;
  history: ClusterMetricPoint[];
  autoRefresh: boolean;
  onToggleAutoRefresh: () => void;
  onJumpWorkloads: (opts: {
    namespace?: string;
    onlyUnhealthy?: boolean;
    subTab?: "deployments" | "statefulsets" | "daemonsets" | "jobs" | "pods";
  }) => void;
  onJumpStorage: () => void;
}

const TOOLTIP_STYLE: React.CSSProperties = {
  backgroundColor: "var(--kd-modal-surface)",
  border: "1px solid var(--kd-border-strong)",
  borderRadius: "10px",
  fontSize: "11px",
  color: "var(--kd-fg)",
  boxShadow: "var(--kd-modal-shadow)",
  padding: "8px 10px",
};

const TOOLTIP_LABEL_STYLE: React.CSSProperties = {
  color: "var(--kd-fg-muted)",
  marginBottom: "4px",
  fontFamily: "var(--font-mono)",
};

export default function ClusterCharts({
  overview,
  history,
  autoRefresh,
  onToggleAutoRefresh,
  onJumpWorkloads,
  onJumpStorage,
}: ClusterChartsProps) {
  const [preferRequests, setPreferRequests] = useState(false);
  const usageView = overview.metrics_available === true && !preferRequests;
  const [nsMetric, setNsMetric] = useState<"cpu" | "memory" | "pods">("cpu");

  // 1. CPU Multi-Segment Donut
  const cpuAlloc = Math.max(1, overview.cpu_allocatable_millis);
  const cpuReq = Math.max(0, overview.cpu_requested_millis);
  const cpuLimExtra = Math.max(0, Math.min(cpuAlloc - cpuReq, overview.cpu_limit_millis - cpuReq));
  const cpuFree = Math.max(0, cpuAlloc - cpuReq - cpuLimExtra);
  const cpuReqPct = pct(cpuReq, cpuAlloc, 1);
  const cpuLimPct = pct(overview.cpu_limit_millis, cpuAlloc, 1);

  const cpuPie = usageView
    ? [
        {
          name: "实时用量",
          value: overview.cpu_usage_millis ?? 0,
          raw: formatCores(overview.cpu_usage_millis ?? 0),
          color: "#2563EB",
        },
        {
          name: "剩余容量",
          value: Math.max(0, overview.cpu_capacity_millis - (overview.cpu_usage_millis ?? 0)),
          raw: formatCores(Math.max(0, overview.cpu_capacity_millis - (overview.cpu_usage_millis ?? 0))),
          color: "var(--kd-chart-track)",
        },
      ]
    : [
        { name: "已申请 (Request)", value: cpuReq || 0.001, raw: formatCores(cpuReq), color: "#2563EB" },
        {
          name: "上限预留 (Limit)",
          value: cpuLimExtra,
          raw: formatCores(overview.cpu_limit_millis),
          color: "#818CF8",
        },
        {
          name: "空闲可分配",
          value: cpuFree,
          raw: formatCores(Math.max(0, cpuAlloc - cpuReq)),
          color: "var(--kd-chart-track)",
        },
      ];

  // 2. Memory Multi-Segment Donut
  const memAlloc = Math.max(1, overview.memory_allocatable_bytes);
  const memReq = Math.max(0, overview.memory_requested_bytes);
  const memLimExtra = Math.max(0, Math.min(memAlloc - memReq, overview.memory_limit_bytes - memReq));
  const memFree = Math.max(0, memAlloc - memReq - memLimExtra);
  const memReqPct = pct(memReq, memAlloc, 1);
  const memLimPct = pct(overview.memory_limit_bytes, memAlloc, 1);

  const memPie = usageView
    ? [
        {
          name: "实时用量",
          value: overview.memory_usage_bytes ?? 0,
          raw: formatBytes(overview.memory_usage_bytes ?? 0),
          color: "#0EA5E9",
        },
        {
          name: "剩余容量",
          value: Math.max(0, overview.memory_capacity_bytes - (overview.memory_usage_bytes ?? 0)),
          raw: formatBytes(Math.max(0, overview.memory_capacity_bytes - (overview.memory_usage_bytes ?? 0))),
          color: "var(--kd-chart-track)",
        },
      ]
    : [
        { name: "已申请 (Request)", value: memReq || 1, raw: formatBytes(memReq), color: "#0EA5E9" },
        {
          name: "上限预留 (Limit)",
          value: memLimExtra,
          raw: formatBytes(overview.memory_limit_bytes),
          color: "#38BDF8",
        },
        {
          name: "空闲可分配",
          value: memFree,
          raw: formatBytes(Math.max(0, memAlloc - memReq)),
          color: "var(--kd-chart-track)",
        },
      ];

  // 3. Pod Phase Donut
  const podPie = useMemo(() => {
    const items = [
      { name: "Running", value: overview.pod_running, color: "#10B981" },
      { name: "Pending", value: overview.pod_pending, color: "#F59E0B" },
      { name: "Succeeded", value: overview.pod_succeeded || 0, color: "#64748B" },
      { name: "Failed", value: overview.pod_failed, color: "#F43F5E" },
    ].filter((x) => x.value > 0);
    return items.length ? items : [{ name: "无运行 Pod", value: 1, color: "var(--kd-chart-track)" }];
  }, [overview.pod_running, overview.pod_pending, overview.pod_succeeded, overview.pod_failed]);

  const podCap = overview.pod_capacity_total || 110;
  const podCapPct = pct(overview.pod_total, podCap, 1);

  // 4. Trend Data
  const trendData = useMemo(() => {
    if (history.length) return history;
    return [
      {
        timestamp: overview.checked_at,
        label: "当前",
        metrics_available: overview.metrics_available,
        cpu_usage_pct: overview.cpu_usage_pct,
        memory_usage_pct: overview.memory_usage_pct,
        cpu_request_pct: cpuReqPct,
        cpu_limit_pct: cpuLimPct,
        memory_request_pct: memReqPct,
        memory_limit_pct: memLimPct,
        pod_usage_pct: podCapPct,
        pods_running: overview.pod_running,
        pods_pending: overview.pod_pending,
        pods_failed: overview.pod_failed,
        warning_events: overview.warning_events,
        cpu_requested_millis: overview.cpu_requested_millis,
        memory_requested_bytes: overview.memory_requested_bytes,
      },
    ];
  }, [history, overview, cpuReqPct, cpuLimPct, memReqPct, memLimPct, podCapPct]);

  // 5. Top Namespaces Horizontal Bar Data
  const nsBarData = useMemo(() => {
    const list = [...(overview.namespace_usage || [])];
    list.sort((a, b) => {
      if (nsMetric === "cpu") return b.cpu_request_millis - a.cpu_request_millis;
      if (nsMetric === "memory") return b.memory_request_bytes - a.memory_request_bytes;
      return b.pod_count - a.pod_count;
    });
    return list.slice(0, 6).map((item) => ({
      namespace: item.namespace,
      value:
        nsMetric === "cpu"
          ? item.cpu_request_millis
          : nsMetric === "memory"
          ? Math.round(item.memory_request_bytes / (1024 * 1024))
          : item.pod_count,
      display:
        nsMetric === "cpu"
          ? formatCores(item.cpu_request_millis)
          : nsMetric === "memory"
          ? formatBytes(item.memory_request_bytes)
          : `${item.pod_count} Pods`,
      pods: item.pod_count,
      isSystem: item.is_system,
    }));
  }, [overview.namespace_usage, nsMetric]);

  const workloadTiles: Array<{
    label: string;
    ready: number;
    total: number;
    icon: React.ComponentType<{ className?: string }>;
    accent: string;
    onClick: () => void;
  }> = [
    {
      label: "Deployments",
      ready: overview.deployment_ready_count ?? overview.deployment_count,
      total: overview.deployment_count,
      icon: Layers,
      accent: "#2563EB",
      onClick: () => onJumpWorkloads({ subTab: "deployments" }),
    },
    {
      label: "StatefulSets",
      ready: overview.statefulset_ready_count ?? 0,
      total: overview.statefulset_count ?? 0,
      icon: Database,
      accent: "#0EA5E9",
      onClick: () => onJumpWorkloads({ subTab: "statefulsets" }),
    },
    {
      label: "DaemonSets",
      ready: overview.daemonset_ready_count ?? 0,
      total: overview.daemonset_count ?? 0,
      icon: Shield,
      accent: "#6366F1",
      onClick: () => onJumpWorkloads({ subTab: "daemonsets" }),
    },
    {
      label: "Jobs",
      ready: overview.job_succeeded_count ?? 0,
      total: overview.job_count ?? 0,
      icon: Workflow,
      accent: "#10B981",
      onClick: () => onJumpWorkloads({ subTab: "jobs" }),
    },
    {
      label: "CronJobs",
      ready: overview.cronjob_count ?? 0,
      total: overview.cronjob_count ?? 0,
      icon: Clock,
      accent: "#F59E0B",
      onClick: () => onJumpWorkloads({ subTab: "jobs" }),
    },
    {
      label: "存储卷 (PVC)",
      ready: overview.pvc_bound_count ?? 0,
      total: overview.pvc_count ?? 0,
      icon: HardDrive,
      accent: "#06B6D4",
      onClick: onJumpStorage,
    },
  ];

  return (
    <div className="space-y-4">
      {/* Unified Telemetry Mode Bar */}
      <div className="kd-surface flex flex-wrap items-center justify-between gap-3 rounded-xl px-4 py-2.5 text-xs">
        <div className="flex flex-wrap items-center gap-2.5">
          <span className="inline-flex items-center gap-1.5 rounded-full border border-sky-500/25 bg-sky-500/10 px-2.5 py-0.5 font-medium text-sky-300">
            <span className="h-1.5 w-1.5 rounded-full bg-sky-400" />
            {usageView
              ? `实时负载 (${overview.metrics_source || "metrics-server"})`
              : "配额分配率 (Request / Limit)"}
          </span>
          {!overview.metrics_available && (
            <span className="text-[11px] text-slate-400">
              {overview.metrics_note || "metrics-server 未就绪，当前展示资源配额视图"}
            </span>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {overview.metrics_available && (
            <div
              aria-label="资源视图"
              className="inline-flex rounded-lg border border-slate-800 bg-slate-900/70 p-0.5 text-[11px]"
            >
              <button
                type="button"
                aria-pressed={usageView}
                onClick={() => setPreferRequests(false)}
                className={`rounded-md px-2.5 py-1 font-medium transition ${
                  usageView ? "bg-slate-800 text-white shadow-2xs" : "text-slate-400 hover:text-white"
                }`}
              >
                实时负载 Usage
              </button>
              <button
                type="button"
                aria-pressed={!usageView}
                onClick={() => setPreferRequests(true)}
                className={`rounded-md px-2.5 py-1 font-medium transition ${
                  !usageView ? "bg-slate-800 text-white shadow-2xs" : "text-slate-400 hover:text-white"
                }`}
              >
                配额分配 Request
              </button>
            </div>
          )}
        </div>
      </div>

      {/* Row 1: 3 Precision Resource Donuts */}
      <div className="grid gap-4 md:grid-cols-2 2xl:grid-cols-3">
        {/* CPU Donut */}
        <div className="kd-surface rounded-xl p-4">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-2 text-xs font-semibold text-white">
              <Cpu className="h-3.5 w-3.5 text-blue-500" aria-hidden="true" />
              CPU 资源水位
            </div>
            <span className="font-mono text-[11px] text-slate-400">
              {overview.ready_node_count}/{overview.node_count} Ready
            </span>
          </div>
          <div className="mt-3 flex items-center gap-4">
            <div className="relative h-28 w-28 shrink-0">
              <ResponsiveContainer width="100%" height="100%">
                <PieChart>
                  <Pie
                    data={cpuPie}
                    dataKey="value"
                    nameKey="name"
                    cx="50%"
                    cy="50%"
                    innerRadius={37}
                    outerRadius={50}
                    startAngle={90}
                    endAngle={-270}
                    strokeWidth={0}
                    isAnimationActive={false}
                  >
                    {cpuPie.map((entry, idx) => (
                      <Cell key={idx} fill={entry.color} />
                    ))}
                  </Pie>
                  <Tooltip
                    contentStyle={TOOLTIP_STYLE}
                    formatter={(_v, name, item) => [item?.payload?.raw ?? "", String(name)]}
                  />
                </PieChart>
              </ResponsiveContainer>
              <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center">
                <span className="kd-num font-mono text-sm font-semibold text-white">
                  {usageView ? (overview.cpu_usage_pct ?? 0).toFixed(1) : cpuReqPct}%
                </span>
                <span className="text-[10px] text-slate-400">{usageView ? "实时" : "已申请"}</span>
              </div>
            </div>
            <div className="min-w-0 flex-1 space-y-2 text-xs">
              <div className="flex items-center justify-between gap-2">
                <span className="inline-flex items-center gap-1.5 text-slate-400">
                  <span className="h-2 w-2 rounded-full bg-[#2563EB]" />
                  {usageView ? "Usage" : "Request"}
                </span>
                <span className="kd-num font-mono font-medium text-white">
                  {formatCores(usageView ? overview.cpu_usage_millis ?? 0 : cpuReq)}
                </span>
              </div>
              {!usageView && (
                <div className="flex items-center justify-between gap-2">
                  <span className="inline-flex items-center gap-1.5 whitespace-nowrap text-slate-400">
                    <span className="h-2 w-2 shrink-0 rounded-full bg-[#818CF8]" />
                    Limit
                  </span>
                  <span className="kd-num whitespace-nowrap font-mono text-slate-300">
                    {formatCores(overview.cpu_limit_millis)} ({cpuLimPct}%)
                  </span>
                </div>
              )}
              <div className="flex items-center justify-between gap-2 border-t border-slate-800 pt-1.5">
                <span className="text-slate-400">{usageView ? "总容量" : "可分配"}</span>
                <span className="kd-num font-mono text-slate-300">
                  {formatCores(usageView ? overview.cpu_capacity_millis : overview.cpu_allocatable_millis)}
                </span>
              </div>
            </div>
          </div>
        </div>

        {/* Memory Donut */}
        <div className="kd-surface rounded-xl p-4">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-2 text-xs font-semibold text-white">
              <HardDrive className="h-3.5 w-3.5 text-sky-500" aria-hidden="true" />
              内存资源水位
            </div>
            <span className="font-mono text-[11px] text-slate-400">
              总量 {formatBytes(overview.memory_capacity_bytes)}
            </span>
          </div>
          <div className="mt-3 flex items-center gap-4">
            <div className="relative h-28 w-28 shrink-0">
              <ResponsiveContainer width="100%" height="100%">
                <PieChart>
                  <Pie
                    data={memPie}
                    dataKey="value"
                    nameKey="name"
                    cx="50%"
                    cy="50%"
                    innerRadius={37}
                    outerRadius={50}
                    startAngle={90}
                    endAngle={-270}
                    strokeWidth={0}
                    isAnimationActive={false}
                  >
                    {memPie.map((entry, idx) => (
                      <Cell key={idx} fill={entry.color} />
                    ))}
                  </Pie>
                  <Tooltip
                    contentStyle={TOOLTIP_STYLE}
                    formatter={(_v, name, item) => [item?.payload?.raw ?? "", String(name)]}
                  />
                </PieChart>
              </ResponsiveContainer>
              <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center">
                <span className="kd-num font-mono text-sm font-semibold text-white">
                  {usageView ? (overview.memory_usage_pct ?? 0).toFixed(1) : memReqPct}%
                </span>
                <span className="text-[10px] text-slate-400">{usageView ? "实时" : "已申请"}</span>
              </div>
            </div>
            <div className="min-w-0 flex-1 space-y-2 text-xs">
              <div className="flex items-center justify-between gap-2">
                <span className="inline-flex items-center gap-1.5 text-slate-400">
                  <span className="h-2 w-2 rounded-full bg-[#0EA5E9]" />
                  {usageView ? "Usage" : "Request"}
                </span>
                <span className="kd-num font-mono font-medium text-white">
                  {formatBytes(usageView ? overview.memory_usage_bytes ?? 0 : memReq)}
                </span>
              </div>
              {!usageView && (
                <div className="flex items-center justify-between gap-2">
                  <span className="inline-flex items-center gap-1.5 whitespace-nowrap text-slate-400">
                    <span className="h-2 w-2 shrink-0 rounded-full bg-[#38BDF8]" />
                    Limit
                  </span>
                  <span className="kd-num whitespace-nowrap font-mono text-slate-300">
                    {formatBytes(overview.memory_limit_bytes)} ({memLimPct}%)
                  </span>
                </div>
              )}
              <div className="flex items-center justify-between gap-2 border-t border-slate-800 pt-1.5">
                <span className="text-slate-400">{usageView ? "总容量" : "可分配"}</span>
                <span className="kd-num font-mono text-slate-300">
                  {formatBytes(usageView ? overview.memory_capacity_bytes : overview.memory_allocatable_bytes)}
                </span>
              </div>
            </div>
          </div>
        </div>

        {/* Pod Phase Donut */}
        <div className="kd-surface rounded-xl p-4">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-2 text-xs font-semibold text-white">
              <Box className="h-3.5 w-3.5 text-emerald-500" aria-hidden="true" />
              Pod 状态与容量
            </div>
            <span className="font-mono text-[11px] text-slate-400">
              {overview.pod_total}/{podCap} ({podCapPct}%)
            </span>
          </div>
          <div className="mt-3 flex items-center gap-4">
            <div className="relative h-28 w-28 shrink-0">
              <ResponsiveContainer width="100%" height="100%">
                <PieChart>
                  <Pie
                    data={podPie}
                    dataKey="value"
                    nameKey="name"
                    cx="50%"
                    cy="50%"
                    innerRadius={37}
                    outerRadius={50}
                    startAngle={90}
                    endAngle={-270}
                    strokeWidth={0}
                    isAnimationActive={false}
                    onClick={(entry) => {
                      const abnormal = entry?.name === "Pending" || entry?.name === "Failed";
                      onJumpWorkloads({ subTab: "pods", onlyUnhealthy: abnormal });
                    }}
                  >
                    {podPie.map((entry, idx) => (
                      <Cell key={idx} fill={entry.color} className="cursor-pointer" />
                    ))}
                  </Pie>
                  <Tooltip contentStyle={TOOLTIP_STYLE} />
                </PieChart>
              </ResponsiveContainer>
              <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center">
                <span className="kd-num font-mono text-sm font-semibold text-white">
                  {overview.pod_running}/{overview.pod_total}
                </span>
                <span className="text-[10px] text-emerald-400">Running</span>
              </div>
            </div>
            <div className="min-w-0 flex-1 space-y-1.5 text-xs">
              <button
                type="button"
                onClick={() => onJumpWorkloads({ subTab: "pods", onlyUnhealthy: false })}
                className="flex w-full items-center justify-between rounded-md px-1.5 py-0.5 transition hover:bg-slate-800/60"
              >
                <span className="inline-flex items-center gap-1.5 text-slate-300">
                  <span className="h-2 w-2 rounded-full bg-emerald-500" />
                  Running
                </span>
                <span className="kd-num font-mono font-medium text-emerald-400">{overview.pod_running}</span>
              </button>
              <button
                type="button"
                onClick={() => onJumpWorkloads({ subTab: "pods", onlyUnhealthy: true })}
                className="flex w-full items-center justify-between rounded-md px-1.5 py-0.5 transition hover:bg-slate-800/60"
              >
                <span className="inline-flex items-center gap-1.5 text-slate-300">
                  <span className="h-2 w-2 rounded-full bg-amber-500" />
                  Pending
                </span>
                <span
                  className={`kd-num font-mono font-medium ${
                    overview.pod_pending > 0 ? "text-amber-300" : "text-slate-400"
                  }`}
                >
                  {overview.pod_pending}
                </span>
              </button>
              <button
                type="button"
                onClick={() => onJumpWorkloads({ subTab: "pods", onlyUnhealthy: true })}
                className="flex w-full items-center justify-between rounded-md px-1.5 py-0.5 transition hover:bg-slate-800/60"
              >
                <span className="inline-flex items-center gap-1.5 text-slate-300">
                  <span className="h-2 w-2 rounded-full bg-rose-500" />
                  Failed
                </span>
                <span
                  className={`kd-num font-mono font-medium ${
                    overview.pod_failed > 0 ? "text-rose-300" : "text-slate-400"
                  }`}
                >
                  {overview.pod_failed}
                </span>
              </button>
              <div className="flex items-center justify-between border-t border-slate-800 px-1.5 pt-1.5 text-[11px] text-slate-400">
                <span>告警事件</span>
                <span
                  className={`kd-num font-mono ${
                    overview.warning_events > 0 ? "text-amber-300" : "text-emerald-400"
                  }`}
                >
                  {overview.warning_events}
                </span>
              </div>
            </div>
          </div>
        </div>
      </div>

      {/* Row 2: Live Telemetry Area Chart + Top Namespaces Bar Chart */}
      <div className="grid gap-4 lg:grid-cols-12">
        <div className="kd-surface rounded-xl p-4 lg:col-span-7">
          <div className="mb-3 flex flex-wrap items-start justify-between gap-2">
            <div>
              <div className="flex flex-wrap items-center gap-2 text-xs font-semibold text-white">
                <Activity className="h-3.5 w-3.5 text-blue-500" aria-hidden="true" />
                <span>{usageView ? "实时资源使用率趋势 (%)" : "实时资源申请率趋势 (%)"}</span>
                <span className="inline-flex items-center gap-1 rounded-full border border-emerald-500/25 bg-emerald-500/10 px-2 py-0.25 text-[10px] font-medium text-emerald-300">
                  <span
                    className={`h-1.5 w-1.5 rounded-full bg-emerald-400 ${
                      autoRefresh ? "animate-pulse" : ""
                    }`}
                  />
                  {autoRefresh ? "10s 采样" : "已暂停"}
                </span>
              </div>
              <div className="mt-1 flex flex-wrap items-center gap-3 text-[11px] text-slate-400">
                <span className="inline-flex items-center gap-1.5">
                  <span className="h-0.5 w-3 rounded bg-[#2563EB]" />
                  {usageView ? "CPU 使用率" : "CPU 申请率"}
                </span>
                <span className="inline-flex items-center gap-1.5">
                  <span className="h-0.5 w-3 rounded bg-[#0EA5E9]" />
                  {usageView ? "内存使用率" : "内存申请率"}
                </span>
                <span className="inline-flex items-center gap-1.5">
                  <span className="h-0.5 w-3 rounded bg-[#10B981]" />
                  Pod 槽位占比
                </span>
                <span className="font-mono text-[10px] text-slate-500">({history.length} 样本)</span>
              </div>
            </div>
            <button
              type="button"
              onClick={onToggleAutoRefresh}
              className="inline-flex h-7 items-center gap-1 rounded-lg border border-slate-700 bg-slate-900/60 px-2.5 text-[11px] font-medium text-slate-300 transition hover:text-white"
            >
              {autoRefresh ? (
                <>
                  <Pause className="h-3 w-3" aria-hidden="true" />
                  暂停
                </>
              ) : (
                <>
                  <Play className="h-3 w-3" aria-hidden="true" />
                  恢复
                </>
              )}
            </button>
          </div>

          <div className="h-52 w-full">
            <ResponsiveContainer width="100%" height="100%">
              <AreaChart data={trendData} margin={{ top: 8, right: 12, left: -16, bottom: 0 }}>
                <defs>
                  <linearGradient id="kdCpuGrad" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="5%" stopColor="#2563EB" stopOpacity={0.22} />
                    <stop offset="95%" stopColor="#2563EB" stopOpacity={0.01} />
                  </linearGradient>
                  <linearGradient id="kdMemGrad" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="5%" stopColor="#0EA5E9" stopOpacity={0.18} />
                    <stop offset="95%" stopColor="#0EA5E9" stopOpacity={0.01} />
                  </linearGradient>
                </defs>
                <CartesianGrid strokeDasharray="3 3" stroke="var(--kd-chart-grid)" vertical={false} />
                <XAxis
                  dataKey="label"
                  tick={{ fontSize: 10, fill: "var(--kd-fg-muted)" }}
                  axisLine={{ stroke: "var(--kd-border)" }}
                  tickLine={false}
                />
                <YAxis
                  domain={[0, (maxVal: number) => Math.max(25, Math.ceil(maxVal / 10) * 10 + 10)]}
                  tick={{ fontSize: 10, fill: "var(--kd-fg-muted)" }}
                  axisLine={false}
                  tickLine={false}
                  unit="%"
                />
                <Tooltip
                  contentStyle={TOOLTIP_STYLE}
                  labelStyle={TOOLTIP_LABEL_STYLE}
                  formatter={(value, name) => [`${value}%`, String(name)]}
                />
                <Area
                  type="monotone"
                  dataKey={(point: ClusterMetricPoint) =>
                    usageView
                      ? point.metrics_available
                        ? point.cpu_usage_pct ?? null
                        : null
                      : point.cpu_request_pct
                  }
                  name={usageView ? "CPU 使用率" : "CPU 申请率"}
                  dot={trendData.length <= 2}
                  stroke="#2563EB"
                  strokeWidth={2}
                  fill="url(#kdCpuGrad)"
                  isAnimationActive={false}
                />
                <Area
                  type="monotone"
                  dataKey={(point: ClusterMetricPoint) =>
                    usageView
                      ? point.metrics_available
                        ? point.memory_usage_pct ?? null
                        : null
                      : point.memory_request_pct
                  }
                  name={usageView ? "内存使用率" : "内存申请率"}
                  stroke="#0EA5E9"
                  strokeWidth={2}
                  strokeDasharray="5 3"
                  fill="url(#kdMemGrad)"
                  isAnimationActive={false}
                />
                <Area
                  type="monotone"
                  dataKey="pod_usage_pct"
                  name="Pod 槽位占比"
                  stroke="#10B981"
                  strokeWidth={1.75}
                  strokeDasharray="2 2"
                  fill="none"
                  isAnimationActive={false}
                />
              </AreaChart>
            </ResponsiveContainer>
          </div>
        </div>

        {/* Top Namespaces Horizontal Bar Chart */}
        <div className="kd-surface rounded-xl p-4 lg:col-span-5">
          <div className="mb-3 flex flex-wrap items-start justify-between gap-2">
            <div>
              <div className="flex items-center gap-2 text-xs font-semibold text-white">
                <Server className="h-3.5 w-3.5 text-indigo-400" aria-hidden="true" />
                命名空间资源排行 (Top 6)
              </div>
              <p className="mt-1 text-[11px] text-slate-400">点击条形可下钻该命名空间工作负载</p>
            </div>
            <div className="inline-flex rounded-lg border border-slate-800 bg-slate-900/70 p-0.5 text-[11px]">
              {(
                [
                  { id: "cpu", label: "CPU" },
                  { id: "memory", label: "内存" },
                  { id: "pods", label: "Pods" },
                ] as const
              ).map((m) => (
                <button
                  key={m.id}
                  type="button"
                  onClick={() => setNsMetric(m.id)}
                  className={`rounded-md px-2 py-0.5 font-medium transition ${
                    nsMetric === m.id
                      ? "bg-slate-800 text-white shadow-2xs"
                      : "text-slate-400 hover:text-white"
                  }`}
                >
                  {m.label}
                </button>
              ))}
            </div>
          </div>

          {nsBarData.length === 0 ? (
            <div className="flex h-52 items-center justify-center text-xs text-slate-500">
              暂无命名空间配额数据
            </div>
          ) : (
            <div className="h-52 w-full">
              <ResponsiveContainer width="100%" height="100%">
                <BarChart
                  data={nsBarData}
                  layout="vertical"
                  margin={{ top: 4, right: 16, left: 4, bottom: 0 }}
                >
                  <CartesianGrid strokeDasharray="3 3" stroke="var(--kd-chart-grid)" horizontal={false} />
                  <XAxis
                    type="number"
                    tick={{ fontSize: 10, fill: "var(--kd-fg-muted)" }}
                    axisLine={false}
                    tickLine={false}
                    unit={nsMetric === "cpu" ? "m" : nsMetric === "memory" ? "Mi" : ""}
                  />
                  <YAxis
                    type="category"
                    dataKey="namespace"
                    width={92}
                    tick={{ fontSize: 11, fill: "var(--kd-fg-secondary)" }}
                    axisLine={false}
                    tickLine={false}
                  />
                  <Tooltip
                    contentStyle={TOOLTIP_STYLE}
                    formatter={(_v, _n, item) => [
                      item?.payload?.display ?? "",
                      nsMetric === "pods" ? "Pods" : "Request",
                    ]}
                  />
                  <Bar
                    dataKey="value"
                    radius={[0, 5, 5, 0]}
                    barSize={14}
                    isAnimationActive={false}
                    onClick={(entry) => {
                      const ns = (entry as { payload?: { namespace?: string } })?.payload?.namespace;
                      if (ns) {
                        onJumpWorkloads({ namespace: String(ns) });
                      }
                    }}
                  >
                    {nsBarData.map((entry, idx) => (
                      <Cell
                        key={idx}
                        fill={
                          entry.isSystem ? "#64748B" : nsMetric === "memory" ? "#0EA5E9" : "#2563EB"
                        }
                        className="cursor-pointer"
                      />
                    ))}
                  </Bar>
                </BarChart>
              </ResponsiveContainer>
            </div>
          )}
        </div>
      </div>

      {/* Row 3: 6-Tile Workload Health Matrix */}
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6">
        {workloadTiles.map((tile) => {
          const Icon = tile.icon;
          const ratio = tile.total > 0 ? Math.round((tile.ready / tile.total) * 100) : 100;
          const degraded = tile.total > 0 && tile.ready < tile.total;
          return (
            <button
              key={tile.label}
              type="button"
              onClick={tile.onClick}
              className="kd-surface-interactive group rounded-xl p-3.5 text-left"
            >
              <div className="flex items-center justify-between text-[11px] text-slate-400">
                <span className="truncate font-medium group-hover:text-white">{tile.label}</span>
                <Icon className="h-3.5 w-3.5 shrink-0 text-slate-500 transition group-hover:text-sky-400" />
              </div>
              <div className="kd-num mt-2 flex items-baseline justify-between">
                <span className="font-mono text-base font-semibold text-white">
                  {tile.ready}
                  <span className="text-xs font-normal text-slate-500">/{tile.total}</span>
                </span>
                <span
                  className={`font-mono text-[10px] font-medium ${
                    tile.total === 0
                      ? "text-slate-500"
                      : degraded
                      ? "text-amber-300"
                      : "text-emerald-400"
                  }`}
                >
                  {tile.total === 0 ? "空闲" : degraded ? "待就绪" : "健康"}
                </span>
              </div>
              <div className="mt-2.5 h-1 w-full overflow-hidden rounded-full bg-slate-800">
                <div
                  className="h-full rounded-full transition-all"
                  style={{
                    width: `${tile.total === 0 ? 0 : ratio}%`,
                    backgroundColor: degraded ? "#F59E0B" : tile.accent,
                  }}
                />
              </div>
            </button>
          );
        })}
      </div>
    </div>
  );
}
