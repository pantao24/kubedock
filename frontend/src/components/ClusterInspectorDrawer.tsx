"use client";

import InspectorConfigMapPanel from "@/components/cluster/inspector/InspectorConfigMapPanel";
import InspectorDeletePanel from "@/components/cluster/inspector/InspectorDeletePanel";
import InspectorDeploymentPanel from "@/components/cluster/inspector/InspectorDeploymentPanel";
import InspectorEventsPanel from "@/components/cluster/inspector/InspectorEventsPanel";
import InspectorIngressPanel from "@/components/cluster/inspector/InspectorIngressPanel";
import InspectorLogsPanel from "@/components/cluster/inspector/InspectorLogsPanel";
import InspectorNodePanel from "@/components/cluster/inspector/InspectorNodePanel";
import InspectorPersistentVolumeClaimPanel from "@/components/cluster/inspector/InspectorPersistentVolumeClaimPanel";
import InspectorPodPanel from "@/components/cluster/inspector/InspectorPodPanel";
import InspectorSecretPanel from "@/components/cluster/inspector/InspectorSecretPanel";
import InspectorServicePanel from "@/components/cluster/inspector/InspectorServicePanel";
import InspectorTerminalPanel from "@/components/cluster/inspector/InspectorTerminalPanel";
import InspectorYamlPanel from "@/components/cluster/inspector/InspectorYamlPanel";
import ProductionApproval, { useToast } from "./ProductionApproval";
import { deploymentApproval } from "./cluster/inspector/deploymentApproval";
import type { DryRunApplyResult, ProductionChangeInput } from "@/lib/types";
import { apiFetch, dryRunUpdateResourceYAML, requiresApproval } from "@/lib/api";
import { canApplyKind, getActionDecision, hasGlobalPermission, systemNamespaces } from "@/lib/clusterPermissions";
import {
  API_BASE,
  ClusterConfigMapInfo,
  ClusterStatefulSetInfo,
  ClusterDaemonSetInfo,
  ClusterJobInfo,
  ClusterCronJobInfo,
  ClusterDeploymentInfo,
  ClusterEventInfo,
  ClusterIngressInfo,
  ClusterNodeInfo,
  ClusterPVCInfo,
  ClusterPermissionSummary,
  ClusterPodInfo,
  ClusterSecretInfo,
  ClusterServiceInfo,
} from "@/lib/types";
import {
  Activity,
  AlertCircle,
  Box,
  FileCode2,
  Globe,
  HardDrive,
  Info,
  KeyRound,
  Layers,
  Lock,
  PauseCircle,
  Pin,
  PlayCircle,
  RotateCcw,
  ScrollText,
  Server,
  ShieldAlert,
  ShieldCheck,
  Terminal,
  Trash2,
  X
} from "lucide-react";
import React, { useCallback, useEffect, useRef, useState } from "react";
import { ScaleButton } from "./DeploymentScale";

export type InspectedTarget =
  | { kind: "Node"; data: ClusterNodeInfo }
  | { kind: "StatefulSet"; data: ClusterStatefulSetInfo }
  | { kind: "DaemonSet"; data: ClusterDaemonSetInfo }
  | { kind: "Job"; data: ClusterJobInfo }
  | { kind: "CronJob"; data: ClusterCronJobInfo }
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
  onOpenDrain?: (node: ClusterNodeInfo) => void;
  onOpenScale: (dep: ClusterDeploymentInfo) => void;
  onRestartDeployment: (dep: ClusterDeploymentInfo) => void;
  onDeletePod: (pod: ClusterPodInfo) => void;
  onResourceMutated: (message: string, closeDrawer?: boolean) => void;
}

export default function ClusterInspectorDrawer({
  clusterId,
  target,
  initialTab = "overview",
  clusterPerms,
  onClose,
  onToggleCordon,
  onOpenDrain,
  onOpenScale,
  onRestartDeployment,
  onDeletePod,
  onResourceMutated,
}: Props) {
  const [activeTab, setActiveTab] = useState<"overview" | "events" | "logs" | "terminal" | "yaml">(initialTab);
  const [events, setEvents] = useState<ClusterEventInfo[]>([]);
  const [eventsLoading, setEventsLoading] = useState(false);

  // YAML viewer + online editor
  const [approval, setApproval] = useState<ProductionChangeInput>();
  const { toast, notify } = useToast();
  const [originalYAML, setOriginalYAML] = useState("");
  const [yamlText, setYamlText] = useState("");
  const [yamlEditing, setYamlEditing] = useState(false);
  const [yamlSaving, setYamlSaving] = useState(false);
  const [yamlDryRunning, setYamlDryRunning] = useState(false);
  const [yamlDryRunResult, setYamlDryRunResult] = useState<DryRunApplyResult | null>(null);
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
  const [noPreviousLog, setNoPreviousLog] = useState(false);
  const [logLines, setLogLines] = useState<string[]>([]);
  const [logStreamState, setLogStreamState] = useState<"idle" | "streaming" | "eof" | "error">("idle");
  const [logError, setLogError] = useState("");
  const [logReconnectKey, setLogReconnectKey] = useState(0);

  useEffect(() => {
    if (!target) return;
    setActiveTab(initialTab);
    setEvents([]);
    setApproval(undefined);
    setOriginalYAML("");
    setYamlText("");
    setYamlEditing(false);
    setYamlDryRunResult(null);
    setCmEditing(false);
    setDeleteOpen(false);
    setDeleteConfirmName("");
    setDrawerErr("");
    setSecNewKey("");
    setSecNewVal("");
    setLogLines([]);
    setLogError("");
    setNoPreviousLog(false);
    setLogStreamState("idle");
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

  const drawerRef = useRef<HTMLDialogElement>(null);
  const [pinned, setPinned] = useState(false);
  const [wideScreen, setWideScreen] = useState(false);
  const pinnedOpen = pinned && wideScreen;
  const open = target !== null;

  useEffect(() => {
    const media = window.matchMedia("(min-width: 80rem)");
    const update = () => setWideScreen(media.matches);
    update();
    media.addEventListener("change", update);
    return () => media.removeEventListener("change", update);
  }, []);

  useEffect(() => {
    if (!open) return;
    const drawer = drawerRef.current!;
    const opener = document.activeElement;
    if (pinnedOpen) drawer.show();
    else drawer.showModal();
    return () => {
      drawer.close();
      if (opener instanceof HTMLElement && opener.isConnected) opener.focus({ preventScroll: true });
    };
  }, [open, pinnedOpen]);

  const namespace = target && target.kind !== "Node" ? target.data.namespace : "";
  const allowed = (action: string) => getActionDecision(clusterPerms, namespace, action).decision === "allow";
  const scale = getActionDecision(clusterPerms, namespace, "resource:scale");
  const canRestart = allowed("resource:restart");
  const canCordon = hasGlobalPermission(clusterPerms, "cluster:node_cordon");
  const canDeletePod = allowed("resource:delete_pod");
  const canRead = allowed("resource:read");
  const canLogs = allowed("resource:logs");
  const runningPod = target?.kind === "Pod" && target.data.phase === "Running";
  const canExec = runningPod && getActionDecision(clusterPerms, namespace, "resource:exec").decision !== "deny";
  const supportsYAML = canRead && target !== null && target.kind !== "Node" && target.kind !== "Secret";

  const isProtected =
    target !== null &&
    target.kind !== "Node" &&
    (systemNamespaces.has(target.data.namespace) ||
      (target.kind === "Service" &&
        target.data.namespace === "default" &&
        target.data.name === "kubernetes"));

  const canApply = !!target && !isProtected && canApplyKind(clusterPerms, namespace, target.kind, true);
  const deploymentApprovalKinds = target?.kind === "Deployment" && !isProtected
    ? (["prod_edit_compute", "prod_edit_env"] as const).filter((kind) =>
        getActionDecision(clusterPerms, namespace, kind === "prod_edit_compute" ? "resource:edit_compute" : "resource:edit_env").decision === "approve")
    : [];
  const canEditYAML = canApply || deploymentApprovalKinds.length > 0;
  const canRotate = allowed("resource:secret_rotate") && !isProtected;
  const canEditConfig = getActionDecision(clusterPerms, namespace, "resource:configmap_write").decision !== "deny" && !isProtected;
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
      setOriginalYAML(res.ok ? data.yaml || "" : "");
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
    setNoPreviousLog(false);
    setLogStreamState("streaming");

    const q = new URLSearchParams({
      tail: String(tail),
      follow: followLogs && !previousLogs ? "true" : "false",
      previous: previousLogs ? "true" : "false",
      timestamps: "true",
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
            if (res.status === 404 && (data.code === "NO_PREVIOUS_CONTAINER" || data.has_previous === false)) {
              setNoPreviousLog(true);
              setLogStreamState("eof");
              setLogError(data.error || "该容器尚未发生崩溃重启，暂无上一次终止容器的日志");
            } else {
              setLogStreamState("error");
              setLogError(data.error || "无法打开容器日志流（容器可能尚未启动或无上一次崩溃日志）");
            }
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
    logReconnectKey,
  ]);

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

  const requestDeploymentApproval = (kind: "prod_edit_compute" | "prod_edit_env") => {
    if (target.kind !== "Deployment") return;
    setDrawerErr("");
    try {
      setApproval(deploymentApproval(originalYAML, yamlText, {
        cluster_id: Number(clusterId), namespace: target.data.namespace, resource_name: target.data.name,
      }, kind));
    } catch (error) {
      setDrawerErr(error instanceof Error ? error.message : "无法读取变更内容");
    }
  };

  const handleDryRunYAML = async () => {
    if (!canApply || target.kind === "Node" || target.kind === "Pod" || target.kind === "Secret") return;
    setYamlDryRunning(true);
    setDrawerErr("");
    try {
      const result = await dryRunUpdateResourceYAML(
        clusterId,
        target.kind,
        target.data.namespace,
        target.data.name,
        yamlText,
      );
      setYamlDryRunResult(result);
    } catch (err) {
      setYamlDryRunResult({
        dry_run: true,
        valid: false,
        resources: [],
        warnings: [],
        error: err instanceof Error ? err.message : "Dry-Run 预检失败",
      });
    } finally {
      setYamlDryRunning(false);
    }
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
        if (target.kind === "Deployment") {
          for (const kind of ["prod_edit_compute", "prod_edit_env"] as const) {
            if (!requiresApproval(res, data, kind)) continue;
            requestDeploymentApproval(kind);
            return;
          }
        }
        setDrawerErr(data.error || "保存 YAML 失败");
        return;
      }
      setYamlEditing(false);
      setYamlDryRunResult(null);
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
        if (requiresApproval(res, body, "prod_configmap_write")) {
          setApproval({ kind: "prod_configmap_write", cluster_id: Number(clusterId), namespace: target.data.namespace, resource_name: target.data.name, data });
          return;
        }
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
    <dialog
      ref={drawerRef}
      aria-label="资源详情检查器"
      onCancel={(event) => {
        event.preventDefault();
        if (activeTab === "terminal") return;
        if (deleteOpen) setDeleteOpen(false);
        else if (yamlEditing || cmEditing) setDrawerErr("编辑中的草稿已保留，请使用编辑区的保存或取消按钮。");
        else onClose();
      }}
      onKeyDown={(event) => {
        if (pinnedOpen && event.key === "Escape" && !event.defaultPrevented && activeTab !== "terminal") {
          event.preventDefault();
          if (deleteOpen) setDeleteOpen(false);
          else if (yamlEditing || cmEditing) setDrawerErr("编辑中的草稿已保留，请使用编辑区的保存或取消按钮。");
          else if (!(event.target instanceof Element && event.target.closest("input, textarea, select, [contenteditable], .xterm"))) onClose();
        }
      }}
      onClick={(event) => {
        if (!pinnedOpen && event.target === event.currentTarget) onClose();
      }}
      className="fixed inset-y-0 right-0 left-auto z-50 m-0 h-dvh max-h-none w-full max-w-2xl overflow-visible border-l border-slate-700/80 bg-[#0d1425] text-slate-200 shadow-2xl backdrop:bg-[var(--kd-modal-backdrop)] backdrop:backdrop-blur-xs"
    >
      <div className="flex h-full flex-col">
        {/* Drawer Header */}
        <div className="flex items-start justify-between gap-3 border-b border-slate-800 px-5 py-4">
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <span className="inline-flex items-center gap-1 rounded-md border border-sky-500/25 bg-sky-500/10 px-2 py-0.5 font-mono text-[10px] font-semibold uppercase text-sky-300">
                <TitleIcon className="h-3 w-3" aria-hidden="true" />
                {target.kind === "PersistentVolumeClaim" ? "PVC" : target.kind}
              </span>
              {target.kind !== "Node" && (
                <span className="rounded-md border border-slate-800 bg-slate-900/70 px-2 py-0.5 font-mono text-[10px] text-slate-400">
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

          <div className="flex items-center gap-1">
            <button
              type="button"
              aria-label={pinnedOpen ? "切换为遮罩检查器" : "固定检查器侧栏"}
              aria-pressed={pinnedOpen}
              onClick={() => setPinned((previous) => !previous)}
              className="hidden rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white aria-pressed:text-sky-400 xl:inline-flex"
            >
              <Pin size={16} aria-hidden="true" />
            </button>
            <button
              type="button"
              aria-label="关闭检查器"
              onClick={onClose}
              className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white"
            >
              <X className="h-4 w-4" aria-hidden="true" />
            </button>
          </div>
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
                <>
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
                  {onOpenDrain && (
                    <button
                      type="button"
                      onClick={() => onOpenDrain(target.data)}
                      className="inline-flex items-center gap-1 rounded-lg border border-rose-500/40 bg-rose-500/10 px-2.5 py-1 text-[11px] font-medium text-rose-300 hover:bg-rose-500/20"
                    >
                      <ShieldAlert className="h-3.5 w-3.5" aria-hidden="true" />
                      安全驱逐
                    </button>
                  )}
                </>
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
            <InspectorDeletePanel
              target={target}
              deleteConfirmName={deleteConfirmName}
              setDeleteConfirmName={setDeleteConfirmName}
              setDeleteOpen={setDeleteOpen}
              deleting={deleting}
              handleConfirmDelete={handleConfirmDelete}
            />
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
            <InspectorNodePanel
              target={target}
            />
          )}

          {toast}
          {approval && <ProductionApproval input={approval} onClose={() => setApproval(undefined)} onSubmitted={(id) => {
            if (approval.kind === "prod_configmap_write") setCmEditing(false);
            else setYamlEditing(false);
            setApproval(undefined);
            notify(id);
          }} />}

          {/* DEPLOYMENT OVERVIEW */}
          {activeTab === "overview" && target.kind === "Deployment" && (
            <InspectorDeploymentPanel
              target={target}
              onEditConfig={canEditYAML ? () => setActiveTab("yaml") : undefined}
            />
          )}

          {/* POD OVERVIEW */}
          {activeTab === "overview" && target.kind === "Pod" && (
            <InspectorPodPanel
              target={target}
              canLogs={canLogs}
              canExec={canExec}
              setContainer={setContainer}
              setActiveTab={setActiveTab}
            />
          )}

          {/* SERVICE OVERVIEW */}
          {activeTab === "overview" && target.kind === "Service" && (
            <InspectorServicePanel
              target={target}
            />
          )}

          {/* INGRESS OVERVIEW */}
          {activeTab === "overview" && target.kind === "Ingress" && (
            <InspectorIngressPanel
              target={target}
            />
          )}

          {/* CONFIGMAP OVERVIEW + INLINE KEY-VALUE EDITOR */}
          {activeTab === "overview" && target.kind === "ConfigMap" && (
            <InspectorConfigMapPanel
              cmEditing={cmEditing}
              cmRows={cmRows}
              target={target}
              canEditConfig={canEditConfig}
              setCmRows={setCmRows}
              setCmEditing={setCmEditing}
              cmSaving={cmSaving}
              handleSaveConfigMap={handleSaveConfigMap}
              handleCopy={handleCopy}
              copiedKey={copiedKey}
            />
          )}

          {/* SECRET OVERVIEW + SAFE INCREMENTAL KEY PATCH */}
          {activeTab === "overview" && target.kind === "Secret" && (
            <InspectorSecretPanel
              canRotate={canRotate}
              target={target}
              secSaving={secSaving}
              handlePatchSecret={handlePatchSecret}
              secNewKey={secNewKey}
              setSecNewKey={setSecNewKey}
              secNewVal={secNewVal}
              setSecNewVal={setSecNewVal}
            />
          )}

          {/* PVC OVERVIEW */}
          {activeTab === "overview" && target.kind === "PersistentVolumeClaim" && (
            <InspectorPersistentVolumeClaimPanel
              target={target}
            />
          )}

          {/* EVENTS TAB */}
          {activeTab === "events" && (
            <InspectorEventsPanel
              target={target}
              loadEvents={loadEvents}
              eventsLoading={eventsLoading}
              events={events}
            />
          )}

          {/* LIVE STREAMING LOGS TAB (POD ONLY) */}
          {activeTab === "logs" && canLogs && target.kind === "Pod" && (
            <InspectorLogsPanel
              clusterId={clusterId}
              logStreamState={logStreamState}
              followLogs={followLogs}
              previousLogs={previousLogs}
              noPreviousLog={noPreviousLog}
              target={target}
              container={container}
              setContainer={setContainer}
              tail={tail}
              setTail={setTail}
              setPreviousLogs={setPreviousLogs}
              setFollowLogs={setFollowLogs}
              setLogReconnectKey={setLogReconnectKey}
              setLogLines={setLogLines}
              logLines={logLines}
              logError={logError}
            />
          )}

          {/* INTERACTIVE WEB EXEC SHELL TAB (POD ONLY) */}
          {activeTab === "terminal" && target.kind === "Pod" && canExec && (
            <InspectorTerminalPanel
              clusterId={clusterId}
              target={target}
              container={container}
            />
          )}

          {/* YAML VIEWER + ONLINE EDITOR TAB */}
          {activeTab === "yaml" && supportsYAML && (
            <InspectorYamlPanel
              yamlEditing={yamlEditing}
              canApply={canApply}
              canEdit={canEditYAML}
              approvalKinds={deploymentApprovalKinds}
              onRequestApproval={requestDeploymentApproval}
              target={target}
              setYamlEditing={setYamlEditing}
              loadYAML={loadYAML}
              yamlSaving={yamlSaving}
              yamlDryRunning={yamlDryRunning}
              yamlDryRunResult={yamlDryRunResult}
              handleDryRunYAML={handleDryRunYAML}
              handleSaveYAML={handleSaveYAML}
              handleCopy={handleCopy}
              yamlText={yamlText}
              copiedKey={copiedKey}
              setYamlText={setYamlText}
              onClearDryRun={() => setYamlDryRunResult(null)}
              yamlLoading={yamlLoading}
            />
          )}
        </div>
      </div>
    </dialog>
  );
}
