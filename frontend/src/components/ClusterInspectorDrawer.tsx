"use client";

import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Activity,
  AlertCircle,
  AlertTriangle,
  Box,
  Check,
  Clock,
  Copy,
  Download,
  Edit3,
  FileCode2,
  Globe,
  HardDrive,
  History,
  Info,
  KeyRound,
  Layers,
  Lock,
  PauseCircle,
  PlayCircle,
  Plus,
  Radio,
  RefreshCw,
  RotateCcw,
  Save,
  ScrollText,
  Search,
  Server,
  ShieldCheck,
  Terminal,
  Trash2,
  X,
} from "lucide-react";
import { ScaleButton } from "./DeploymentScale";
import { getActionDecision, canApplyKind, hasGlobalPermission, systemNamespaces } from "@/lib/clusterPermissions";
import PodExecTerminal from "@/components/PodExecTerminal";
import { apiFetch } from "@/lib/api";
import {
  API_BASE,
  ClusterConfigMapInfo,
  ClusterPermissionSummary,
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
  initialTab?: "overview" | "events" | "logs" | "terminal" | "yaml";
  clusterPerms?: ClusterPermissionSummary | null;
  onClose: () => void;
  onToggleCordon: (nodeName: string, unschedulable: boolean) => void;
  onOpenScale: (dep: ClusterDeploymentInfo) => void;
  onRestartDeployment: (dep: ClusterDeploymentInfo) => void;
  onDeletePod: (pod: ClusterPodInfo) => void;
  onResourceMutated: (message: string, closeDrawer?: boolean) => void;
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
  clusterPerms,
  onClose,
  onToggleCordon,
  onOpenScale,
  onRestartDeployment,
  onDeletePod,
  onResourceMutated,
}: Props) {
  const [activeTab, setActiveTab] = useState<"overview" | "events" | "logs" | "terminal" | "yaml">(initialTab);
  const [events, setEvents] = useState<ClusterEventInfo[]>([]);
  const [eventsLoading, setEventsLoading] = useState(false);

  // YAML viewer + online editor
  const [yamlText, setYamlText] = useState("");
  const [yamlEditing, setYamlEditing] = useState(false);
  const [yamlSaving, setYamlSaving] = useState(false);
  const [yamlLoading, setYamlLoading] = useState(false);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);

  // ConfigMap inline editor
  const [cmEditing, setCmEditing] = useState(false);
  const [cmRows, setCmRows] = useState<Array<{ key: string; value: string }>>([]);
  const [cmSaving, setCmSaving] = useState(false);

  // Secret incremental patch editor
  const [secNewKey, setSecNewKey] = useState("");
  const [secNewVal, setSecNewVal] = useState("");
  const [secSaving, setSecSaving] = useState(false);

  // Safe typed-name Delete confirmation
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [deleteConfirmName, setDeleteConfirmName] = useState("");
  const [deleting, setDeleting] = useState(false);

  // Drawer inline error banner
  const [drawerErr, setDrawerErr] = useState("");

  // Pod real-time streaming logs
  const [container, setContainer] = useState("");
  const [tail, setTail] = useState(200);
  const [followLogs, setFollowLogs] = useState(true);
  const [previousLogs, setPreviousLogs] = useState(false);
  const [showTimestamps, setShowTimestamps] = useState(false);
  const [autoScrollLogs, setAutoScrollLogs] = useState(true);
  const [logFilter, setLogFilter] = useState("");
  const [logLines, setLogLines] = useState<string[]>([]);
  const [logStreamState, setLogStreamState] = useState<"idle" | "streaming" | "eof" | "error">("idle");
  const [logError, setLogError] = useState("");
  const [logReconnectKey, setLogReconnectKey] = useState(0);
  const logViewportRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!target) return;
    setActiveTab(initialTab);
    setEvents([]);
    setYamlText("");
    setYamlEditing(false);
    setCmEditing(false);
    setDeleteOpen(false);
    setDeleteConfirmName("");
    setDrawerErr("");
    setSecNewKey("");
    setSecNewVal("");
    setLogLines([]);
    setLogError("");
    setLogStreamState("idle");
    setLogFilter("");
    setPreviousLogs(false);
    setFollowLogs(target.kind === "Pod" ? target.data.phase === "Running" : false);
    if (target.kind === "Pod") {
      setContainer(target.data.containers?.[0] || "");
    } else {
      setContainer("");
    }
    if (target.kind === "ConfigMap") {
      setCmRows(
        target.data.data_keys.map((k) => ({ key: k, value: target.data.data?.[k] ?? "" }))
      );
    }
  }, [target, initialTab]);

  useEffect(() => {
    if (!target) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.defaultPrevented || activeTab === "terminal") return;
      if (document.querySelector("dialog[open]")) return;
      if (deleteOpen) {
        setDeleteOpen(false);
        return;
      }
      if (yamlEditing || cmEditing) {
        setDrawerErr("编辑中的草稿已保留，请使用编辑区的保存或取消按钮。");
        return;
      }
      if (e.target instanceof Element && e.target.closest("input, textarea, select, [contenteditable], .xterm")) return;
      onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [target, onClose, activeTab, deleteOpen, yamlEditing, cmEditing]);

  const namespace = target && target.kind !== "Node" ? target.data.namespace : "";
  const allowed = (action: string) => getActionDecision(clusterPerms, namespace, action).decision === "allow";
  const scale = getActionDecision(clusterPerms, namespace, "resource:scale");
  const canRestart = allowed("resource:restart");
  const canCordon = hasGlobalPermission(clusterPerms, "cluster:node_cordon");
  const canDeletePod = allowed("resource:delete_pod");
  const canRead = allowed("resource:read");
  const canLogs = allowed("resource:logs");
  const runningPod = target?.kind === "Pod" && target.data.phase === "Running";
  const canExec = runningPod && allowed("resource:exec");
  const supportsYAML = canRead && target !== null && target.kind !== "Node" && target.kind !== "Secret";

  const isProtected =
    target !== null &&
    target.kind !== "Node" &&
    (systemNamespaces.has(target.data.namespace) ||
      (target.kind === "Service" &&
        target.data.namespace === "default" &&
        target.data.name === "kubernetes"));

  const canApply = !!target && !isProtected && canApplyKind(clusterPerms, namespace, target.kind);
  const canRotate = allowed("resource:secret_rotate") && !isProtected;
  const canEditConfig = allowed("resource:configmap_write") && !isProtected;
  const canDeleteResource =
    allowed("resource:delete") &&
    !isProtected &&
    target !== null &&
    target.kind !== "Node" &&
    target.kind !== "Pod";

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
    if (!target || target.kind === "Node" || target.kind === "Secret") return;
    setYamlLoading(true);
    try {
      const res = await apiFetch(
        `${API_BASE}/clusters/${clusterId}/resources/${encodeURIComponent(target.kind)}/${encodeURIComponent(
          target.data.namespace
        )}/${encodeURIComponent(target.data.name)}/yaml`
      );
      const data = await res.json().catch(() => ({}));
      setYamlText(res.ok ? data.yaml || "" : `# 加载 YAML 失败：${data.error || "未知错误"}`);
    } finally {
      setYamlLoading(false);
    }
  }, [clusterId, target]);

  useEffect(() => {
    if (!target) return;
    if (activeTab === "events") void loadEvents();
    if (activeTab === "yaml" && supportsYAML) void loadYAML();
  }, [activeTab, target, supportsYAML, loadEvents, loadYAML]);

  // Real-time SSE log streaming (uses apiFetch ReadableStream so session cookies & headers both work)
  useEffect(() => {
    if (!target || target.kind !== "Pod" || activeTab !== "logs" || !canLogs) return;
    const ctrl = new AbortController();
    const ns = target.data.namespace;
    const podName = target.data.name;
    const cName = container || target.data.containers?.[0] || "";

    setLogLines([]);
    setLogError("");
    setLogStreamState("streaming");

    const q = new URLSearchParams({
      tail: String(tail),
      follow: followLogs && !previousLogs ? "true" : "false",
      previous: previousLogs ? "true" : "false",
      timestamps: showTimestamps ? "true" : "false",
    });
    if (cName) q.set("container", cName);

    const run = async () => {
      try {
        const res = await apiFetch(
          `${API_BASE}/clusters/${clusterId}/pods/${encodeURIComponent(ns)}/${encodeURIComponent(
            podName
          )}/logs/stream?${q.toString()}`,
          { signal: ctrl.signal }
        );
        if (!res.ok || !res.body) {
          const data = await res.json().catch(() => ({}));
          if (!ctrl.signal.aborted) {
            setLogStreamState("error");
            setLogError(data.error || "无法打开容器日志流（容器可能尚未启动或无上一次崩溃日志）");
          }
          return;
        }

        const reader = res.body.getReader();
        const decoder = new TextDecoder();
        let buffer = "";
        let pendingLines: string[] = [];
        let flushTimer: ReturnType<typeof setTimeout> | null = null;

        const flushPending = () => {
          flushTimer = null;
          if (pendingLines.length === 0) return;
          const batch = pendingLines;
          pendingLines = [];
          setLogLines((prev) => {
            const next = prev.concat(batch);
            return next.length > 5000 ? next.slice(next.length - 5000) : next;
          });
        };

        while (true) {
          const { done, value } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true });
          const frames = buffer.split("\n\n");
          buffer = frames.pop() || "";

          for (const frame of frames) {
            let evtType = "message";
            let dataStr = "";
            for (const rawLine of frame.split("\n")) {
              if (rawLine.startsWith("event:")) {
                evtType = rawLine.slice(6).trim();
              } else if (rawLine.startsWith("data:")) {
                dataStr += rawLine.slice(5).trim();
              }
            }
            if (!dataStr) continue;
            try {
              const payload = JSON.parse(dataStr);
              if (evtType === "eof") {
                flushPending();
                setLogStreamState("eof");
              } else if (evtType === "error") {
                flushPending();
                setLogStreamState("error");
                setLogError(payload.error || "日志流中断");
              } else if (typeof payload.line === "string") {
                pendingLines.push(payload.line);
                if (!flushTimer) {
                  flushTimer = setTimeout(flushPending, 40);
                }
              }
            } catch {
              // ignore non-JSON frames
            }
          }
        }
        if (flushTimer) clearTimeout(flushTimer);
        flushPending();
        if (!ctrl.signal.aborted) {
          setLogStreamState((prev) => (prev === "error" ? prev : "eof"));
        }
      } catch (err) {
        if (!ctrl.signal.aborted) {
          setLogStreamState("error");
          setLogError(err instanceof Error ? err.message : "日志流连接中断");
        }
      }
    };

    void run();
    return () => {
      ctrl.abort();
    };
  }, [
    activeTab,
    target,
    canLogs,
    clusterId,
    container,
    tail,
    followLogs,
    previousLogs,
    showTimestamps,
    logReconnectKey,
  ]);

  // Auto-scroll to bottom when new live log lines arrive
  useEffect(() => {
    if (!autoScrollLogs || activeTab !== "logs") return;
    const el = logViewportRef.current;
    if (el) {
      el.scrollTop = el.scrollHeight;
    }
  }, [logLines, autoScrollLogs, activeTab]);

  const filteredLogLines = useMemo(() => {
    const q = logFilter.trim().toLowerCase();
    if (!q) return logLines;
    return logLines.filter((line) => line.toLowerCase().includes(q));
  }, [logLines, logFilter]);

  const handleDownloadLogs = () => {
    if (!target || target.kind !== "Pod") return;
    const content = filteredLogLines.join("\n");
    const blob = new Blob([content], { type: "text/plain;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `${target.data.namespace}-${target.data.name}-${container || "pod"}.log`;
    a.click();
    URL.revokeObjectURL(url);
  };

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
    id: "overview" | "events" | "logs" | "terminal" | "yaml";
    label: string;
    icon: React.ComponentType<{ className?: string }>;
  }> = [
    { id: "overview", label: "详情概览", icon: Info },
    { id: "events", label: "关联事件", icon: Activity },
  ];
  if (target.kind === "Pod" && canLogs) {
    tabs.push({ id: "logs", label: "实时日志", icon: ScrollText });
  }
  if (canExec) {
    tabs.push({ id: "terminal", label: "终端 Shell", icon: Terminal });
  }
  if (supportsYAML) {
    tabs.push({ id: "yaml", label: "YAML", icon: FileCode2 });
  }

  const handleCopy = (key: string, txt: string) => {
    navigator.clipboard?.writeText(txt);
    setCopiedKey(key);
    setTimeout(() => setCopiedKey(null), 1600);
  };

  const handleSaveYAML = async () => {
    if (!canApply || target.kind === "Node" || target.kind === "Pod") return;
    setYamlSaving(true);
    setDrawerErr("");
    try {
      const res = await apiFetch(`${API_BASE}/clusters/${clusterId}/apply`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ yaml: yamlText, default_namespace: target.data.namespace }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setDrawerErr(data.error || "保存 YAML 失败");
        return;
      }
      setYamlEditing(false);
      onResourceMutated(`已更新 ${data.kind} ${data.namespace}/${data.name}`, false);
      await loadYAML();
    } finally {
      setYamlSaving(false);
    }
  };

  const handleSaveConfigMap = async () => {
    if (!canEditConfig || target.kind !== "ConfigMap") return;
    setCmSaving(true);
    setDrawerErr("");
    const data: Record<string, string> = {};
    for (const r of cmRows) {
      if (r.key.trim()) data[r.key.trim()] = r.value;
    }
    try {
      const res = await apiFetch(
        `${API_BASE}/clusters/${clusterId}/configmaps/${encodeURIComponent(
          target.data.namespace
        )}/${encodeURIComponent(target.data.name)}`,
        {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ data }),
        }
      );
      const body = await res.json().catch(() => ({}));
      if (!res.ok) {
        setDrawerErr(body.error || "更新 ConfigMap 失败");
        return;
      }
      setCmEditing(false);
      onResourceMutated(`已更新 ConfigMap ${target.data.namespace}/${target.data.name}`, true);
    } finally {
      setCmSaving(false);
    }
  };

  const handlePatchSecret = async (setData: Record<string, string>, deleteKeys: string[]) => {
    if (!canRotate || target.kind !== "Secret") return;
    setSecSaving(true);
    setDrawerErr("");
    try {
      const res = await apiFetch(
        `${API_BASE}/clusters/${clusterId}/secrets/${encodeURIComponent(
          target.data.namespace
        )}/${encodeURIComponent(target.data.name)}`,
        {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ type: target.data.type, set_data: setData, delete_keys: deleteKeys }),
        }
      );
      const body = await res.json().catch(() => ({}));
      if (!res.ok) {
        setDrawerErr(body.error || "更新 Secret 失败");
        return;
      }
      setSecNewKey("");
      setSecNewVal("");
      onResourceMutated(`已安全更新 Secret ${target.data.namespace}/${target.data.name}`, true);
    } finally {
      setSecSaving(false);
    }
  };

  const handleConfirmDelete = async () => {
    if (!canDeleteResource || deleteConfirmName.trim() !== target.data.name) return;
    setDeleting(true);
    setDrawerErr("");
    try {
      const res = await apiFetch(
        `${API_BASE}/clusters/${clusterId}/resources/${encodeURIComponent(target.kind)}/${encodeURIComponent(
          target.data.namespace
        )}/${encodeURIComponent(target.data.name)}`,
        { method: "DELETE" }
      );
      const body = await res.json().catch(() => ({}));
      if (!res.ok) {
        setDrawerErr(body.error || "删除资源失败");
        return;
      }
      onResourceMutated(`已永久删除 ${target.kind} ${target.data.namespace}/${target.data.name}`, true);
    } finally {
      setDeleting(false);
    }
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
            <div className="flex flex-wrap items-center gap-2">
              <span className="inline-flex items-center gap-1 rounded-md bg-sky-500/15 px-2 py-0.5 font-mono text-[10px] font-semibold uppercase text-sky-300">
                <TitleIcon className="h-3 w-3" aria-hidden="true" />
                {target.kind === "PersistentVolumeClaim" ? "PVC" : target.kind}
              </span>
              {target.kind !== "Node" && (
                <span className="rounded bg-slate-800 px-2 py-0.5 font-mono text-[10px] text-slate-400">
                  {target.data.namespace}
                </span>
              )}
              {runningPod && canRead && !isProtected && !canExec && (
                <span title={clusterPerms?.namespaces[namespace]?.env_tier === "prod" ? "当前角色未获得此生产命名空间的终端权限" : "当前角色未获得此命名空间的终端权限"}
                  className="inline-flex items-center gap-1 rounded-md border border-slate-700 px-2 py-0.5 text-[11px] text-slate-400">
                  <Lock size={11} /> 终端受限
                </span>
              )}
              {isProtected && (
                <span className="inline-flex items-center gap-1 rounded bg-emerald-500/15 px-2 py-0.5 text-[10px] text-emerald-300">
                  <ShieldCheck className="h-3 w-3" />
                  系统核心保护（只读）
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

          {((target.kind === "Node" && canCordon) ||
            (target.kind === "Deployment" && (scale.decision !== "deny" || canRestart)) ||
            (target.kind === "Pod" && canDeletePod) ||
            canDeleteResource) && (
            <div className="flex items-center gap-1.5">
              {target.kind === "Node" && canCordon && (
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
              {target.kind === "Deployment" && <ScaleButton decision={scale} onClick={() => onOpenScale(target.data)} />}
              {target.kind === "Deployment" && canRestart && (
                  <button
                    type="button"
                    onClick={() => onRestartDeployment(target.data)}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1 text-[11px] text-slate-200 hover:border-amber-500/50 hover:text-amber-300"
                  >
                    <RotateCcw className="h-3 w-3" aria-hidden="true" />
                    滚动重启
                  </button>
              )}
              {target.kind === "Pod" && canDeletePod && (
                <button
                  type="button"
                  onClick={() => onDeletePod(target.data)}
                  className="inline-flex items-center gap-1 rounded-lg border border-rose-500/40 bg-rose-500/10 px-2.5 py-1 text-[11px] text-rose-300 hover:bg-rose-500/20"
                >
                  <Trash2 className="h-3 w-3" aria-hidden="true" />
                  重建 Pod
                </button>
              )}
              {canDeleteResource && (
                <button
                  type="button"
                  onClick={() => {
                    setDeleteOpen((v) => !v);
                    setDeleteConfirmName("");
                    setDrawerErr("");
                  }}
                  className="inline-flex items-center gap-1 rounded-lg border border-rose-500/40 bg-rose-500/10 px-2.5 py-1 text-[11px] text-rose-300 hover:bg-rose-500/20"
                >
                  <Trash2 className="h-3 w-3" aria-hidden="true" />
                  删除
                </button>
              )}
            </div>
          )}
        </div>

        {/* Typed-Name Production Delete Confirmation Guardrail */}
        {canDeleteResource && deleteOpen && (
          <div className="border-b border-rose-500/30 bg-rose-500/10 px-5 py-3 text-xs">
            <div className="flex items-start gap-2 text-rose-200">
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-rose-400" />
              <div className="flex-1">
                <div className="font-semibold">高危生产操作确认：永久删除 {target.kind}</div>
                <p className="mt-0.5 text-[11px] opacity-90">
                  请输入完整资源名称 <code className="kd-inline-code rounded px-1.5 py-0.5 font-mono">{target.data.name}</code> 以解锁删除按钮（该操作将写入审计日志）。
                </p>
                <div className="mt-2.5 flex flex-wrap items-center gap-2">
                  <input
                    value={deleteConfirmName}
                    onChange={(e) => setDeleteConfirmName(e.target.value)}
                    placeholder={`输入 ${target.data.name} 确认`}
                    className="min-w-[200px] flex-1 rounded-lg border border-rose-500/40 bg-slate-950 px-2.5 py-1.5 font-mono text-xs text-white"
                  />
                  <button
                    type="button"
                    onClick={() => setDeleteOpen(false)}
                    className="rounded-lg border border-slate-700 px-3 py-1.5 text-xs text-slate-300 hover:bg-slate-800"
                  >
                    取消
                  </button>
                  <button
                    type="button"
                    disabled={deleting || deleteConfirmName.trim() !== target.data.name}
                    onClick={handleConfirmDelete}
                    className="rounded-lg bg-rose-500 px-3.5 py-1.5 text-xs font-semibold text-white hover:bg-rose-600 disabled:opacity-40"
                  >
                    {deleting ? "删除中..." : "确认永久删除"}
                  </button>
                </div>
              </div>
            </div>
          </div>
        )}

        {/* Drawer Error Banner */}
        {drawerErr && (
          <div className="mx-5 mt-3 flex items-center gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-3.5 py-2 text-xs text-rose-200">
            <AlertCircle className="h-4 w-4 shrink-0 text-rose-400" />
            <span>{drawerErr}</span>
          </div>
        )}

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
                <div className="mb-2 font-semibold text-white">容器列表与快捷操作</div>
                <div className="space-y-2">
                  {target.data.containers.map((c, idx) => (
                    <div
                      key={c}
                      className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-950 p-2.5 font-mono text-[11px]"
                    >
                      <div className="min-w-0 flex-1">
                        <div className="font-semibold text-white">{c}</div>
                        <div className="mt-0.5 break-all text-sky-300">{target.data.images[idx] || "—"}</div>
                      </div>
                      {(canLogs || canExec) && (
                        <div className="flex shrink-0 items-center gap-1.5 font-sans">
                          {canLogs && <button
                            type="button"
                            onClick={() => {
                              setContainer(c);
                              setActiveTab("logs");
                            }}
                            className="inline-flex items-center gap-1 rounded border border-slate-700 bg-slate-900 px-2 py-1 text-[11px] text-slate-200 hover:border-sky-500/50 hover:text-sky-300"
                          >
                            <ScrollText className="h-3 w-3" />
                            实时日志
                          </button>}
                          {canExec && (
                            <button
                              type="button"
                              onClick={() => {
                                setContainer(c);
                                setActiveTab("terminal");
                              }}
                              className="inline-flex items-center gap-1 rounded border border-emerald-500/40 bg-emerald-500/10 px-2 py-1 text-[11px] text-emerald-300 hover:bg-emerald-500/20"
                            >
                              <Terminal className="h-3 w-3" />
                              进入终端
                            </button>
                          )}
                        </div>
                      )}
                    </div>
                  ))}
                </div>
              </div>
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

          {/* CONFIGMAP OVERVIEW + INLINE KEY-VALUE EDITOR */}
          {activeTab === "overview" && target.kind === "ConfigMap" && (
            <div className="space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="text-slate-400">
                  共 {cmEditing ? cmRows.length : target.data.data_keys.length} 项配置键值 · 创建于 {formatAge(target.data.created_at)} 前
                </span>
                {canEditConfig && (
                  <div className="flex items-center gap-1.5">
                    {cmEditing ? (
                      <>
                        <button
                          type="button"
                          onClick={() => setCmRows((prev) => [...prev, { key: "", value: "" }])}
                          className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1 text-[11px] text-sky-300 hover:bg-slate-800"
                        >
                          <Plus className="h-3 w-3" />
                          加一项
                        </button>
                        <button
                          type="button"
                          onClick={() => {
                            setCmEditing(false);
                            setCmRows(
                              target.data.data_keys.map((k) => ({
                                key: k,
                                value: target.data.data?.[k] ?? "",
                              }))
                            );
                          }}
                          className="rounded-lg border border-slate-700 px-2.5 py-1 text-[11px] text-slate-300 hover:bg-slate-800"
                        >
                          取消
                        </button>
                        <button
                          type="button"
                          disabled={cmSaving}
                          onClick={handleSaveConfigMap}
                          className="inline-flex items-center gap-1 rounded-lg bg-sky-500 px-3 py-1 text-[11px] font-medium text-white hover:bg-sky-400 disabled:opacity-50"
                        >
                          <Save className="h-3 w-3" />
                          {cmSaving ? "保存中..." : "保存更改"}
                        </button>
                      </>
                    ) : (
                      <button
                        type="button"
                        onClick={() => {
                          const keys = target.data.data_keys.length
                            ? target.data.data_keys
                            : Object.keys(target.data.data || {});
                          setCmRows(
                            keys.length > 0
                              ? keys.map((k) => ({ key: k, value: target.data.data?.[k] ?? "" }))
                              : [{ key: "", value: "" }]
                          );
                          setCmEditing(true);
                        }}
                        className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1 text-[11px] text-sky-300 hover:border-sky-500/50"
                      >
                        <Edit3 className="h-3 w-3" />
                        在线编辑键值
                      </button>
                    )}
                  </div>
                )}
              </div>

              {canEditConfig && cmEditing ? (
                <div className="space-y-2.5">
                  {cmRows.map((row, idx) => {
                    const lineCount = row.value ? row.value.split("\n").length : 1;
                    const rows = Math.min(12, Math.max(3, lineCount + 1));
                    return (
                      <div key={idx} className="space-y-1.5 rounded-xl border border-slate-800 bg-slate-900/60 p-3">
                        <div className="flex items-center gap-2">
                          <span className="shrink-0 text-[10px] font-medium text-slate-400">Key</span>
                          <input
                            value={row.key}
                            onChange={(e) =>
                              setCmRows((prev) => prev.map((r, i) => (i === idx ? { ...r, key: e.target.value } : r)))
                            }
                            placeholder="配置项键名（例如 application.yaml）"
                            className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 font-mono text-xs text-sky-300"
                          />
                          <button
                            type="button"
                            onClick={() => setCmRows((prev) => prev.filter((_, i) => i !== idx))}
                            className="rounded p-1.5 text-slate-500 hover:bg-slate-800 hover:text-rose-400"
                            title="删除该配置项"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </button>
                        </div>
                        <div className="text-[10px] font-medium text-slate-400">配置值（Value）</div>
                        <textarea
                          rows={rows}
                          value={row.value}
                          onChange={(e) =>
                            setCmRows((prev) => prev.map((r, i) => (i === idx ? { ...r, value: e.target.value } : r)))
                          }
                          placeholder="输入配置内容..."
                          spellCheck={false}
                          className="w-full rounded-lg border border-slate-700 bg-[#070b14] p-2.5 font-mono text-[11px] leading-5 text-slate-200"
                        />
                      </div>
                    );
                  })}
                </div>
              ) : target.data.data_keys.length === 0 ? (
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
                      <pre className="max-h-60 overflow-auto whitespace-pre-wrap break-all bg-[#070b14] p-3 font-mono text-[11px] leading-5 text-slate-200">
                        {val || "(空字符串)"}
                      </pre>
                    </div>
                  );
                })
              )}
            </div>
          )}

          {/* SECRET OVERVIEW + SAFE INCREMENTAL KEY PATCH */}
          {activeTab === "overview" && target.kind === "Secret" && (
            <div className="space-y-4">
              <div className="flex items-start gap-2.5 rounded-xl border border-emerald-500/30 bg-emerald-500/10 p-3.5 text-emerald-200">
                <Lock className="mt-0.5 h-4 w-4 shrink-0 text-emerald-400" aria-hidden="true" />
                <div>
                  <div className="font-semibold">安全脱敏保护已生效</div>
                  <p className="mt-0.5 text-[11px] opacity-85">
                    KubeDock 仅显示 Secret 的键名。{canRotate && "可按键更新密钥，未修改的键保持原样。"}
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
                <div className="mb-2 font-semibold text-white">现有脱敏 Key 列表</div>
                <div className="space-y-1.5">
                  {target.data.data_keys.length === 0 ? (
                    <div className="text-slate-500">(无键值)</div>
                  ) : (
                    target.data.data_keys.map((k) => (
                      <div
                        key={k}
                        className="flex items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-950 px-3 py-2 font-mono text-[11px]"
                      >
                        <span className="text-slate-200">{k}</span>
                        <div className="flex items-center gap-2">
                          <span className="text-slate-500">••••••••••••</span>
                          {canRotate && (
                            <button
                              type="button"
                              disabled={secSaving}
                              onClick={() => {
                                if (window.confirm(`确认从 Secret「${target.data.name}」中移除键「${k}」吗？`)) {
                                  void handlePatchSecret({}, [k]);
                                }
                              }}
                              className="rounded px-1.5 py-0.5 text-[10px] text-rose-400 hover:bg-rose-500/15"
                            >
                              移除
                            </button>
                          )}
                        </div>
                      </div>
                    ))
                  )}
                </div>
              </div>

              {canRotate && (
                <div className="space-y-2.5 rounded-xl border border-slate-800 bg-slate-900/50 p-4">
                  <div className="font-semibold text-white">新增或轮换单个 Key（直接输入明文）</div>
                  <div className="grid gap-2 sm:grid-cols-2">
                    <input
                      value={secNewKey}
                      onChange={(e) => setSecNewKey(e.target.value)}
                      placeholder="Key 名称（同名则覆盖更新）"
                      className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 font-mono text-xs text-white"
                    />
                    <input
                      type="password"
                      value={secNewVal}
                      onChange={(e) => setSecNewVal(e.target.value)}
                      placeholder="新的 Secret 值"
                      className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 font-mono text-xs text-white"
                    />
                  </div>
                  <button
                    type="button"
                    disabled={secSaving || !secNewKey.trim() || !secNewVal}
                    onClick={() => void handlePatchSecret({ [secNewKey.trim()]: secNewVal }, [])}
                    className="inline-flex items-center gap-1 rounded-lg bg-emerald-500 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-emerald-400 disabled:opacity-50"
                  >
                    <Save className="h-3.5 w-3.5" />
                    {secSaving ? "写入中..." : "安全写入 / 更新该密钥"}
                  </button>
                </div>
              )}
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

          {/* LIVE STREAMING LOGS TAB (POD ONLY) */}
          {activeTab === "logs" && canLogs && target.kind === "Pod" && (
            <div className="flex h-full flex-col gap-3">
              {/* Row 1: Stream controls */}
              <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-800 bg-slate-900/60 p-2.5">
                <div className="flex flex-wrap items-center gap-2">
                  {logStreamState === "streaming" && followLogs && !previousLogs ? (
                    <span className="inline-flex items-center gap-1.5 rounded-full bg-emerald-500/15 px-2.5 py-0.5 text-[11px] font-medium text-emerald-300">
                      <Radio className="h-3 w-3 animate-pulse" />
                      实时跟踪中
                    </span>
                  ) : logStreamState === "error" ? (
                    <span className="inline-flex items-center gap-1 rounded-full bg-rose-500/15 px-2.5 py-0.5 text-[11px] font-medium text-rose-300">
                      日志读取失败
                    </span>
                  ) : (
                    <span className="inline-flex items-center gap-1 rounded-full bg-slate-800 px-2.5 py-0.5 text-[11px] text-slate-300">
                      {previousLogs ? "上一次崩溃日志" : "快照 / 流已结束"}
                    </span>
                  )}

                  {target.data.containers.length > 1 && (
                    <select
                      value={container}
                      onChange={(e) => setContainer(e.target.value)}
                      className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-[11px] text-white"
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
                    className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-[11px] text-white"
                  >
                    <option value={100}>最近 100 行</option>
                    <option value={200}>最近 200 行</option>
                    <option value={500}>最近 500 行</option>
                    <option value={1000}>最近 1000 行</option>
                  </select>
                </div>

                <div className="flex flex-wrap items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() => {
                      setPreviousLogs(false);
                      setFollowLogs((v) => !v);
                    }}
                    className={`inline-flex items-center gap-1 rounded-lg border px-2 py-1 text-[11px] transition ${
                      followLogs && !previousLogs
                        ? "border-emerald-500/40 bg-emerald-500/15 text-emerald-300"
                        : "border-slate-700 bg-slate-900 text-slate-300 hover:text-white"
                    }`}
                  >
                    {followLogs && !previousLogs ? (
                      <PauseCircle className="h-3 w-3" />
                    ) : (
                      <PlayCircle className="h-3 w-3" />
                    )}
                    {followLogs && !previousLogs ? "实时跟踪" : "已暂停"}
                  </button>
                  <button
                    type="button"
                    onClick={() => setShowTimestamps((v) => !v)}
                    className={`inline-flex items-center gap-1 rounded-lg border px-2 py-1 text-[11px] transition ${
                      showTimestamps
                        ? "border-sky-500/40 bg-sky-500/15 text-sky-300"
                        : "border-slate-700 bg-slate-900 text-slate-300 hover:text-white"
                    }`}
                  >
                    <Clock className="h-3 w-3" />
                    时间戳
                  </button>
                  <button
                    type="button"
                    onClick={() => setPreviousLogs((v) => !v)}
                    className={`inline-flex items-center gap-1 rounded-lg border px-2 py-1 text-[11px] transition ${
                      previousLogs
                        ? "border-amber-500/40 bg-amber-500/15 text-amber-300"
                        : "border-slate-700 bg-slate-900 text-slate-300 hover:text-white"
                    }`}
                    title="查看容器上一次崩溃退出前的日志"
                  >
                    <History className="h-3 w-3" />
                    崩溃前
                  </button>
                  <button
                    type="button"
                    onClick={() => setLogReconnectKey((k) => k + 1)}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2 py-1 text-[11px] text-slate-300 hover:bg-slate-800"
                    title="重新拉取"
                  >
                    <RefreshCw className="h-3 w-3" />
                  </button>
                  <button
                    type="button"
                    onClick={() => setLogLines([])}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2 py-1 text-[11px] text-slate-300 hover:bg-slate-800"
                    title="清空当前视图"
                  >
                    <Trash2 className="h-3 w-3" />
                  </button>
                  <button
                    type="button"
                    onClick={handleDownloadLogs}
                    disabled={filteredLogLines.length === 0}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2 py-1 text-[11px] text-slate-300 hover:bg-slate-800 disabled:opacity-40"
                    title="下载 .log 文件"
                  >
                    <Download className="h-3 w-3" />
                    下载
                  </button>
                </div>
              </div>

              {/* Row 2: Search & auto-scroll */}
              <div className="flex flex-wrap items-center gap-2">
                <div className="relative min-w-[180px] flex-1">
                  <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-slate-500" />
                  <input
                    value={logFilter}
                    onChange={(e) => setLogFilter(e.target.value)}
                    placeholder="过滤并高亮日志关键词（如 ERROR / panic / 500）..."
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 py-1.5 pl-8 pr-3 text-xs text-white"
                  />
                </div>
                <label className="inline-flex cursor-pointer items-center gap-1.5 text-[11px] text-slate-300">
                  <input
                    type="checkbox"
                    checked={autoScrollLogs}
                    onChange={(e) => setAutoScrollLogs(e.target.checked)}
                    className="rounded border-slate-700"
                  />
                  自动滚底
                </label>
                <span className="font-mono text-[11px] text-slate-500">
                  {filteredLogLines.length} / {logLines.length} 行
                </span>
              </div>

              {logError && (
                <div className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-200">
                  {logError}
                </div>
              )}

              {/* Streaming Log Viewport */}
              <div
                ref={logViewportRef}
                className="min-h-[380px] flex-1 overflow-auto rounded-xl border border-slate-800 bg-[#070b14] p-3.5 font-mono text-[11px] leading-5 text-emerald-200"
              >
                {filteredLogLines.length === 0 ? (
                  <div className="text-slate-500">
                    {logStreamState === "streaming"
                      ? "已建立 SSE 实时日志流，等待容器输出..."
                      : logFilter
                      ? "(当前过滤词无匹配日志行)"
                      : "(该容器暂无日志输出)"}
                  </div>
                ) : (
                  filteredLogLines.map((line, idx) => {
                    const q = logFilter.trim();
                    if (!q) {
                      return (
                        <div key={idx} className="whitespace-pre-wrap break-all hover:bg-slate-800/40">
                          <span className="mr-3 inline-block w-8 select-none text-right text-[10px] text-slate-600">
                            {idx + 1}
                          </span>
                          {line}
                        </div>
                      );
                    }
                    const lower = line.toLowerCase();
                    const pos = lower.indexOf(q.toLowerCase());
                    return (
                      <div key={idx} className="whitespace-pre-wrap break-all hover:bg-slate-800/40">
                        <span className="mr-3 inline-block w-8 select-none text-right text-[10px] text-slate-600">
                          {idx + 1}
                        </span>
                        {pos >= 0 ? (
                          <>
                            {line.slice(0, pos)}
                            <mark className="rounded bg-amber-400/30 px-0.5 text-amber-200">
                              {line.slice(pos, pos + q.length)}
                            </mark>
                            {line.slice(pos + q.length)}
                          </>
                        ) : (
                          line
                        )}
                      </div>
                    );
                  })
                )}
              </div>
            </div>
          )}

          {/* INTERACTIVE WEB EXEC SHELL TAB (POD ONLY) */}
          {activeTab === "terminal" && target.kind === "Pod" && canExec && (
            <PodExecTerminal
              clusterId={clusterId}
              namespace={target.data.namespace}
              podName={target.data.name}
              containers={target.data.containers}
              initialContainer={container}
              podPhase={target.data.phase}
            />
          )}

          {/* YAML VIEWER + ONLINE EDITOR TAB */}
          {activeTab === "yaml" && supportsYAML && (
            <div className="flex h-full flex-col gap-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="text-slate-400">
                  {yamlEditing
                    ? "编辑模式：修改后点击「保存并 Apply」立即生效"
                    : "已自动剔除 managedFields 冗余元数据"}
                </span>
                <div className="flex items-center gap-1.5">
                  {canApply && target.kind !== "Pod" && (
                    yamlEditing ? (
                      <>
                        <button
                          type="button"
                          onClick={() => {
                            setYamlEditing(false);
                            void loadYAML();
                          }}
                          className="rounded-lg border border-slate-700 px-2.5 py-1 text-[11px] text-slate-300 hover:bg-slate-800"
                        >
                          取消
                        </button>
                        <button
                          type="button"
                          disabled={yamlSaving}
                          onClick={handleSaveYAML}
                          className="inline-flex items-center gap-1 rounded-lg bg-sky-500 px-3 py-1 text-[11px] font-medium text-white hover:bg-sky-400 disabled:opacity-50"
                        >
                          <Save className="h-3.5 w-3.5" />
                          {yamlSaving ? "Apply 中..." : "保存并 Apply"}
                        </button>
                      </>
                    ) : (
                      <button
                        type="button"
                        onClick={() => setYamlEditing(true)}
                        className="inline-flex items-center gap-1 rounded-lg border border-sky-500/40 bg-sky-500/10 px-2.5 py-1 text-[11px] text-sky-300 hover:bg-sky-500/20"
                      >
                        <Edit3 className="h-3.5 w-3.5" />
                        在线编辑 YAML
                      </button>
                    )
                  )}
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
              </div>

              {canApply && yamlEditing ? (
                <textarea
                  value={yamlText}
                  onChange={(e) => setYamlText(e.target.value)}
                  spellCheck={false}
                  className="min-h-[420px] flex-1 rounded-xl border border-sky-500/40 bg-[#070b14] p-4 font-mono text-[11px] leading-5 text-slate-200"
                />
              ) : (
                <pre className="min-h-[420px] flex-1 overflow-auto rounded-xl border border-slate-800 bg-[#070b14] p-4 font-mono text-[11px] leading-5 text-slate-200">
                  {yamlLoading ? "正在拉取实时 YAML..." : yamlText}
                </pre>
              )}
            </div>
          )}
        </div>
      </aside>
    </div>
  );
}
