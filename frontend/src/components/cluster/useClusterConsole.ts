import type { ConfigSubTab, NetworkSubTab, TabId, WorkloadSubTab } from "./tabs";
import type { InspectedTarget } from "@/components/ClusterInspectorDrawer";
import { useGovernance } from "@/components/UserContext";
import { apiFetch } from "@/lib/api";
import { canApplyKind, getActionDecision, hasGlobalPermission } from "@/lib/clusterPermissions";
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
  ClusterNodeInfo,
  ClusterPermissionSummary,
  ClusterPodInfo,
  ClusterStatefulSetInfo,
} from "@/lib/types";
import { useCallback, useEffect, useMemo, useState } from "react";

export function useClusterConsole(clusterId: string, clusterPerms: ClusterPermissionSummary, reloadPermissions: () => void) {
  const { refreshGovernance } = useGovernance();
  const isClusterAdmin = clusterPerms.is_cluster_admin;
  const canManageGrants = hasGlobalPermission(clusterPerms, "grant:manage");
  const createNamespace = hasGlobalPermission(clusterPerms, "cluster:namespace_create");
  const decision = (ns: string, code: string) => getActionDecision(clusterPerms, ns, code);
  const allowed = useMemo(() => {
    const namespaces = Object.keys(clusterPerms.namespaces);
    const list = (code: string) =>
      namespaces.filter((ns) => getActionDecision(clusterPerms, ns, code).decision === "allow");
    return {
      yaml: namespaces.filter((ns) =>
        ["deployment", "service", "ingress", "configmap", "secret", "pvc"].some((kind) =>
          canApplyKind(clusterPerms, ns, kind),
        ),
      ),
      configMap: list("resource:configmap_write"),
      secret: list("resource:secret_rotate"),
      pvc: list("resource:pvc_create"),
    };
  }, [clusterPerms]);
  const canApply = allowed.yaml.length > 0;
  const canEditConfig = allowed.configMap.length > 0;
  const canCreateSecret = allowed.secret.length > 0;
  const canCreatePVC = allowed.pvc.length > 0;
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
  const [eventCounts, setEventCounts] = useState({ warning: 0, normal: 0, total: 0 });

  const [selectedNs, setSelectedNs] = useState<string>("all");
  const [searchQuery, setSearchQuery] = useState<string>("");
  const [onlyUnhealthy, setOnlyUnhealthy] = useState<boolean>(false);
  const [eventTypeFilter, setEventTypeFilter] = useState<"all" | "Warning" | "Normal">("all");
  const [eventKindFilter, setEventKindFilter] = useState<string>("all");
  const [eventQuery, setEventQuery] = useState<string>("");
  const [debouncedEventQuery, setDebouncedEventQuery] = useState<string>("");

  const [loading, setLoading] = useState<boolean>(true);
  const [tabLoading, setTabLoading] = useState<boolean>(false);
  const [notice, setNotice] = useState<{ kind: "ok" | "err"; text: string; approval?: boolean } | null>(null);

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
  const [scaleModal, setScaleModal] = useState<ClusterDeploymentInfo | null>(null);
  const [drainModalNode, setDrainModalNode] = useState<ClusterNodeInfo | null>(null);

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedEventQuery(eventQuery.trim()), 220);
    return () => window.clearTimeout(timer);
  }, [eventQuery]);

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
          const params = new URLSearchParams({ limit: "100" });
          if (ns && ns !== "all") params.set("namespace", ns);
          if (eventTypeFilter !== "all") params.set("type", eventTypeFilter);
          if (eventKindFilter !== "all") params.set("kind", eventKindFilter);
          if (debouncedEventQuery) params.set("q", debouncedEventQuery);
          const res = await apiFetch(`${API_BASE}/clusters/${clusterId}/events?${params.toString()}`);
          const data = await res.json().catch(() => ({}));
          if (res.ok) {
            const list: ClusterEventInfo[] = data.events || [];
            setEvents(list);
            setEventCounts({
              warning: typeof data.warning_count === "number" ? data.warning_count : list.filter((e) => e.type === "Warning").length,
              normal: typeof data.normal_count === "number" ? data.normal_count : list.filter((e) => e.type !== "Warning").length,
              total: typeof data.total === "number" ? data.total : list.length,
            });
          }
        }
      } finally {
        setTabLoading(false);
      }
    },
    [clusterId, detail?.live, eventTypeFilter, eventKindFilter, debouncedEventQuery]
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

  const filteredEvents = events;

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

  return {
    refreshGovernance, isClusterAdmin, canManageGrants, createNamespace, decision,
    allowed, canApply, canEditConfig, canCreateSecret, canCreatePVC,
    grantRefresh, tab, setTab, workloadSubTab, setWorkloadSubTab,
    networkSubTab, setNetworkSubTab, configSubTab, setConfigSubTab, autoRefresh,
    setAutoRefresh, detail, namespaces, deployments, statefulsets,
    daemonsets, jobs, cronjobs, pods, networkCfg,
    events, eventCounts, selectedNs, setSelectedNs, searchQuery, setSearchQuery,
    onlyUnhealthy, setOnlyUnhealthy, eventTypeFilter, setEventTypeFilter,
    eventKindFilter, setEventKindFilter, eventQuery, setEventQuery, loading,
    tabLoading, notice, setNotice, showApplyYAML, setShowApplyYAML,
    showCreateCM, setShowCreateCM, showCreateSecret, setShowCreateSecret, showCreatePVC,
    setShowCreatePVC, showCreateNS, setShowCreateNS, inspected, setInspected,
    scaleModal, setScaleModal, drainModalNode, setDrainModalNode, loadOverview, loadTabData, handleResourceMutated, handleRefresh,
    handleProbe, handleToggleCordon, handleRestartDeployment, handleDeletePod, filteredDeployments,
    filteredPods, filteredEvents, filteredServices, filteredIngresses, filteredConfigMaps,
    filteredSecrets, filteredPVCs, ov,
  };
}
