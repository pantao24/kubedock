"use client";

import React, { useCallback, useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import {
  Activity,
  AlertCircle,
  AlertTriangle,
  ArrowLeft,
  Box,
  CheckCircle2,
  Clock,
  Database,
  FileCode2,
  FolderOpen,
  Globe,
  HardDrive,
  KeyRound,
  Lock,
  PauseCircle,
  PlayCircle,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  Server,
  Shield,
  SlidersHorizontal,
  Terminal,
  Trash2,
  Wifi,
  Workflow,
  X,
} from "lucide-react";
import ClusterGrantsTab from "@/components/ClusterGrantsTab";
import ClusterPermissionScope from "@/components/ClusterPermissionScope";
import { namespaceCapabilities } from "@/lib/clusterPermissions";
import { apiFetch, rbacRequest } from "@/lib/api";
import {
  API_BASE,
  ClusterCronJobInfo,
  ClusterDaemonSetInfo,
  ClusterDeploymentInfo,
  ClusterDetailResponse,
  ClusterEventInfo,
  ClusterJobInfo,
  ClusterNamespaceInfo,
  ClusterNetworkConfig,
  ClusterPodInfo,
  ClusterPermissionSummary,
  ClusterStatefulSetInfo,
} from "@/lib/types";
import { useGovernance } from "@/components/UserContext";
import ClusterCharts from "@/components/ClusterCharts";
import ClusterInspectorDrawer, {
  InspectedTarget,
} from "@/components/ClusterInspectorDrawer";
import {
  ApplyYAMLModal,
  ConfigMapFormModal,
  NamespaceFormModal,
  PVCFormModal,
  SecretFormModal,
} from "@/components/ClusterCreateModals";

type TabId = "overview" | "workloads" | "network" | "config" | "storage" | "namespaces" | "events" | "grants";
type WorkloadSubTab = "all" | "deployments" | "statefulsets" | "daemonsets" | "jobs" | "pods";
type NetworkSubTab = "all" | "services" | "ingresses";
type ConfigSubTab = "all" | "configmaps" | "secrets";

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

export default function ClusterDetailPage() {
  const params = useParams<{ id: string }>();
  const clusterId = params?.id || "1";
  const { currentUser } = useGovernance();
  const username = currentUser?.username;
  const [perms, setPerms] = useState<ClusterPermissionSummary | null>(null);
  const [failed, setFailed] = useState(false);
  const [revision, reload] = React.useReducer((v: number) => v + 1, 0);

  useEffect(() => {
    if (!username) return;
    let active = true;
    let timer: number;
    const refresh = async () => {
      try {
        const data = await rbacRequest<ClusterPermissionSummary>(`clusters/${clusterId}/permissions`);
        if (!active) return;
        if (data.actor !== username || data.cluster_id !== Number(clusterId)) throw new Error();
        setFailed(false);
        setPerms(data);
        const earliest = Object.values(data.namespaces).reduce((time, ns) =>
          ns.expires_at ? Math.min(time, Date.parse(ns.expires_at)) : time, Infinity);
        if (Number.isFinite(earliest)) {
          // Browsers clamp timers beyond ~24.8 days. Re-query longer grants in stages.
          timer = window.setTimeout(() => {
            if (Date.now() >= earliest) setPerms(null);
            void refresh();
          }, Math.min(2147483647, Math.max(1000, earliest - Date.now() + 50)));
        }
      } catch {
        if (active) { setPerms(null); setFailed(true); }
      }
    };
    void refresh();
    return () => { active = false; window.clearTimeout(timer); };
  }, [clusterId, username, revision]);

  if (failed) return <div role="alert" className="rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 text-xs text-rose-300">
    无法加载集群权限。<button className="ml-2 underline" onClick={() => { setFailed(false); reload(); }}>重新加载</button>
  </div>;
  if (!perms || perms.actor !== username || perms.cluster_id !== Number(clusterId)) {
    return <p className="p-5 text-xs text-slate-400">正在核对集群权限…</p>;
  }
  // Drop cached rows, drawers and streams when the actor or scope changes.
  const scope = perms.all_namespaces ? "admin" : JSON.stringify(perms.namespaces);
  return <ClusterConsole key={`${clusterId}:${username}:${scope}`} clusterId={clusterId} clusterPerms={perms} reloadPermissions={reload} />;
}

type WriteCapability = "can_apply_delete" | "can_edit_config";

function ClusterConsole({ clusterId, clusterPerms, reloadPermissions }: {
  clusterId: string;
  clusterPerms: ClusterPermissionSummary;
  reloadPermissions: () => void;
}) {
  const { currentUser } = useGovernance();
  const isClusterAdmin = clusterPerms.is_cluster_admin;
  const canManageGrants = isClusterAdmin || currentUser?.role === "platform_admin";
  const getNsCaps = (ns: string) => namespaceCapabilities(clusterPerms, ns);
  const allowed = useMemo(() => {
    const list = (key: WriteCapability) => Object.keys(clusterPerms.namespaces)
      .filter(ns => namespaceCapabilities(clusterPerms, ns)[key]);
    return { can_apply_delete: list("can_apply_delete"), can_edit_config: list("can_edit_config") };
  }, [clusterPerms]);
  const hasAnyNsCap = (key: WriteCapability) => allowed[key].length > 0;
  const canApply = isClusterAdmin || hasAnyNsCap("can_apply_delete");
  const canEditConfig = isClusterAdmin || hasAnyNsCap("can_edit_config");

  const [grantRefresh, setGrantRefresh] = useState(0);
  const [tab, setTab] = useState<TabId>("overview");
  const [workloadSubTab, setWorkloadSubTab] = useState<WorkloadSubTab>("all");
  const [networkSubTab, setNetworkSubTab] = useState<NetworkSubTab>("all");
  const [configSubTab, setConfigSubTab] = useState<ConfigSubTab>("all");
  const [autoRefresh, setAutoRefresh] = useState<boolean>(true);

  const [detail, setDetail] = useState<ClusterDetailResponse | null>(null);
  const [namespaces, setNamespaces] = useState<ClusterNamespaceInfo[]>([]);
  const [deployments, setDeployments] = useState<ClusterDeploymentInfo[]>([]);
  const [statefulsets, setStatefulsets] = useState<ClusterStatefulSetInfo[]>([]);
  const [daemonsets, setDaemonsets] = useState<ClusterDaemonSetInfo[]>([]);
  const [jobs, setJobs] = useState<ClusterJobInfo[]>([]);
  const [cronjobs, setCronjobs] = useState<ClusterCronJobInfo[]>([]);
  const [pods, setPods] = useState<ClusterPodInfo[]>([]);
  const [networkCfg, setNetworkCfg] = useState<ClusterNetworkConfig | null>(null);
  const [events, setEvents] = useState<ClusterEventInfo[]>([]);

  const [selectedNs, setSelectedNs] = useState<string>("all");
  const [searchQuery, setSearchQuery] = useState<string>("");
  const [onlyUnhealthy, setOnlyUnhealthy] = useState<boolean>(false);
  const [onlyWarnings, setOnlyWarnings] = useState<boolean>(false);

  const [loading, setLoading] = useState<boolean>(true);
  const [tabLoading, setTabLoading] = useState<boolean>(false);
  const [notice, setNotice] = useState<{ kind: "ok" | "err"; text: string } | null>(null);

  // Create resource modals
  const [showApplyYAML, setShowApplyYAML] = useState(false);
  const [showCreateCM, setShowCreateCM] = useState(false);
  const [showCreateSecret, setShowCreateSecret] = useState(false);
  const [showCreatePVC, setShowCreatePVC] = useState(false);
  const [showCreateNS, setShowCreateNS] = useState(false);

  // Lens Slide-Over Inspector Drawer + Scale Modal
  const [inspected, setInspected] = useState<{
    target: InspectedTarget;
    tab: "overview" | "events" | "logs" | "terminal" | "yaml";
  } | null>(null);
  const [scaleModal, setScaleModal] = useState<{
    dep: ClusterDeploymentInfo;
    replicas: number;
    saving: boolean;
  } | null>(null);

  const loadOverview = useCallback(
    async (silent = false) => {
      if (!silent) setLoading(true);
      try {
        const res = await apiFetch(`${API_BASE}/clusters/${clusterId}/overview`);
        const data = await res.json().catch(() => ({}));
        if (!res.ok) {
          if (!silent) {
            setNotice({ kind: "err", text: data.error || "加载集群详情失败" });
            setDetail(null);
          }
          return;
        }
        setDetail(data);
        if (!data.live) setNamespaces([]);
        if (data.live && !silent) {
          const nsRes = await apiFetch(`${API_BASE}/clusters/${clusterId}/namespaces`);
          if (nsRes.ok) {
            const nsData = await nsRes.json().catch(() => ({}));
            setNamespaces(nsData.namespaces || []);
          } else setNamespaces([]);
        }
      } catch {
        if (!silent) {
          setNotice({ kind: "err", text: "请求后端失败，请确认 API 服务 (:8080) 正在运行" });
        }
      } finally {
        if (!silent) setLoading(false);
      }
    },
    [clusterId]
  );

  const loadTabData = useCallback(
    async (activeTab: TabId, ns: string) => {
      if (!detail?.live) return;
      setTabLoading(true);
      try {
        const q = ns && ns !== "all" ? `?namespace=${encodeURIComponent(ns)}` : "";
        if (activeTab === "namespaces") {
          const res = await apiFetch(`${API_BASE}/clusters/${clusterId}/namespaces`);
          const data = await res.json().catch(() => ({}));
          if (res.ok) setNamespaces(data.namespaces || []);
        } else if (activeTab === "workloads") {
          const res = await apiFetch(`${API_BASE}/clusters/${clusterId}/workloads${q}`);
          const data = await res.json().catch(() => ({}));
          if (res.ok) {
            setDeployments(data.deployments || []);
            setStatefulsets(data.statefulsets || []);
            setDaemonsets(data.daemonsets || []);
            setJobs(data.jobs || []);
            setCronjobs(data.cronjobs || []);
            setPods(data.pods || []);
          }
        } else if (activeTab === "network" || activeTab === "config" || activeTab === "storage") {
          const res = await apiFetch(`${API_BASE}/clusters/${clusterId}/network${q}`);
          const data = await res.json().catch(() => ({}));
          if (res.ok) setNetworkCfg(data);
        } else if (activeTab === "events") {
          const res = await apiFetch(`${API_BASE}/clusters/${clusterId}/events${q}`);
          const data = await res.json().catch(() => ({}));
          if (res.ok) setEvents(data.events || []);
        }
      } finally {
        setTabLoading(false);
      }
    },
    [clusterId, detail?.live]
  );

  useEffect(() => {
    loadOverview(false);
  }, [loadOverview]);

  // 10s Live Telemetry Polling for Overview Dashboard
  useEffect(() => {
    if (!detail?.live || !autoRefresh || tab !== "overview") return;
    const timer = window.setInterval(() => {
      void loadOverview(true);
    }, 10000);
    return () => window.clearInterval(timer);
  }, [detail?.live, autoRefresh, tab, loadOverview]);

  useEffect(() => {
    if (detail?.live && tab !== "overview") {
      loadTabData(tab, selectedNs);
    }
  }, [tab, selectedNs, detail?.live, loadTabData]);

  const handleResourceMutated = async (msg: string, closeDrawer = false) => {
    setNotice({ kind: "ok", text: msg });
    if (closeDrawer) setInspected(null);
    await loadOverview(true);
    if (detail?.live && tab !== "overview") {
      await loadTabData(tab, selectedNs);
    }
  };

  const handleRefresh = async () => {
    reloadPermissions();
    if (tab === "grants") setGrantRefresh(v => v + 1);
    setNotice(null);
    await loadOverview(false);
    if (detail?.live && tab !== "overview") {
      await loadTabData(tab, selectedNs);
    }
  };

  const handleProbe = async () => {
    setNotice(null);
    const res = await apiFetch(`${API_BASE}/clusters/${clusterId}/test`, { method: "POST" });
    const data = await res.json().catch(() => ({}));
    if (res.ok && data.ok) {
      setNotice({ kind: "ok", text: `${data.message}（耗时 ${data.latency_ms}ms）` });
      await loadOverview(false);
    } else {
      setNotice({ kind: "err", text: data.message || data.error || "连通性测试失败" });
    }
  };

  const handleToggleCordon = async (nodeName: string, currentlyUnschedulable: boolean) => {
    const nextCordoned = !currentlyUnschedulable;
    const label = nextCordoned ? "禁止调度 (Cordon)" : "恢复调度 (Uncordon)";
    if (!window.confirm(`确认对节点「${nodeName}」执行 ${label} 吗？`)) return;
    setNotice(null);
    const res = await apiFetch(
      `${API_BASE}/clusters/${clusterId}/nodes/${encodeURIComponent(nodeName)}/cordon`,
      {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ cordoned: nextCordoned }),
      }
    );
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setNotice({ kind: "err", text: data.error || `${label}失败` });
      return;
    }
    setNotice({ kind: "ok", text: `节点 ${nodeName} 已${label}` });
    setInspected(null);
    await loadOverview(false);
  };

  const handleScaleSubmit = async () => {
    if (!scaleModal || !getNsCaps(scaleModal.dep.namespace).can_workload_ops) return;
    setScaleModal({ ...scaleModal, saving: true });
    setNotice(null);
    const { dep, replicas } = scaleModal;
    const res = await apiFetch(
      `${API_BASE}/clusters/${clusterId}/deployments/${encodeURIComponent(dep.namespace)}/${encodeURIComponent(dep.name)}/scale`,
      {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ replicas }),
      }
    );
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setNotice({ kind: "err", text: data.error || "扩缩容失败" });
      setScaleModal((prev) => (prev ? { ...prev, saving: false } : null));
      return;
    }
    setScaleModal(null);
    setNotice({ kind: "ok", text: `已将 ${dep.namespace}/${dep.name} 调整为 ${replicas} 副本` });
    await loadTabData("workloads", selectedNs);
  };

  const handleRestartDeployment = async (dep: ClusterDeploymentInfo) => {
    if (!window.confirm(`确认滚动重启 ${dep.namespace}/${dep.name} 吗？`)) return;
    setNotice(null);
    const res = await apiFetch(
      `${API_BASE}/clusters/${clusterId}/deployments/${encodeURIComponent(dep.namespace)}/${encodeURIComponent(dep.name)}/restart`,
      { method: "POST" }
    );
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setNotice({ kind: "err", text: data.error || "滚动重启失败" });
      return;
    }
    setNotice({ kind: "ok", text: `已触发 ${dep.namespace}/${dep.name} 滚动重启` });
    await loadTabData("workloads", selectedNs);
  };

  const handleDeletePod = async (p: ClusterPodInfo) => {
    if (!window.confirm(`确认删除并重建 Pod「${p.namespace}/${p.name}」吗？控制器会自动拉起新实例。`)) {
      return;
    }
    setNotice(null);
    const res = await apiFetch(
      `${API_BASE}/clusters/${clusterId}/pods/${encodeURIComponent(p.namespace)}/${encodeURIComponent(p.name)}`,
      { method: "DELETE" }
    );
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setNotice({ kind: "err", text: data.error || "删除 Pod 失败" });
      return;
    }
    setNotice({ kind: "ok", text: `已删除 Pod ${p.namespace}/${p.name}，等待控制器重建` });
    setInspected(null);
    await loadTabData("workloads", selectedNs);
  };

  const filteredDeployments = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return deployments.filter((d) => {
      if (onlyUnhealthy && d.ready_replicas >= d.desired_replicas) return false;
      if (!q) return true;
      return (
        d.name.toLowerCase().includes(q) ||
        d.namespace.toLowerCase().includes(q) ||
        d.images.some((img) => img.toLowerCase().includes(q))
      );
    });
  }, [deployments, searchQuery, onlyUnhealthy]);

  const filteredPods = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return pods.filter((p) => {
      if (onlyUnhealthy && p.ready && p.phase === "Running") return false;
      if (!q) return true;
      return (
        p.name.toLowerCase().includes(q) ||
        p.namespace.toLowerCase().includes(q) ||
        p.node_name.toLowerCase().includes(q) ||
        p.reason.toLowerCase().includes(q)
      );
    });
  }, [pods, searchQuery, onlyUnhealthy]);

  const filteredEvents = useMemo(() => {
    return events.filter((e) => !onlyWarnings || e.type === "Warning");
  }, [events, onlyWarnings]);

  const filteredServices = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return (networkCfg?.services || []).filter((s) => {
      if (!q) return true;
      return (
        s.name.toLowerCase().includes(q) ||
        s.namespace.toLowerCase().includes(q) ||
        s.cluster_ip.toLowerCase().includes(q) ||
        s.type.toLowerCase().includes(q)
      );
    });
  }, [networkCfg?.services, searchQuery]);

  const filteredIngresses = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return (networkCfg?.ingresses || []).filter((ing) => {
      if (!q) return true;
      return (
        ing.name.toLowerCase().includes(q) ||
        ing.namespace.toLowerCase().includes(q) ||
        ing.hosts.some((h) => h.toLowerCase().includes(q)) ||
        ing.paths.some((p) => p.toLowerCase().includes(q))
      );
    });
  }, [networkCfg?.ingresses, searchQuery]);

  const filteredConfigMaps = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return (networkCfg?.configmaps || []).filter((cm) => {
      if (!q) return true;
      return (
        cm.name.toLowerCase().includes(q) ||
        cm.namespace.toLowerCase().includes(q) ||
        cm.data_keys.some((k) => k.toLowerCase().includes(q))
      );
    });
  }, [networkCfg?.configmaps, searchQuery]);

  const filteredSecrets = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return (networkCfg?.secrets || []).filter((sec) => {
      if (!q) return true;
      return (
        sec.name.toLowerCase().includes(q) ||
        sec.namespace.toLowerCase().includes(q) ||
        sec.type.toLowerCase().includes(q) ||
        sec.data_keys.some((k) => k.toLowerCase().includes(q))
      );
    });
  }, [networkCfg?.secrets, searchQuery]);

  const filteredPVCs = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return (networkCfg?.pvcs || []).filter((pvc) => {
      if (!q) return true;
      return (
        pvc.name.toLowerCase().includes(q) ||
        pvc.namespace.toLowerCase().includes(q) ||
        pvc.storage_class.toLowerCase().includes(q) ||
        pvc.status.toLowerCase().includes(q)
      );
    });
  }, [networkCfg?.pvcs, searchQuery]);

  const ov = detail?.overview;

  return (
    <div className="space-y-5">
      {/* Top Bar */}
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <Link
            href="/clusters"
            className="inline-flex items-center gap-1.5 text-xs text-slate-400 hover:text-white"
          >
            <ArrowLeft className="h-3.5 w-3.5" />
            返回 K8s 集群列表
          </Link>
          <div className="mt-2 flex flex-wrap items-center gap-2.5">
            <h1 className="text-xl font-semibold tracking-tight text-white">
              {detail?.cluster.name || `集群 #${clusterId}`}
            </h1>
            {detail?.cluster.environment && (
              <span className="rounded bg-slate-800 px-2 py-0.5 font-mono text-[11px] uppercase text-slate-300">
                {detail.cluster.environment}
              </span>
            )}
            <span
              className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-[11px] font-medium ${
                detail?.live
                  ? "bg-emerald-500/15 text-emerald-300"
                  : "bg-amber-500/15 text-amber-300"
              }`}
            >
              <span
                className={`h-1.5 w-1.5 rounded-full ${
                  detail?.live ? "bg-emerald-400" : "bg-amber-400"
                }`}
              />
              {detail?.live
                ? `实时已连通 · ${ov?.k8s_version || detail.cluster.k8s_version}`
                : "未接入真实集群"}
            </span>
          </div>
          {detail?.cluster && (
            <div className="mt-1 flex flex-wrap items-center gap-3 font-mono text-xs text-slate-400">
              <span>{detail.cluster.api_server || "未配置 API Server"}</span>
              {detail.bound_envs?.length > 0 && (
                <span>· 承载环境：{detail.bound_envs.join(", ")}</span>
              )}
            </div>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {canApply && detail?.live && (
            <button
              type="button"
              onClick={() => setShowApplyYAML(true)}
              className="inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-3 py-1.5 text-xs font-medium text-white hover:bg-sky-400"
            >
              <Plus className="h-3.5 w-3.5" />
              创建资源 (YAML)
            </button>
          )}
          {isClusterAdmin && (
            <button
              type="button"
              onClick={handleProbe}
              className="inline-flex items-center gap-1.5 rounded-lg border border-slate-800 bg-slate-900 px-3 py-1.5 text-xs text-slate-300 hover:border-slate-700 hover:text-white"
            >
              <Wifi className="h-3.5 w-3.5" />
              连通性探测
            </button>
          )}
          <button
            type="button"
            onClick={handleRefresh}
            className="inline-flex items-center gap-1.5 rounded-lg border border-slate-800 bg-slate-900 px-3 py-1.5 text-xs text-slate-300 hover:border-slate-700 hover:text-white"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${loading || tabLoading ? "animate-spin" : ""}`} />
            刷新数据
          </button>
        </div>
      </div>

      <ClusterPermissionScope perms={clusterPerms} />

      {/* Notice Banner */}
      {notice && (
        <div
          className={`flex items-center justify-between gap-2 rounded-xl border px-4 py-2.5 text-xs ${
            notice.kind === "ok"
              ? "border-emerald-500/40 bg-emerald-500/10 text-emerald-300"
              : "border-rose-500/40 bg-rose-500/10 text-rose-300"
          }`}
        >
          <span className="inline-flex items-center gap-2">
            {notice.kind === "ok" ? (
              <CheckCircle2 className="h-4 w-4 shrink-0" />
            ) : (
              <AlertCircle className="h-4 w-4 shrink-0" />
            )}
            {notice.text}
          </span>
          <button type="button" onClick={() => setNotice(null)} className="opacity-70 hover:opacity-100">
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

      {/* Unconnected State */}
      {!loading && detail && !detail.live && (
        <div className="rounded-xl border border-amber-500/30 bg-[#0f1629] p-6">
          <div className="flex items-start gap-3">
            <AlertTriangle className="mt-0.5 h-5 w-5 shrink-0 text-amber-400" />
            <div>
              <h2 className="text-sm font-semibold text-white">该集群尚未连接真实的 Kubernetes API</h2>
              <p className="mt-1 text-xs leading-relaxed text-slate-400">
                {detail.error || "请先上传包含内嵌证书或 Token 的 kubeconfig，系统绝不会为未连接集群展示模拟节点数据。"}
              </p>
              <div className="mt-4 flex flex-wrap gap-2">
                <Link
                  href="/clusters"
                  className="inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-sky-400"
                >
                  前往集群列表接入 Kubeconfig
                </Link>
              </div>
            </div>
          </div>
        </div>
      )}

      {!loading && detail && !detail.live && canManageGrants && (
        <details className="rounded-xl border border-slate-800 bg-[#0f1629]">
          <summary className="cursor-pointer px-5 py-3 text-sm font-medium text-white">权限授权</summary>
          <ClusterGrantsTab key={grantRefresh} clusterId={clusterId} namespaces={[]} onChange={reloadPermissions} />
        </details>
      )}

      {/* Connected Console */}
      {detail?.live && ov && (
        <>
          {/* Cluster console tabs */}
          <div className="flex flex-wrap items-center gap-1 border-b border-slate-800 pb-2">
            {(
              [
                { id: "overview", label: `监控大屏与节点 (${ov.node_count})`, icon: Server },
                { id: "workloads", label: isClusterAdmin ? `工作负载 (${ov.pod_total})` : "工作负载", icon: Box },
                { id: "network", label: "网络", icon: Globe },
                { id: "config", label: "配置", icon: FileCode2 },
                { id: "storage", label: isClusterAdmin ? `存储 (${ov.pvc_count || 0})` : "存储", icon: HardDrive },
                { id: "namespaces", label: `命名空间 (${namespaces.length})`, icon: FolderOpen },
                {
                  id: "events",
                  label: isClusterAdmin && ov.warning_events > 0 ? `集群事件 (${ov.warning_events} 告警)` : "集群事件",
                  icon: Activity,
                },
                { id: "grants", label: "权限授权", icon: KeyRound },
              ] as const
            ).map((t) => {
              if (t.id === "grants" && !canManageGrants) return null;
              const Icon = t.icon;
              const active = tab === t.id;
              return (
                <button
                  key={t.id}
                  type="button"
                  onClick={() => setTab(t.id)}
                  className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-medium transition ${
                    active
                      ? "bg-sky-500 text-white"
                      : "text-slate-400 hover:bg-slate-800/70 hover:text-white"
                  }`}
                >
                  <Icon className="h-3.5 w-3.5" />
                  {t.label}
                </button>
              );
            })}
          </div>

          {tab === "grants" && canManageGrants && (
            <ClusterGrantsTab key={grantRefresh} clusterId={clusterId} namespaces={namespaces} onChange={reloadPermissions} />
          )}

          {/* TAB 1: LENS + KUBESPHERE VISUAL DASHBOARD & NODES */}
          {tab === "overview" && (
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
                    <thead className="border-b border-slate-800 bg-slate-900/60 text-[11px] text-slate-400">
                      <tr>
                        <th className="px-4 py-2.5 font-medium">节点名称与角色</th>
                        <th className="px-4 py-2.5 font-medium">状态</th>
                        <th className="px-4 py-2.5 font-medium">IP / 架构 / 版本</th>
                        <th className="px-4 py-2.5 font-medium">CPU 申请 / 可分配</th>
                        <th className="px-4 py-2.5 font-medium">内存 申请 / 可分配</th>
                        <th className="px-4 py-2.5 font-medium">Pods</th>
                        <th className="px-4 py-2.5 text-right font-medium">调度控制</th>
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
                            {n.pod_count} / {n.pod_capacity || "—"}
                          </td>
                          <td
                            className="whitespace-nowrap px-4 py-3 text-right"
                            onClick={(e) => e.stopPropagation()}
                          >
                            {isClusterAdmin ? (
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
          )}

          {/* TAB 2: NAMESPACES */}
          {tab === "namespaces" && (
            <div className="space-y-4">
              <div className="flex flex-wrap items-center justify-between gap-2.5 rounded-xl border border-slate-800 bg-[#0f1629] p-3">
                <div className="relative min-w-[240px] flex-1">
                  <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-slate-500" />
                  <input
                    value={searchQuery}
                    onChange={(e) => setSearchQuery(e.target.value)}
                    placeholder="按命名空间名称筛选..."
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 py-1.5 pl-8 pr-3 text-xs text-white"
                  />
                </div>
                {isClusterAdmin && (
                  <button
                    type="button"
                    onClick={() => setShowCreateNS(true)}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-sky-400"
                  >
                    <Plus className="h-3.5 w-3.5" />
                    新建命名空间
                  </button>
                )}
              </div>

              <div className="overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
                <table className="w-full text-left text-xs">
                  <thead className="border-b border-slate-800 bg-slate-900/60 text-[11px] text-slate-400">
                    <tr>
                      <th className="px-4 py-2.5 font-medium">命名空间</th>
                      <th className="px-4 py-2.5 font-medium">类型</th>
                      <th className="px-4 py-2.5 font-medium">状态</th>
                      <th className="px-4 py-2.5 font-medium">Deployments</th>
                      <th className="px-4 py-2.5 font-medium">Pods</th>
                      <th className="px-4 py-2.5 font-medium">运行时长</th>
                      <th className="px-4 py-2.5 text-right font-medium">快捷查看</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-800/80">
                    {namespaces
                      .filter((ns) => {
                        const q = searchQuery.trim().toLowerCase();
                        return !q || ns.name.toLowerCase().includes(q);
                      })
                      .map((ns) => (
                      <tr key={ns.name} className="hover:bg-slate-800/30">
                        <td className="px-4 py-3 font-mono font-medium text-white">{ns.name}</td>
                        <td className="px-4 py-3">
                          <span
                            className={`rounded px-2 py-0.5 text-[10px] ${
                              ns.is_system
                                ? "bg-slate-800 text-slate-400"
                                : "bg-sky-500/15 text-sky-300"
                            }`}
                          >
                            {ns.is_system ? "系统内置" : "业务空间"}
                          </span>
                        </td>
                        <td className="px-4 py-3">
                          <span className="rounded-full bg-emerald-500/15 px-2 py-0.5 text-[11px] text-emerald-300">
                            {ns.status}
                          </span>
                        </td>
                        <td className="px-4 py-3 font-mono text-slate-200">{ns.deployment_count}</td>
                        <td className="px-4 py-3 font-mono text-slate-200">{ns.pod_count}</td>
                        <td className="px-4 py-3 font-mono text-slate-400">{formatAge(ns.created_at)}</td>
                        <td className="px-4 py-3 text-right">
                          <button
                            type="button"
                            onClick={() => {
                              setSelectedNs(ns.name);
                              setWorkloadSubTab("all");
                              setTab("workloads");
                            }}
                            className="text-xs text-sky-400 hover:underline"
                          >
                            查看工作负载 →
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}

          {/* TAB 3: WORKLOADS & PODS (with StatefulSets, DaemonSets, Jobs, CronJobs + Inspector Drawer) */}
          {tab === "workloads" && (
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
              <div className="flex flex-wrap items-center gap-2.5 rounded-xl border border-slate-800 bg-[#0f1629] p-3">
                <select
                  value={selectedNs}
                  onChange={(e) => setSelectedNs(e.target.value)}
                  className="rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-white"
                >
                  <option value="all">全部命名空间 ({namespaces.length})</option>
                  {namespaces.map((ns) => (
                    <option key={ns.name} value={ns.name}>
                      {ns.name} ({ns.pod_count} Pods)
                    </option>
                  ))}
                </select>
                <div className="relative min-w-[220px] flex-1">
                  <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-slate-500" />
                  <input
                    value={searchQuery}
                    onChange={(e) => setSearchQuery(e.target.value)}
                    placeholder="按 Deployment / Pod 名称、镜像或节点筛选..."
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 py-1.5 pl-8 pr-3 text-xs text-white"
                  />
                </div>
                <label className="inline-flex cursor-pointer items-center gap-1.5 text-xs text-slate-300">
                  <input
                    type="checkbox"
                    checked={onlyUnhealthy}
                    onChange={(e) => setOnlyUnhealthy(e.target.checked)}
                    className="rounded border-slate-700"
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
                                    {getNsCaps(d.namespace).can_workload_ops && (
                                      <>
                                        <button
                                          type="button"
                                          onClick={() =>
                                            setScaleModal({ dep: d, replicas: d.desired_replicas, saving: false })
                                          }
                                          className="inline-flex items-center gap-1 whitespace-nowrap rounded border border-slate-700 bg-slate-900 px-2 py-1 text-[11px] text-slate-300 hover:border-sky-500/50 hover:text-sky-300"
                                        >
                                          <SlidersHorizontal className="h-3 w-3 shrink-0" />
                                          扩缩容
                                        </button>
                                        <button
                                          type="button"
                                          onClick={() => handleRestartDeployment(d)}
                                          className="inline-flex items-center gap-1 whitespace-nowrap rounded border border-slate-700 bg-slate-900 px-2 py-1 text-[11px] text-slate-300 hover:border-amber-500/50 hover:text-amber-300"
                                        >
                                          <RotateCcw className="h-3 w-3 shrink-0" />
                                          滚动重启
                                        </button>
                                      </>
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
                            <tr key={`${s.namespace}/${s.name}`} className="hover:bg-slate-800/30">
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
                            <tr key={`${ds.namespace}/${ds.name}`} className="hover:bg-slate-800/30">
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
                          <div key={`${j.namespace}/${j.name}`} className="flex items-center justify-between gap-2 px-4 py-2.5">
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
                          <div key={`${cj.namespace}/${cj.name}`} className="flex items-center justify-between gap-2 px-4 py-2.5">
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
                                    <span className="font-mono font-medium text-white">{p.name}</span>
                                  </div>
                                  {!healthy && p.diagnosis && (
                                    <div className="mt-1.5 rounded-lg border border-amber-500/30 bg-amber-500/10 px-2.5 py-1.5 text-[11px] text-amber-200">
                                      <div className="font-medium">中文诊断：{p.diagnosis}</div>
                                      {p.suggestion && (
                                        <div className="mt-0.5 text-amber-300/80">{p.suggestion}</div>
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
                                    {getNsCaps(p.namespace).can_logs && (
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
                                    {getNsCaps(p.namespace).can_exec && p.phase === "Running" && (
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
                                    {getNsCaps(p.namespace).can_workload_ops && (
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
          )}

          {/* TAB 4: NETWORK (Services & Ingresses — unified full-width table layout) */}
          {tab === "network" && (
            <div className="space-y-4">
              {/* Sub-type Switcher */}
              <div className="flex flex-wrap items-center gap-1.5">
                {(
                  [
                    { id: "all", label: "全部网络资源" },
                    { id: "services", label: `Services (${networkCfg?.services.length || 0})` },
                    { id: "ingresses", label: `Ingresses (${networkCfg?.ingresses.length || 0})` },
                  ] as const
                ).map((st) => (
                  <button
                    key={st.id}
                    type="button"
                    onClick={() => setNetworkSubTab(st.id)}
                    className={`rounded-lg border px-2.5 py-1 text-[11px] font-medium transition ${
                      networkSubTab === st.id
                        ? "border-sky-500/50 bg-sky-500/15 text-sky-300"
                        : "border-slate-800 bg-[#0f1629] text-slate-400 hover:text-white"
                    }`}
                  >
                    {st.label}
                  </button>
                ))}
              </div>

              {/* Unified Filter Bar */}
              <div className="flex flex-wrap items-center gap-2.5 rounded-xl border border-slate-800 bg-[#0f1629] p-3">
                <select
                  value={selectedNs}
                  onChange={(e) => setSelectedNs(e.target.value)}
                  className="rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-white"
                >
                  <option value="all">全部命名空间 ({namespaces.length})</option>
                  {namespaces.map((ns) => (
                    <option key={ns.name} value={ns.name}>
                      {ns.name}
                    </option>
                  ))}
                </select>
                <div className="relative min-w-[220px] flex-1">
                  <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-slate-500" />
                  <input
                    value={searchQuery}
                    onChange={(e) => setSearchQuery(e.target.value)}
                    placeholder="按 Service / Ingress 名称、ClusterIP 或域名筛选..."
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 py-1.5 pl-8 pr-3 text-xs text-white"
                  />
                </div>
              </div>

              {/* Services Full-Width Table */}
              {(networkSubTab === "all" || networkSubTab === "services") && (
                <div className="overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
                  <div className="flex items-center justify-between border-b border-slate-800 px-4 py-3">
                    <h2 className="text-sm font-semibold text-white">
                      Services ({filteredServices.length})
                    </h2>
                    <span className="text-[11px] text-slate-400">点击任意行打开右侧详情与选择器</span>
                  </div>
                  <div className="overflow-x-auto">
                    <table className="w-full text-left text-xs">
                      <thead className="border-b border-slate-800 bg-slate-900/60 text-[11px] text-slate-400">
                        <tr>
                          <th className="px-4 py-2.5 font-medium">命名空间 / 名称</th>
                          <th className="px-4 py-2.5 font-medium">类型</th>
                          <th className="px-4 py-2.5 font-medium">Cluster IP</th>
                          <th className="px-4 py-2.5 font-medium">端口映射</th>
                          <th className="px-4 py-2.5 text-right font-medium">运行时长</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-slate-800/80">
                        {filteredServices.length === 0 ? (
                          <tr>
                            <td colSpan={5} className="px-4 py-8 text-center text-slate-500">
                              当前筛选条件下暂无 Service
                            </td>
                          </tr>
                        ) : (
                          filteredServices.map((s) => (
                            <tr
                              key={`${s.namespace}/${s.name}`}
                              onClick={() =>
                                setInspected({ target: { kind: "Service", data: s }, tab: "overview" })
                              }
                              className="cursor-pointer hover:bg-slate-800/30"
                            >
                              <td className="px-4 py-3">
                                <div className="flex items-center gap-2">
                                  <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
                                    {s.namespace}
                                  </span>
                                  <span className="font-mono font-medium text-white">{s.name}</span>
                                </div>
                              </td>
                              <td className="whitespace-nowrap px-4 py-3">
                                <span className="rounded bg-sky-500/15 px-2 py-0.5 font-mono text-[10px] text-sky-300">
                                  {s.type}
                                </span>
                              </td>
                              <td className="whitespace-nowrap px-4 py-3 font-mono text-slate-300">
                                {s.cluster_ip || "None"}
                              </td>
                              <td className="px-4 py-3 font-mono text-[11px] text-slate-300">
                                {s.ports.join(", ") || "—"}
                              </td>
                              <td className="whitespace-nowrap px-4 py-3 text-right font-mono text-slate-400">
                                {formatAge(s.created_at)}
                              </td>
                            </tr>
                          ))
                        )}
                      </tbody>
                    </table>
                  </div>
                </div>
              )}

              {/* Ingresses Full-Width Table */}
              {(networkSubTab === "all" || networkSubTab === "ingresses") && (
                <div className="overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
                  <div className="flex items-center justify-between border-b border-slate-800 px-4 py-3">
                    <h2 className="text-sm font-semibold text-white">
                      Ingresses ({filteredIngresses.length})
                    </h2>
                    <span className="text-[11px] text-slate-400">点击任意行查看转发规则与关联事件</span>
                  </div>
                  <div className="overflow-x-auto">
                    <table className="w-full text-left text-xs">
                      <thead className="border-b border-slate-800 bg-slate-900/60 text-[11px] text-slate-400">
                        <tr>
                          <th className="px-4 py-2.5 font-medium">命名空间 / 名称</th>
                          <th className="px-4 py-2.5 font-medium">Class</th>
                          <th className="px-4 py-2.5 font-medium">域名与路径转发</th>
                          <th className="px-4 py-2.5 font-medium">TLS</th>
                          <th className="px-4 py-2.5 text-right font-medium">运行时长</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-slate-800/80">
                        {filteredIngresses.length === 0 ? (
                          <tr>
                            <td colSpan={5} className="px-4 py-8 text-center text-slate-500">
                              当前筛选条件下暂无 Ingress 路由
                            </td>
                          </tr>
                        ) : (
                          filteredIngresses.map((ing) => (
                            <tr
                              key={`${ing.namespace}/${ing.name}`}
                              onClick={() =>
                                setInspected({ target: { kind: "Ingress", data: ing }, tab: "overview" })
                              }
                              className="cursor-pointer hover:bg-slate-800/30"
                            >
                              <td className="px-4 py-3">
                                <div className="flex items-center gap-2">
                                  <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
                                    {ing.namespace}
                                  </span>
                                  <span className="font-mono font-medium text-white">{ing.name}</span>
                                </div>
                              </td>
                              <td className="whitespace-nowrap px-4 py-3 font-mono text-slate-400">
                                {ing.class_name || "default"}
                              </td>
                              <td className="px-4 py-3 font-mono text-[11px] text-sky-300">
                                {(ing.paths.length ? ing.paths : ing.hosts).join(" · ") || "—"}
                              </td>
                              <td className="whitespace-nowrap px-4 py-3">
                                <span
                                  className={`rounded-full px-2 py-0.5 text-[10px] ${
                                    ing.tls
                                      ? "bg-emerald-500/15 text-emerald-300"
                                      : "bg-slate-800 text-slate-400"
                                  }`}
                                >
                                  {ing.tls ? "HTTPS/TLS" : "HTTP"}
                                </span>
                              </td>
                              <td className="whitespace-nowrap px-4 py-3 text-right font-mono text-slate-400">
                                {formatAge(ing.created_at)}
                              </td>
                            </tr>
                          ))
                        )}
                      </tbody>
                    </table>
                  </div>
                </div>
              )}
            </div>
          )}

          {/* TAB 5: CONFIG (ConfigMaps & Secrets — unified full-width table layout) */}
          {tab === "config" && (
            <div className="space-y-4">
              {/* Sub-type Switcher */}
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-1.5">
                  {(
                    [
                      { id: "all", label: "全部配置资源" },
                      { id: "configmaps", label: `ConfigMaps (${networkCfg?.configmaps.length || 0})` },
                      { id: "secrets", label: `Secrets (${networkCfg?.secrets.length || 0})` },
                    ] as const
                  ).map((st) => (
                    <button
                      key={st.id}
                      type="button"
                      onClick={() => setConfigSubTab(st.id)}
                      className={`rounded-lg border px-2.5 py-1 text-[11px] font-medium transition ${
                        configSubTab === st.id
                          ? "border-sky-500/50 bg-sky-500/15 text-sky-300"
                          : "border-slate-800 bg-[#0f1629] text-slate-400 hover:text-white"
                      }`}
                    >
                      {st.label}
                    </button>
                  ))}
                </div>
                <div className="flex flex-wrap items-center gap-3">
                  <span className="inline-flex items-center gap-1.5 text-[11px] text-slate-400">
                    <Lock className="h-3.5 w-3.5 text-emerald-400" />
                    Secret 默认安全脱敏，永不回显密文
                  </span>
                  {(canEditConfig || canApply) && (
                    <div className="flex flex-wrap items-center gap-2">
                      {canEditConfig && <button
                        type="button"
                        onClick={() => setShowCreateCM(true)}
                        className="inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-3 py-1.5 text-xs font-medium text-white hover:bg-sky-400"
                      >
                        <Plus className="h-3.5 w-3.5" />
                        新建 ConfigMap
                      </button>}
                      {canApply && <button
                        type="button"
                        onClick={() => setShowCreateSecret(true)}
                        className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-500 px-3 py-1.5 text-xs font-medium text-white hover:bg-emerald-400"
                      >
                        <KeyRound className="h-3.5 w-3.5" />
                        新建 Secret
                      </button>}
                    </div>
                  )}
                </div>
              </div>

              {/* Unified Filter Bar */}
              <div className="flex flex-wrap items-center gap-2.5 rounded-xl border border-slate-800 bg-[#0f1629] p-3">
                <select
                  value={selectedNs}
                  onChange={(e) => setSelectedNs(e.target.value)}
                  className="rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-white"
                >
                  <option value="all">全部命名空间 ({namespaces.length})</option>
                  {namespaces.map((ns) => (
                    <option key={ns.name} value={ns.name}>
                      {ns.name}
                    </option>
                  ))}
                </select>
                <div className="relative min-w-[220px] flex-1">
                  <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-slate-500" />
                  <input
                    value={searchQuery}
                    onChange={(e) => setSearchQuery(e.target.value)}
                    placeholder="按 ConfigMap / Secret 名称、类型或 Key 名筛选..."
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 py-1.5 pl-8 pr-3 text-xs text-white"
                  />
                </div>
              </div>

              {/* ConfigMaps Full-Width Table */}
              {(configSubTab === "all" || configSubTab === "configmaps") && (
                <div className="overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
                  <div className="flex items-center justify-between border-b border-slate-800 px-4 py-3">
                    <h2 className="text-sm font-semibold text-white">
                      ConfigMaps ({filteredConfigMaps.length})
                    </h2>
                    <span className="text-[11px] text-slate-400">点击任意行在右侧抽屉查看并复制配置键值</span>
                  </div>
                  <div className="overflow-x-auto">
                    <table className="w-full text-left text-xs">
                      <thead className="border-b border-slate-800 bg-slate-900/60 text-[11px] text-slate-400">
                        <tr>
                          <th className="px-4 py-2.5 font-medium">命名空间 / 名称</th>
                          <th className="px-4 py-2.5 font-medium">配置项数</th>
                          <th className="px-4 py-2.5 font-medium">Keys 预览</th>
                          <th className="px-4 py-2.5 text-right font-medium">运行时长</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-slate-800/80">
                        {filteredConfigMaps.length === 0 ? (
                          <tr>
                            <td colSpan={4} className="px-4 py-8 text-center text-slate-500">
                              当前筛选条件下暂无 ConfigMap
                            </td>
                          </tr>
                        ) : (
                          filteredConfigMaps.map((cm) => (
                            <tr
                              key={`${cm.namespace}/${cm.name}`}
                              onClick={() =>
                                setInspected({ target: { kind: "ConfigMap", data: cm }, tab: "overview" })
                              }
                              className="cursor-pointer hover:bg-slate-800/30"
                            >
                              <td className="px-4 py-3">
                                <div className="flex items-center gap-2">
                                  <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
                                    {cm.namespace}
                                  </span>
                                  <span className="font-mono font-medium text-white">{cm.name}</span>
                                </div>
                              </td>
                              <td className="whitespace-nowrap px-4 py-3 font-mono text-slate-200">
                                {cm.data_keys.length} 项
                              </td>
                              <td className="px-4 py-3">
                                <div className="flex flex-wrap gap-1">
                                  {cm.data_keys.slice(0, 4).map((k) => (
                                    <span
                                      key={k}
                                      className="rounded border border-slate-800 bg-slate-950 px-1.5 py-0.5 font-mono text-[10px] text-slate-300"
                                    >
                                      {k}
                                    </span>
                                  ))}
                                  {cm.data_keys.length > 4 && (
                                    <span className="text-[10px] text-slate-500">
                                      +{cm.data_keys.length - 4}
                                    </span>
                                  )}
                                </div>
                              </td>
                              <td className="whitespace-nowrap px-4 py-3 text-right font-mono text-slate-400">
                                {formatAge(cm.created_at)}
                              </td>
                            </tr>
                          ))
                        )}
                      </tbody>
                    </table>
                  </div>
                </div>
              )}

              {/* Secrets Full-Width Table */}
              {(configSubTab === "all" || configSubTab === "secrets") && (
                <div className="overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
                  <div className="flex items-center justify-between border-b border-slate-800 px-4 py-3">
                    <div className="flex items-center gap-2">
                      <KeyRound className="h-4 w-4 text-emerald-400" />
                      <h2 className="text-sm font-semibold text-white">
                        Secrets ({filteredSecrets.length})
                      </h2>
                    </div>
                    <span className="text-[11px] text-slate-400">仅展示键名与类型，点击查看详情</span>
                  </div>
                  <div className="overflow-x-auto">
                    <table className="w-full text-left text-xs">
                      <thead className="border-b border-slate-800 bg-slate-900/60 text-[11px] text-slate-400">
                        <tr>
                          <th className="px-4 py-2.5 font-medium">命名空间 / 名称</th>
                          <th className="px-4 py-2.5 font-medium">Secret 类型</th>
                          <th className="px-4 py-2.5 font-medium">脱敏键名</th>
                          <th className="px-4 py-2.5 text-right font-medium">运行时长</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-slate-800/80">
                        {filteredSecrets.length === 0 ? (
                          <tr>
                            <td colSpan={4} className="px-4 py-8 text-center text-slate-500">
                              当前筛选条件下暂无 Secret
                            </td>
                          </tr>
                        ) : (
                          filteredSecrets.map((sec) => (
                            <tr
                              key={`${sec.namespace}/${sec.name}`}
                              onClick={() =>
                                setInspected({ target: { kind: "Secret", data: sec }, tab: "overview" })
                              }
                              className="cursor-pointer hover:bg-slate-800/30"
                            >
                              <td className="px-4 py-3">
                                <div className="flex items-center gap-2">
                                  <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
                                    {sec.namespace}
                                  </span>
                                  <span className="font-mono font-medium text-white">{sec.name}</span>
                                </div>
                              </td>
                              <td className="whitespace-nowrap px-4 py-3 font-mono text-[11px] text-slate-300">
                                {sec.type}
                              </td>
                              <td className="px-4 py-3">
                                <div className="flex flex-wrap gap-1">
                                  {sec.data_keys.slice(0, 4).map((k) => (
                                    <span
                                      key={k}
                                      className="rounded border border-emerald-500/20 bg-emerald-500/10 px-1.5 py-0.5 font-mono text-[10px] text-emerald-300"
                                    >
                                      {k}: ••••
                                    </span>
                                  ))}
                                  {sec.data_keys.length > 4 && (
                                    <span className="text-[10px] text-slate-500">
                                      +{sec.data_keys.length - 4}
                                    </span>
                                  )}
                                </div>
                              </td>
                              <td className="whitespace-nowrap px-4 py-3 text-right font-mono text-slate-400">
                                {formatAge(sec.created_at)}
                              </td>
                            </tr>
                          ))
                        )}
                      </tbody>
                    </table>
                  </div>
                </div>
              )}
            </div>
          )}

          {/* TAB 6: STORAGE (PersistentVolumeClaims — unified full-width table layout) */}
          {tab === "storage" && (
            <div className="space-y-4">
              {/* Unified Filter Bar */}
              <div className="flex flex-wrap items-center gap-2.5 rounded-xl border border-slate-800 bg-[#0f1629] p-3">
                <select
                  value={selectedNs}
                  onChange={(e) => setSelectedNs(e.target.value)}
                  className="rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-white"
                >
                  <option value="all">全部命名空间 ({namespaces.length})</option>
                  {namespaces.map((ns) => (
                    <option key={ns.name} value={ns.name}>
                      {ns.name}
                    </option>
                  ))}
                </select>
                <div className="relative min-w-[220px] flex-1">
                  <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-slate-500" />
                  <input
                    value={searchQuery}
                    onChange={(e) => setSearchQuery(e.target.value)}
                    placeholder="按 PVC 名称、StorageClass 或状态筛选..."
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 py-1.5 pl-8 pr-3 text-xs text-white"
                  />
                </div>
                {canApply && (
                  <button
                    type="button"
                    onClick={() => setShowCreatePVC(true)}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-sky-400"
                  >
                    <Plus className="h-3.5 w-3.5" />
                    新建存储卷 (PVC)
                  </button>
                )}
              </div>

              {/* PVCs Full-Width Table */}
              <div className="overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
                <div className="flex items-center justify-between border-b border-slate-800 px-4 py-3">
                  <h2 className="text-sm font-semibold text-white">
                    PersistentVolumeClaims ({filteredPVCs.length})
                  </h2>
                  <span className="text-[11px] text-slate-400">点击任意行打开右侧存储详情与关联事件</span>
                </div>
                <div className="overflow-x-auto">
                  <table className="w-full text-left text-xs">
                    <thead className="border-b border-slate-800 bg-slate-900/60 text-[11px] text-slate-400">
                      <tr>
                        <th className="px-4 py-2.5 font-medium">命名空间 / PVC 名称</th>
                        <th className="px-4 py-2.5 font-medium">状态</th>
                        <th className="px-4 py-2.5 font-medium">容量</th>
                        <th className="px-4 py-2.5 font-medium">StorageClass</th>
                        <th className="px-4 py-2.5 font-medium">访问模式</th>
                        <th className="px-4 py-2.5 font-medium">绑定卷 (PV)</th>
                        <th className="px-4 py-2.5 text-right font-medium">运行时长</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-slate-800/80">
                      {filteredPVCs.length === 0 ? (
                        <tr>
                          <td colSpan={7} className="px-4 py-10 text-center text-slate-500">
                            当前筛选条件下暂无持久化存储卷（PVC）
                          </td>
                        </tr>
                      ) : (
                        filteredPVCs.map((pvc) => (
                          <tr
                            key={`${pvc.namespace}/${pvc.name}`}
                            onClick={() =>
                              setInspected({
                                target: { kind: "PersistentVolumeClaim", data: pvc },
                                tab: "overview",
                              })
                            }
                            className="cursor-pointer hover:bg-slate-800/30"
                          >
                            <td className="px-4 py-3">
                              <div className="flex items-center gap-2">
                                <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
                                  {pvc.namespace}
                                </span>
                                <span className="font-mono font-medium text-white">{pvc.name}</span>
                              </div>
                            </td>
                            <td className="whitespace-nowrap px-4 py-3">
                              <span
                                className={`rounded-full px-2 py-0.5 text-[10px] ${
                                  pvc.status === "Bound"
                                    ? "bg-emerald-500/15 text-emerald-300"
                                    : "bg-amber-500/15 text-amber-300"
                                }`}
                              >
                                {pvc.status}
                              </span>
                            </td>
                            <td className="whitespace-nowrap px-4 py-3 font-mono font-medium text-white">
                              {pvc.capacity || "—"}
                            </td>
                            <td className="whitespace-nowrap px-4 py-3 font-mono text-slate-300">
                              {pvc.storage_class || "default"}
                            </td>
                            <td className="whitespace-nowrap px-4 py-3 font-mono text-[11px] text-slate-400">
                              {pvc.access_modes.join(", ") || "—"}
                            </td>
                            <td className="max-w-[180px] truncate px-4 py-3 font-mono text-[11px] text-slate-400">
                              {pvc.volume_name || "待分配"}
                            </td>
                            <td className="whitespace-nowrap px-4 py-3 text-right font-mono text-slate-400">
                              {formatAge(pvc.created_at)}
                            </td>
                          </tr>
                        ))
                      )}
                    </tbody>
                  </table>
                </div>
              </div>
            </div>
          )}

          {/* TAB 5: EVENTS */}
          {tab === "events" && (
            <div className="space-y-4">
              <div className="flex flex-wrap items-center gap-3 rounded-xl border border-slate-800 bg-[#0f1629] p-3">
                <select
                  value={selectedNs}
                  onChange={(e) => setSelectedNs(e.target.value)}
                  className="rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-white"
                >
                  <option value="all">全部命名空间</option>
                  {namespaces.map((ns) => (
                    <option key={ns.name} value={ns.name}>
                      {ns.name}
                    </option>
                  ))}
                </select>
                <label className="inline-flex cursor-pointer items-center gap-1.5 text-xs text-slate-300">
                  <input
                    type="checkbox"
                    checked={onlyWarnings}
                    onChange={(e) => setOnlyWarnings(e.target.checked)}
                    className="rounded border-slate-700"
                  />
                  仅看告警事件 (Warning)
                </label>
                <span className="ml-auto text-xs text-slate-500">
                  共 {filteredEvents.length} 条最新事件
                </span>
              </div>

              <div className="divide-y divide-slate-800/80 overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
                {filteredEvents.length === 0 ? (
                  <div className="px-4 py-10 text-center text-xs text-slate-500">
                    暂无匹配的集群事件
                  </div>
                ) : (
                  filteredEvents.map((ev, idx) => (
                    <div key={`${ev.namespace}-${ev.object_name}-${ev.reason}-${idx}`} className="px-4 py-3 text-xs">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="flex flex-wrap items-center gap-2">
                          <span
                            className={`rounded-full px-2 py-0.5 text-[10px] font-medium ${
                              ev.type === "Warning"
                                ? "bg-amber-500/15 text-amber-300"
                                : "bg-slate-800 text-slate-300"
                            }`}
                          >
                            {ev.type}
                          </span>
                          <span className="font-mono font-medium text-white">{ev.reason}</span>
                          <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
                            {ev.namespace}
                          </span>
                          <span className="font-mono text-slate-300">
                            {ev.object_kind}/{ev.object_name}
                          </span>
                        </div>
                        <div className="font-mono text-[11px] text-slate-500">
                          ×{ev.count} · {formatAge(ev.last_timestamp)} 前
                        </div>
                      </div>
                      <div className="mt-1.5 font-mono text-[11px] text-slate-300">{ev.message}</div>
                      {ev.diagnosis && (
                        <div className="mt-1 text-[11px] text-sky-300">中文解读：{ev.diagnosis}</div>
                      )}
                    </div>
                  ))
                )}
              </div>
            </div>
          )}
        </>
      )}

      {/* Lens-style Slide-Over Resource Inspector Drawer */}
      <ClusterInspectorDrawer
        clusterId={clusterId}
        target={inspected?.target || null}
        initialTab={inspected?.tab || "overview"}
        clusterPerms={clusterPerms}
        onClose={() => setInspected(null)}
        onToggleCordon={handleToggleCordon}
        onOpenScale={(dep) => setScaleModal({ dep, replicas: dep.desired_replicas, saving: false })}
        onRestartDeployment={handleRestartDeployment}
        onDeletePod={handleDeletePod}
        onResourceMutated={handleResourceMutated}
      />

      {/* Production Create Resource Modals */}
      <ApplyYAMLModal
        open={showApplyYAML && canApply}
        allowedNamespaces={isClusterAdmin ? undefined : allowed.can_apply_delete}
        clusterId={clusterId}
        namespaces={namespaces}
        selectedNs={selectedNs}
        onClose={() => setShowApplyYAML(false)}
        onSuccess={(msg) => void handleResourceMutated(msg, false)}
      />
      <ConfigMapFormModal
        open={showCreateCM && canEditConfig}
        allowedNamespaces={isClusterAdmin ? undefined : allowed.can_edit_config}
        clusterId={clusterId}
        namespaces={namespaces}
        selectedNs={selectedNs}
        onClose={() => setShowCreateCM(false)}
        onSuccess={(msg) => void handleResourceMutated(msg, false)}
      />
      <SecretFormModal
        open={showCreateSecret && canApply}
        allowedNamespaces={isClusterAdmin ? undefined : allowed.can_apply_delete}
        clusterId={clusterId}
        namespaces={namespaces}
        selectedNs={selectedNs}
        onClose={() => setShowCreateSecret(false)}
        onSuccess={(msg) => void handleResourceMutated(msg, false)}
      />
      <PVCFormModal
        open={showCreatePVC && canApply}
        allowedNamespaces={isClusterAdmin ? undefined : allowed.can_apply_delete}
        clusterId={clusterId}
        namespaces={namespaces}
        selectedNs={selectedNs}
        onClose={() => setShowCreatePVC(false)}
        onSuccess={(msg) => void handleResourceMutated(msg, false)}
      />
      <NamespaceFormModal
        open={showCreateNS && isClusterAdmin}
        clusterId={clusterId}
        onClose={() => setShowCreateNS(false)}
        onSuccess={(msg) => void handleResourceMutated(msg, false)}
      />

      {/* Scale Deployment Modal */}
      {scaleModal && getNsCaps(scaleModal.dep.namespace).can_workload_ops && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm">
          <div className="w-full max-w-md rounded-xl border border-slate-700 bg-[#0d1425] p-5 shadow-2xl">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-semibold text-white">调整 Deployment 副本数</h3>
              <button
                type="button"
                onClick={() => setScaleModal(null)}
                className="rounded p-1 text-slate-400 hover:bg-slate-800 hover:text-white"
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            <p className="mt-1 font-mono text-xs text-slate-400">
              {scaleModal.dep.namespace}/{scaleModal.dep.name}（当前期望 {scaleModal.dep.desired_replicas} · 就绪 {scaleModal.dep.ready_replicas}）
            </p>
            <div className="mt-4">
              <label className="mb-1.5 block text-xs text-slate-300">目标副本数（0 ~ 100）</label>
              <input
                type="number"
                min={0}
                max={100}
                value={scaleModal.replicas}
                onChange={(e) =>
                  setScaleModal({
                    ...scaleModal,
                    replicas: Math.max(0, Math.min(100, Number(e.target.value) || 0)),
                  })
                }
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-sm text-white"
              />
            </div>
            <div className="mt-5 flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setScaleModal(null)}
                className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300 hover:bg-slate-800"
              >
                取消
              </button>
              <button
                type="button"
                disabled={scaleModal.saving}
                onClick={handleScaleSubmit}
                className="rounded-lg bg-sky-500 px-4 py-1.5 text-xs font-medium text-white hover:bg-sky-400 disabled:opacity-50"
              >
                {scaleModal.saving ? "应用中..." : "确认扩缩容"}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
