"use client";

import React, { useCallback, useEffect, useMemo, useState } from "react";
import {
  Activity,
  AlertTriangle,
  Box,
  Check,
  Copy,
  FileCode2,
  Globe,
  HardDrive,
  Info,
  KeyRound,
  Layers,
  Lock,
  PauseCircle,
  PlayCircle,
  RefreshCw,
  RotateCcw,
  Search,
  Server,
  SlidersHorizontal,
  Terminal,
  Trash2,
  X,
} from "lucide-react";
import { apiFetch } from "@/lib/api";
import {
  API_BASE,
  ClusterConfigMapInfo,
  ClusterDeploymentInfo,
  ClusterEventInfo,
  ClusterIngressInfo,
  ClusterNodeInfo,
  ClusterPVCInfo,
  ClusterPodInfo,
  ClusterSecretInfo,
  ClusterServiceInfo,
} from "@/lib/types";

export type InspectedTarget =
  | { kind: "Node"; data: ClusterNodeInfo }
  | { kind: "Deployment"; data: ClusterDeploymentInfo }
  | { kind: "Pod"; data: ClusterPodInfo }
  | { kind: "Service"; data: ClusterServiceInfo }
  | { kind: "Ingress"; data: ClusterIngressInfo }
  | { kind: "ConfigMap"; data: ClusterConfigMapInfo }
  | { kind: "Secret"; data: ClusterSecretInfo }
  | { kind: "PersistentVolumeClaim"; data: ClusterPVCInfo };

interface Props {
  clusterId: string;
  target: InspectedTarget | null;
  initialTab?: "overview" | "events" | "logs" | "yaml";
  isAdmin: boolean;
  onClose: () => void;
  onToggleCordon: (nodeName: string, unschedulable: boolean) => void;
  onOpenScale: (dep: ClusterDeploymentInfo) => void;
  onRestartDeployment: (dep: ClusterDeploymentInfo) => void;
  onDeletePod: (pod: ClusterPodInfo) => void;
}

function formatCores(millis: number): string {
  if (!millis) return "0m";
  if (millis < 1000) return `${millis}m`;
  return `${(millis / 1000).toFixed(2).replace(/\.?0+$/, "")} Core`;
}

function formatBytes(bytes: number): string {
  if (!bytes) return "0 Mi";
  const gi = bytes / (1024 * 1024 * 1024);
  if (gi >= 1) return `${gi.toFixed(2).replace(/\.?0+$/, "")} Gi`;
  const mi = bytes / (1024 * 1024);
  return `${Math.round(mi)} Mi`;
}

function pct(used: number, total: number): number {
  if (!total || total <= 0) return 0;
  return Math.min(100, Math.round((used / total) * 100));
}

function formatAge(iso?: string): string {
  if (!iso) return "—";
  const ts = new Date(iso).getTime();
  if (Number.isNaN(ts) || ts <= 0) return "—";
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (diffSec < 60) return `${diffSec}s`;
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h`;
  return `${Math.floor(diffSec / 86400)}d`;
}

export default function ClusterInspectorDrawer({
  clusterId,
  target,
  initialTab = "overview",
  isAdmin,
  onClose,
  onToggleCordon,
  onOpenScale,
  onRestartDeployment,
  onDeletePod,
}: Props) {
  const [activeTab, setActiveTab] = useState<"overview" | "events" | "logs" | "yaml">(initialTab);
  const [events, setEvents] = useState<ClusterEventInfo[]>([]);
  const [eventsLoading, setEventsLoading] = useState(false);

  const [yamlText, setYamlText] = useState("");
  const [yamlLoading, setYamlLoading] = useState(false);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);

  const [container, setContainer] = useState("");
  const [tail, setTail] = useState(200);
  const [logFilter, setLogFilter] = useState("");
  const [logs, setLogs] = useState("");
  const [logsLoading, setLogsLoading] = useState(false);

  useEffect(() => {
    if (!target) return;
    setActiveTab(initialTab);
    setEvents([]);
    setYamlText("");
    setLogs("");
    setLogFilter("");
    if (target.kind === "Pod") {
      setContainer(target.data.containers?.[0] || "");
    } else {
      setContainer("");
    }
  }, [target, initialTab]);

  useEffect(() => {
    if (!target) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [target, onClose]);

  const loadEvents = useCallback(async () => {
    if (!target) return;
    setEventsLoading(true);
    try {
      const q = new URLSearchParams({
        object_kind: target.kind,
        object_name: target.data.name,
        limit: "50",
      });
      if (target.kind !== "Node") {
        q.set("namespace", target.data.namespace);
      }
      const res = await apiFetch(`${API_BASE}/clusters/${clusterId}/events?${q.toString()}`);
      const data = await res.json().catch(() => ({}));
      if (res.ok) setEvents(data.events || []);
    } finally {
      setEventsLoading(false);
    }
  }, [clusterId, target]);

  const loadYAML = useCallback(async () => {
    if (!target || (target.kind !== "Deployment" && target.kind !== "Pod")) return;
    setYamlLoading(true);
    try {
      const segment = target.kind === "Deployment" ? "deployments" : "pods";
      const res = await apiFetch(
        `${API_BASE}/clusters/${clusterId}/${segment}/${encodeURIComponent(
          target.data.namespace
        )}/${encodeURIComponent(target.data.name)}/yaml`
      );
      const data = await res.json().catch(() => ({}));
      setYamlText(res.ok ? data.yaml || "" : `# 加载 YAML 失败：${data.error || "未知错误"}`);
    } finally {
      setYamlLoading(false);
    }
  }, [clusterId, target]);

  const loadLogs = useCallback(
    async (cName: string, lines: number) => {
      if (!target || target.kind !== "Pod") return;
      setLogsLoading(true);
      try {
        const q = new URLSearchParams({ tail: String(lines) });
        if (cName) q.set("container", cName);
        const res = await apiFetch(
          `${API_BASE}/clusters/${clusterId}/pods/${encodeURIComponent(
            target.data.namespace
          )}/${encodeURIComponent(target.data.name)}/logs?${q.toString()}`
        );
        const data = await res.json().catch(() => ({}));
        setLogs(
          res.ok
            ? data.logs || "(该容器暂无日志输出)"
            : `读取日志失败：${data.error || "权限不足或容器尚未启动"}`
        );
      } finally {
        setLogsLoading(false);
      }
    },
    [clusterId, target]
  );

  useEffect(() => {
    if (!target) return;
    if (activeTab === "events") void loadEvents();
    if (activeTab === "yaml" && (target.kind === "Deployment" || target.kind === "Pod")) {
      void loadYAML();
    }
    if (activeTab === "logs" && target.kind === "Pod") {
      const c = container || target.data.containers?.[0] || "";
      void loadLogs(c, tail);
    }
  }, [activeTab, target, loadEvents, loadYAML, loadLogs, container, tail]);

  const filteredLogs = useMemo(() => {
    const q = logFilter.trim().toLowerCase();
    if (!q) return logs;
    return logs
      .split("\n")
      .filter((line) => line.toLowerCase().includes(q))
      .join("\n");
  }, [logs, logFilter]);

  if (!target) return null;

  const TitleIcon =
    target.kind === "Node"
      ? Server
      : target.kind === "Deployment"
      ? Layers
      : target.kind === "Pod"
      ? Box
      : target.kind === "Service" || target.kind === "Ingress"
      ? Globe
      : target.kind === "ConfigMap"
      ? FileCode2
      : target.kind === "Secret"
      ? KeyRound
      : HardDrive;

  const tabs: Array<{
    id: "overview" | "events" | "logs" | "yaml";
    label: string;
    icon: React.ComponentType<{ className?: string }>;
  }> = [
    { id: "overview", label: "详情概览", icon: Info },
    { id: "events", label: "关联事件", icon: Activity },
  ];
  if (target.kind === "Pod" && isAdmin) {
    tabs.push({ id: "logs", label: "容器日志", icon: Terminal });
  }
  if (target.kind === "Deployment" || target.kind === "Pod") {
    tabs.push({ id: "yaml", label: "实时 YAML", icon: FileCode2 });
  }

  const handleCopy = (key: string, txt: string) => {
    navigator.clipboard?.writeText(txt);
    setCopiedKey(key);
    setTimeout(() => setCopiedKey(null), 1600);
  };

  return (
    <div className="fixed inset-0 z-50 flex justify-end bg-black/60 backdrop-blur-xs">
      <div className="flex-1" onClick={onClose} />
      <aside
        aria-label="资源详情检查器"
        className="flex h-full w-full max-w-2xl flex-col border-l border-slate-700 bg-[#0d1425] shadow-2xl"
      >
        {/* Drawer Header */}
        <div className="flex items-start justify-between gap-3 border-b border-slate-800 px-5 py-4">
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <span className="inline-flex items-center gap-1 rounded-md bg-sky-500/15 px-2 py-0.5 font-mono text-[10px] font-semibold uppercase text-sky-300">
                <TitleIcon className="h-3 w-3" aria-hidden="true" />
                {target.kind === "PersistentVolumeClaim" ? "PVC" : target.kind}
              </span>
              {target.kind !== "Node" && (
                <span className="rounded bg-slate-800 px-2 py-0.5 font-mono text-[10px] text-slate-400">
                  {target.data.namespace}
                </span>
              )}
            </div>
            <h2 className="mt-1.5 truncate font-mono text-base font-semibold text-white">
              {target.data.name}
            </h2>
          </div>

          <button
            type="button"
            aria-label="关闭检查器"
            onClick={onClose}
            className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </button>
        </div>

        {/* Drawer Tabs + Quick Actions */}
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-800 px-5 py-2.5">
          <div className="flex flex-wrap items-center gap-1">
            {tabs.map((t) => {
              const Icon = t.icon;
              const active = activeTab === t.id;
              return (
                <button
                  key={t.id}
                  type="button"
                  onClick={() => setActiveTab(t.id)}
                  className={`inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1 text-xs font-medium transition ${
                    active
                      ? "bg-sky-500 text-white"
                      : "text-slate-400 hover:bg-slate-800/70 hover:text-white"
                  }`}
                >
                  <Icon className="h-3.5 w-3.5" aria-hidden="true" />
                  {t.label}
                </button>
              );
            })}
          </div>

          {isAdmin && (
            <div className="flex items-center gap-1.5">
              {target.kind === "Node" && (
                <button
                  type="button"
                  onClick={() => onToggleCordon(target.data.name, target.data.unschedulable)}
                  className="inline-flex items-center gap-1 rounded-lg border border-amber-500/40 bg-amber-500/10 px-2.5 py-1 text-[11px] font-medium text-amber-300 hover:bg-amber-500/20"
                >
                  {target.data.unschedulable ? (
                    <>
                      <PlayCircle className="h-3.5 w-3.5" aria-hidden="true" />
                      恢复调度
                    </>
                  ) : (
                    <>
                      <PauseCircle className="h-3.5 w-3.5" aria-hidden="true" />
                      禁止调度
                    </>
                  )}
                </button>
              )}
              {target.kind === "Deployment" && (
                <>
                  <button
                    type="button"
                    onClick={() => onOpenScale(target.data)}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1 text-[11px] text-slate-200 hover:border-sky-500/50 hover:text-sky-300"
                  >
                    <SlidersHorizontal className="h-3 w-3" aria-hidden="true" />
                    扩缩容
                  </button>
                  <button
                    type="button"
                    onClick={() => onRestartDeployment(target.data)}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1 text-[11px] text-slate-200 hover:border-amber-500/50 hover:text-amber-300"
                  >
                    <RotateCcw className="h-3 w-3" aria-hidden="true" />
                    重启
                  </button>
                </>
              )}
              {target.kind === "Pod" && (
                <button
                  type="button"
                  onClick={() => onDeletePod(target.data)}
                  className="inline-flex items-center gap-1 rounded-lg border border-rose-500/40 bg-rose-500/10 px-2.5 py-1 text-[11px] text-rose-300 hover:bg-rose-500/20"
                >
                  <Trash2 className="h-3 w-3" aria-hidden="true" />
                  重建 Pod
                </button>
              )}
            </div>
          )}
        </div>

        {/* Drawer Body */}
        <div className="flex-1 overflow-y-auto p-5 text-xs">
          {/* NODE OVERVIEW */}
          {activeTab === "overview" && target.kind === "Node" && (
            <div className="space-y-4">
              <div className="grid grid-cols-2 gap-3 rounded-xl border border-slate-800 bg-slate-900/50 p-4">
                <div>
                  <div className="text-[10px] text-slate-500">状态</div>
                  <div className="mt-1 font-medium text-emerald-400">
                    {target.data.status} {target.data.unschedulable ? "· 已禁止调度" : "· 可调度"}
                  </div>
                </div>
                <div>
                  <div className="text-[10px] text-slate-500">内网 IP / 架构</div>
                  <div className="mt-1 font-mono text-white">
                    {target.data.internal_ip || "—"} · {target.data.architecture}
                  </div>
                </div>
                <div>
                  <div className="text-[10px] text-slate-500">Kubelet 版本</div>
                  <div className="mt-1 font-mono text-slate-200">{target.data.kubelet_version}</div>
                </div>
                <div>
                  <div className="text-[10px] text-slate-500">操作系统 / 运行时</div>
                  <div className="mt-1 text-slate-200">
                    {target.data.os_image || "—"} · {target.data.container_runtime}
                  </div>
                </div>
              </div>

              <div className="space-y-3 rounded-xl border border-slate-800 bg-slate-900/50 p-4">
                <div className="font-semibold text-white">节点资源分配水位</div>
                <div>
                  <div className="mb-1 flex justify-between font-mono text-[11px]">
                    <span className="text-slate-400">CPU Request</span>
                    <span className="text-white">
                      {formatCores(target.data.cpu_requested_millis)} / {formatCores(target.data.cpu_allocatable_millis)} ({pct(target.data.cpu_requested_millis, target.data.cpu_allocatable_millis)}%)
                    </span>
                  </div>
                  <div className="h-2 w-full overflow-hidden rounded-full bg-slate-800">
                    <div
                      className="h-full rounded-full bg-[#2563eb]"
                      style={{ width: `${pct(target.data.cpu_requested_millis, target.data.cpu_allocatable_millis)}%` }}
                    />
                  </div>
                </div>
                <div>
                  <div className="mb-1 flex justify-between font-mono text-[11px]">
                    <span className="text-slate-400">Memory Request</span>
                    <span className="text-white">
                      {formatBytes(target.data.memory_requested_bytes)} / {formatBytes(target.data.memory_allocatable_bytes)} ({pct(target.data.memory_requested_bytes, target.data.memory_allocatable_bytes)}%)
                    </span>
                  </div>
                  <div className="h-2 w-full overflow-hidden rounded-full bg-slate-800">
                    <div
                      className="h-full rounded-full bg-[#0ea5e9]"
                      style={{ width: `${pct(target.data.memory_requested_bytes, target.data.memory_allocatable_bytes)}%` }}
                    />
                  </div>
                </div>
                <div>
                  <div className="mb-1 flex justify-between font-mono text-[11px]">
                    <span className="text-slate-400">Pods 容量</span>
                    <span className="text-white">
                      {target.data.pod_count} / {target.data.pod_capacity || "—"}
                    </span>
                  </div>
                  <div className="h-2 w-full overflow-hidden rounded-full bg-slate-800">
                    <div
                      className="h-full rounded-full bg-emerald-500"
                      style={{ width: `${pct(target.data.pod_count, target.data.pod_capacity || 110)}%` }}
                    />
                  </div>
                </div>
              </div>

              {target.data.labels && Object.keys(target.data.labels).length > 0 && (
                <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4">
                  <div className="mb-2 font-semibold text-white">节点 Labels</div>
                  <div className="flex flex-wrap gap-1.5">
                    {Object.entries(target.data.labels).map(([k, v]) => (
                      <span
                        key={k}
                        className="rounded border border-slate-800 bg-slate-950 px-2 py-0.5 font-mono text-[10px] text-slate-300"
                      >
                        {k}={v || "true"}
                      </span>
                    ))}
                  </div>
                </div>
              )}
            </div>
          )}

          {/* DEPLOYMENT OVERVIEW */}
          {activeTab === "overview" && target.kind === "Deployment" && (
            <div className="space-y-4">
              <div className="grid grid-cols-2 gap-3 rounded-xl border border-slate-800 bg-slate-900/50 p-4">
                <div>
                  <div className="text-[10px] text-slate-500">副本健康</div>
                  <div className="mt-1 font-mono text-sm font-semibold text-white">
                    {target.data.ready_replicas} / {target.data.desired_replicas} Ready
                  </div>
                </div>
                <div>
                  <div className="text-[10px] text-slate-500">更新策略</div>
                  <div className="mt-1 font-mono text-slate-200">{target.data.strategy}</div>
                </div>
                <div>
                  <div className="text-[10px] text-slate-500">托管来源</div>
                  <div className="mt-1 text-slate-200">
                    {target.data.managed_by_kubedock ? "KubeDock 平台纳管" : "集群原生工作负载"}
                  </div>
                </div>
                <div>
                  <div className="text-[10px] text-slate-500">运行时长</div>
                  <div className="mt-1 font-mono text-slate-200">{formatAge(target.data.created_at)}</div>
                </div>
              </div>

              <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4">
                <div className="mb-2 font-semibold text-white">容器镜像</div>
                <div className="space-y-1.5">
                  {target.data.images.map((img, i) => (
                    <div
                      key={i}
                      className="break-all rounded-lg border border-slate-800 bg-slate-950 px-3 py-2 font-mono text-[11px] text-sky-300"
                    >
                      {img}
                    </div>
                  ))}
                </div>
              </div>

              {target.data.labels && Object.keys(target.data.labels).length > 0 && (
                <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4">
                  <div className="mb-2 font-semibold text-white">Labels</div>
                  <div className="flex flex-wrap gap-1.5">
                    {Object.entries(target.data.labels).map(([k, v]) => (
                      <span
                        key={k}
                        className="rounded border border-slate-800 bg-slate-950 px-2 py-0.5 font-mono text-[10px] text-slate-300"
                      >
                        {k}={v}
                      </span>
                    ))}
                  </div>
                </div>
              )}
            </div>
          )}

          {/* POD OVERVIEW */}
          {activeTab === "overview" && target.kind === "Pod" && (
            <div className="space-y-4">
              {(!target.data.ready || target.data.phase !== "Running") && target.data.diagnosis && (
                <div className="rounded-xl border border-amber-500/40 bg-amber-500/10 p-4">
                  <div className="flex items-start gap-2 text-amber-200">
                    <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-400" aria-hidden="true" />
                    <div>
                      <div className="font-semibold">中文故障诊断：{target.data.diagnosis}</div>
                      {target.data.suggestion && (
                        <p className="mt-1 leading-5 text-amber-200/85">{target.data.suggestion}</p>
                      )}
                    </div>
                  </div>
                </div>
              )}

              <div className="grid grid-cols-2 gap-3 rounded-xl border border-slate-800 bg-slate-900/50 p-4">
                <div>
                  <div className="text-[10px] text-slate-500">运行阶段 / 就绪</div>
                  <div className="mt-1 font-mono font-medium text-white">
                    {target.data.reason || target.data.phase} ({target.data.ready_count})
                  </div>
                </div>
                <div>
                  <div className="text-[10px] text-slate-500">重启次数</div>
                  <div className="mt-1 font-mono text-white">{target.data.restarts} 次</div>
                </div>
                <div>
                  <div className="text-[10px] text-slate-500">调度节点</div>
                  <div className="mt-1 font-mono text-slate-200">{target.data.node_name || "未调度"}</div>
                </div>
                <div>
                  <div className="text-[10px] text-slate-500">Pod IP / 时长</div>
                  <div className="mt-1 font-mono text-slate-200">
                    {target.data.pod_ip || "—"} · {formatAge(target.data.created_at)}
                  </div>
                </div>
                <div>
                  <div className="text-[10px] text-slate-500">CPU Request / Limit</div>
                  <div className="mt-1 font-mono text-slate-200">
                    {formatCores(target.data.cpu_request_millis)} / {formatCores(target.data.cpu_limit_millis || 0)}
                  </div>
                </div>
                <div>
                  <div className="text-[10px] text-slate-500">内存 Request / Limit</div>
                  <div className="mt-1 font-mono text-slate-200">
                    {formatBytes(target.data.memory_request_bytes)} / {formatBytes(target.data.memory_limit_bytes || 0)}
                  </div>
                </div>
              </div>

              <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4">
                <div className="mb-2 font-semibold text-white">容器列表与镜像</div>
                <div className="space-y-2">
                  {target.data.containers.map((c, idx) => (
                    <div
                      key={c}
                      className="rounded-lg border border-slate-800 bg-slate-950 p-2.5 font-mono text-[11px]"
                    >
                      <div className="font-semibold text-white">{c}</div>
                      <div className="mt-0.5 break-all text-sky-300">{target.data.images[idx] || "—"}</div>
                    </div>
                  ))}
                </div>
              </div>

              {target.data.labels && Object.keys(target.data.labels).length > 0 && (
                <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4">
                  <div className="mb-2 font-semibold text-white">Pod Labels</div>
                  <div className="flex flex-wrap gap-1.5">
                    {Object.entries(target.data.labels).map(([k, v]) => (
                      <span
                        key={k}
                        className="rounded border border-slate-800 bg-slate-950 px-2 py-0.5 font-mono text-[10px] text-slate-300"
                      >
                        {k}={v}
                      </span>
                    ))}
                  </div>
                </div>
              )}
            </div>
          )}

          {/* SERVICE OVERVIEW */}
          {activeTab === "overview" && target.kind === "Service" && (
            <div className="space-y-4">
              <div className="grid grid-cols-2 gap-3 rounded-xl border border-slate-800 bg-slate-900/50 p-4">
                <div>
                  <div className="text-[10px] text-slate-500">服务类型</div>
                  <div className="mt-1 font-mono font-semibold text-white">{target.data.type}</div>
                </div>
                <div>
                  <div className="text-[10px] text-slate-500">Cluster IP</div>
                  <div className="mt-1 font-mono text-white">{target.data.cluster_ip || "None (Headless)"}</div>
                </div>
                <div className="col-span-2">
                  <div className="text-[10px] text-slate-500">端口映射</div>
                  <div className="mt-1 flex flex-wrap gap-1.5">
                    {target.data.ports.length === 0 ? (
                      <span className="text-slate-500">—</span>
                    ) : (
                      target.data.ports.map((port, idx) => (
                        <span
                          key={idx}
                          className="rounded border border-slate-800 bg-slate-950 px-2 py-0.5 font-mono text-[11px] text-sky-300"
                        >
                          {port}
                        </span>
                      ))
                    )}
                  </div>
                </div>
              </div>

              <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4">
                <div className="mb-2 font-semibold text-white">流量选择器 (Selector)</div>
                {target.data.selector && Object.keys(target.data.selector).length > 0 ? (
                  <div className="flex flex-wrap gap-1.5">
                    {Object.entries(target.data.selector).map(([k, v]) => (
                      <span
                        key={k}
                        className="rounded border border-slate-800 bg-slate-950 px-2 py-0.5 font-mono text-[10px] text-slate-300"
                      >
                        {k}={v}
                      </span>
                    ))}
                  </div>
                ) : (
                  <div className="text-slate-500">未配置 Selector（外部或手动 Endpoints）</div>
                )}
              </div>
            </div>
          )}

          {/* INGRESS OVERVIEW */}
          {activeTab === "overview" && target.kind === "Ingress" && (
            <div className="space-y-4">
              <div className="grid grid-cols-2 gap-3 rounded-xl border border-slate-800 bg-slate-900/50 p-4">
                <div>
                  <div className="text-[10px] text-slate-500">Ingress Class</div>
                  <div className="mt-1 font-mono text-white">{target.data.class_name || "default"}</div>
                </div>
                <div>
                  <div className="text-[10px] text-slate-500">HTTPS / TLS 加密</div>
                  <div className="mt-1 font-medium text-emerald-400">
                    {target.data.tls ? "已开启 TLS 证书" : "仅 HTTP 访问"}
                  </div>
                </div>
              </div>

              <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4">
                <div className="mb-2 font-semibold text-white">域名与转发规则</div>
                <div className="space-y-2">
                  {(target.data.paths.length ? target.data.paths : target.data.hosts).map((rule, idx) => (
                    <div
                      key={idx}
                      className="rounded-lg border border-slate-800 bg-slate-950 px-3 py-2 font-mono text-[11px] text-sky-300"
                    >
                      {rule}
                    </div>
                  ))}
                </div>
              </div>
            </div>
          )}

          {/* CONFIGMAP OVERVIEW */}
          {activeTab === "overview" && target.kind === "ConfigMap" && (
            <div className="space-y-3">
              <div className="flex items-center justify-between text-slate-400">
                <span>共 {target.data.data_keys.length} 项配置键值</span>
                <span className="font-mono text-[11px]">创建于 {formatAge(target.data.created_at)} 前</span>
              </div>
              {target.data.data_keys.length === 0 ? (
                <div className="rounded-xl border border-dashed border-slate-800 py-8 text-center text-slate-500">
                  空 ConfigMap，暂无数据项
                </div>
              ) : (
                target.data.data_keys.map((k) => {
                  const val = target.data.data?.[k] ?? "";
                  return (
                    <div key={k} className="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/50">
                      <div className="flex items-center justify-between border-b border-slate-800 px-3.5 py-2">
                        <span className="font-mono font-semibold text-sky-300">{k}</span>
                        <button
                          type="button"
                          onClick={() => handleCopy(k, val)}
                          className="inline-flex items-center gap-1 rounded border border-slate-700 px-2 py-0.5 text-[10px] text-slate-300 hover:bg-slate-800"
                        >
                          {copiedKey === k ? (
                            <>
                              <Check className="h-3 w-3 text-emerald-400" />
                              已复制
                            </>
                          ) : (
                            <>
                              <Copy className="h-3 w-3" />
                              复制值
                            </>
                          )}
                        </button>
                      </div>
                      <pre className="max-h-60 overflow-auto bg-[#070b14] p-3 font-mono text-[11px] leading-5 text-slate-200 whitespace-pre-wrap break-all">
                        {val || "(空字符串)"}
                      </pre>
                    </div>
                  );
                })
              )}
            </div>
          )}

          {/* SECRET OVERVIEW (REDACTED) */}
          {activeTab === "overview" && target.kind === "Secret" && (
            <div className="space-y-4">
              <div className="flex items-start gap-2.5 rounded-xl border border-emerald-500/30 bg-emerald-500/10 p-3.5 text-emerald-200">
                <Lock className="mt-0.5 h-4 w-4 shrink-0 text-emerald-400" aria-hidden="true" />
                <div>
                  <div className="font-semibold">安全脱敏保护已生效</div>
                  <p className="mt-0.5 text-[11px] opacity-85">
                    为防止敏感密钥通过控制台或浏览器日志泄露，KubeDock 仅展示 Secret 元信息与键名，永不回显密文明文。
                  </p>
                </div>
              </div>

              <div className="grid grid-cols-2 gap-3 rounded-xl border border-slate-800 bg-slate-900/50 p-4">
                <div>
                  <div className="text-[10px] text-slate-500">Secret 类型</div>
                  <div className="mt-1 font-mono text-white">{target.data.type}</div>
                </div>
                <div>
                  <div className="text-[10px] text-slate-500">键数量 / 时长</div>
                  <div className="mt-1 font-mono text-white">
                    {target.data.key_count} Keys · {formatAge(target.data.created_at)}
                  </div>
                </div>
              </div>

              <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4">
                <div className="mb-2 font-semibold text-white">包含的 Key 列表</div>
                <div className="space-y-1.5">
                  {target.data.data_keys.length === 0 ? (
                    <div className="text-slate-500">(无键值)</div>
                  ) : (
                    target.data.data_keys.map((k) => (
                      <div
                        key={k}
                        className="flex items-center justify-between rounded-lg border border-slate-800 bg-slate-950 px-3 py-2 font-mono text-[11px]"
                      >
                        <span className="text-slate-200">{k}</span>
                        <span className="text-slate-500">••••••••••••</span>
                      </div>
                    ))
                  )}
                </div>
              </div>
            </div>
          )}

          {/* PVC OVERVIEW */}
          {activeTab === "overview" && target.kind === "PersistentVolumeClaim" && (
            <div className="space-y-4">
              <div className="grid grid-cols-2 gap-3 rounded-xl border border-slate-800 bg-slate-900/50 p-4">
                <div>
                  <div className="text-[10px] text-slate-500">绑定状态</div>
                  <div className="mt-1 font-medium text-emerald-400">{target.data.status}</div>
                </div>
                <div>
                  <div className="text-[10px] text-slate-500">存储容量</div>
                  <div className="mt-1 font-mono text-sm font-semibold text-white">
                    {target.data.capacity || "—"}
                  </div>
                </div>
                <div>
                  <div className="text-[10px] text-slate-500">StorageClass</div>
                  <div className="mt-1 font-mono text-slate-200">{target.data.storage_class || "default"}</div>
                </div>
                <div>
                  <div className="text-[10px] text-slate-500">绑定 PV 名称</div>
                  <div className="mt-1 truncate font-mono text-slate-200">{target.data.volume_name || "待分配"}</div>
                </div>
                <div className="col-span-2">
                  <div className="text-[10px] text-slate-500">访问模式 (Access Modes)</div>
                  <div className="mt-1 flex flex-wrap gap-1.5">
                    {target.data.access_modes.map((m) => (
                      <span
                        key={m}
                        className="rounded border border-slate-800 bg-slate-950 px-2 py-0.5 font-mono text-[11px] text-sky-300"
                      >
                        {m}
                      </span>
                    ))}
                  </div>
                </div>
              </div>
            </div>
          )}

          {/* EVENTS TAB */}
          {activeTab === "events" && (
            <div className="space-y-3">
              <div className="flex items-center justify-between">
                <span className="text-slate-400">
                  仅展示与 {target.kind}/{target.data.name} 关联的实时事件
                </span>
                <button
                  type="button"
                  onClick={loadEvents}
                  className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1 text-[11px] text-slate-300 hover:bg-slate-800"
                >
                  <RefreshCw className={`h-3 w-3 ${eventsLoading ? "animate-spin" : ""}`} />
                  刷新
                </button>
              </div>
              {eventsLoading ? (
                <div className="py-10 text-center text-slate-500">正在加载关联事件...</div>
              ) : events.length === 0 ? (
                <div className="rounded-xl border border-dashed border-slate-800 py-10 text-center text-slate-500">
                  该资源近期暂无 Kubernetes 事件
                </div>
              ) : (
                <div className="space-y-2">
                  {events.map((ev, i) => (
                    <div
                      key={`${ev.reason}-${i}`}
                      className="rounded-xl border border-slate-800 bg-slate-900/50 p-3"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex items-center gap-2">
                          <span
                            className={`rounded-full px-2 py-0.5 text-[10px] font-medium ${
                              ev.type === "Warning"
                                ? "bg-amber-500/15 text-amber-300"
                                : "bg-slate-800 text-slate-300"
                            }`}
                          >
                            {ev.type}
                          </span>
                          <span className="font-mono font-semibold text-white">{ev.reason}</span>
                        </div>
                        <span className="font-mono text-[10px] text-slate-500">
                          ×{ev.count} · {formatAge(ev.last_timestamp)} 前
                        </span>
                      </div>
                      <div className="mt-1.5 font-mono text-[11px] text-slate-300">{ev.message}</div>
                      {ev.diagnosis && (
                        <div className="mt-1 text-[11px] text-sky-300">中文解读：{ev.diagnosis}</div>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}

          {/* LOGS TAB (POD ONLY) */}
          {activeTab === "logs" && target.kind === "Pod" && (
            <div className="flex h-full flex-col gap-3">
              <div className="flex flex-wrap items-center gap-2">
                {target.data.containers.length > 1 && (
                  <select
                    value={container}
                    onChange={(e) => setContainer(e.target.value)}
                    className="rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-white"
                  >
                    {target.data.containers.map((c) => (
                      <option key={c} value={c}>
                        容器: {c}
                      </option>
                    ))}
                  </select>
                )}
                <select
                  value={tail}
                  onChange={(e) => setTail(Number(e.target.value))}
                  className="rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-white"
                >
                  <option value={100}>最近 100 行</option>
                  <option value={200}>最近 200 行</option>
                  <option value={500}>最近 500 行</option>
                </select>
                <div className="relative min-w-[160px] flex-1">
                  <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-slate-500" />
                  <input
                    value={logFilter}
                    onChange={(e) => setLogFilter(e.target.value)}
                    placeholder="过滤日志关键词..."
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 py-1.5 pl-8 pr-3 text-xs text-white"
                  />
                </div>
                <button
                  type="button"
                  onClick={() => loadLogs(container, tail)}
                  className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1.5 text-xs text-slate-300 hover:bg-slate-800"
                >
                  <RefreshCw className={`h-3.5 w-3.5 ${logsLoading ? "animate-spin" : ""}`} />
                  刷新
                </button>
              </div>
              <pre className="min-h-[380px] flex-1 overflow-auto rounded-xl border border-slate-800 bg-[#070b14] p-4 font-mono text-[11px] leading-5 text-emerald-200">
                {logsLoading ? "正在读取实时容器日志..." : filteredLogs || "(无匹配日志行)"}
              </pre>
            </div>
          )}

          {/* YAML TAB */}
          {activeTab === "yaml" && (target.kind === "Deployment" || target.kind === "Pod") && (
            <div className="flex h-full flex-col gap-3">
              <div className="flex items-center justify-between">
                <span className="text-slate-400">已自动剔除 managedFields 冗余元数据</span>
                <button
                  type="button"
                  onClick={() => handleCopy("__yaml__", yamlText)}
                  className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1 text-[11px] text-slate-200 hover:bg-slate-800"
                >
                  {copiedKey === "__yaml__" ? (
                    <>
                      <Check className="h-3.5 w-3.5 text-emerald-400" />
                      已复制
                    </>
                  ) : (
                    <>
                      <Copy className="h-3.5 w-3.5" />
                      复制 YAML
                    </>
                  )}
                </button>
              </div>
              <pre className="min-h-[400px] flex-1 overflow-auto rounded-xl border border-slate-800 bg-[#070b14] p-4 font-mono text-[11px] leading-5 text-slate-200">
                {yamlLoading ? "正在拉取实时 YAML..." : yamlText}
              </pre>
            </div>
          )}
        </div>
      </aside>
    </div>
  );
}
