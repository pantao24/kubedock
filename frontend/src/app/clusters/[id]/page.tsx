"use client";

import {
  ApplyYAMLModal,
  ConfigMapFormModal,
  NamespaceFormModal,
  PVCFormModal,
  SecretFormModal,
} from "@/components/ClusterCreateModals";
import ClusterInspectorDrawer from "@/components/ClusterInspectorDrawer";
import ClusterPermissionScope from "@/components/ClusterPermissionScope";
import { ScaleDialog } from "@/components/DeploymentScale";
import { useGovernance } from "@/components/UserContext";
import ClusterConfigTab from "@/components/cluster/ClusterConfigTab";
import ClusterEventsTab from "@/components/cluster/ClusterEventsTab";
import ClusterGrantsTab from "@/components/cluster/ClusterGrantsTab";
import ClusterNamespacesTab from "@/components/cluster/ClusterNamespacesTab";
import ClusterNetworkTab from "@/components/cluster/ClusterNetworkTab";
import ClusterOverviewTab from "@/components/cluster/ClusterOverviewTab";
import ClusterStorageTab from "@/components/cluster/ClusterStorageTab";
import ClusterWorkloadsTab from "@/components/cluster/ClusterWorkloadsTab";
import NodeDrainModal from "@/components/cluster/NodeDrainModal";
import { rbacRequest } from "@/lib/api";
import { hasGlobalPermission } from "@/lib/clusterPermissions";
import { ClusterPermissionSummary } from "@/lib/types";
import {
  Activity,
  AlertCircle,
  AlertTriangle,
  ArrowRight,
  Box,
  CheckCircle2,
  FileCode2,
  FolderOpen,
  Globe,
  HardDrive,
  KeyRound,
  Plus,
  RefreshCw,
  Server,
  Wifi,
  X
} from "lucide-react";
import Link from "next/link";
import { useParams } from "next/navigation";
import React, { useEffect, useState } from "react";

import { useClusterConsole } from "@/components/cluster/useClusterConsole";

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
  const scope = JSON.stringify([perms.namespaces, perms.permissions]);
  return <ClusterConsole key={`${clusterId}:${username}:${scope}`} clusterId={clusterId} clusterPerms={perms} reloadPermissions={reload} />;
}

function ClusterConsole({ clusterId, clusterPerms, reloadPermissions }: {
  clusterId: string;
  clusterPerms: ClusterPermissionSummary;
  reloadPermissions: () => void;
}) {
  const {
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
  } = useClusterConsole(clusterId, clusterPerms, reloadPermissions);

  return (
    <div className="space-y-5">
      {/* Top Bar */}
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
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
          {hasGlobalPermission(clusterPerms, "cluster:test") && (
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
            {notice.approval && (
              <Link href="/itsm/tickets" className="inline-flex items-center gap-1 font-semibold underline underline-offset-4">
                前往审批中心查看 <ArrowRight size={14} />
              </Link>
            )}
          </span>
          <button aria-label="关闭集群通知" type="button" onClick={() => setNotice(null)} className="opacity-70 hover:opacity-100">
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
            <ClusterGrantsTab
              key={grantRefresh}
              clusterId={clusterId}
              namespaces={namespaces}
              onChange={reloadPermissions}
            />
          )}

          {/* TAB 1: LENS + KUBESPHERE VISUAL DASHBOARD & NODES */}
          {tab === "overview" && (
            <ClusterOverviewTab
              ov={ov}
              detail={detail}
              autoRefresh={autoRefresh}
              setAutoRefresh={setAutoRefresh}
              setSelectedNs={setSelectedNs}
              setOnlyUnhealthy={setOnlyUnhealthy}
              setWorkloadSubTab={setWorkloadSubTab}
              setTab={setTab}
              setInspected={setInspected}
              clusterPerms={clusterPerms}
              handleToggleCordon={handleToggleCordon}
              onOpenDrain={(node) => setDrainModalNode(node)}
            />
          )}

          {/* TAB 2: NAMESPACES */}
          {tab === "namespaces" && (
            <ClusterNamespacesTab
              searchQuery={searchQuery}
              setSearchQuery={setSearchQuery}
              createNamespace={createNamespace}
              setShowCreateNS={setShowCreateNS}
              namespaces={namespaces}
              setSelectedNs={setSelectedNs}
              setWorkloadSubTab={setWorkloadSubTab}
              setTab={setTab}
            />
          )}

          {/* TAB 3: WORKLOADS & PODS (with StatefulSets, DaemonSets, Jobs, CronJobs + Inspector Drawer) */}
          {tab === "workloads" && (
            <ClusterWorkloadsTab
              deployments={deployments}
              statefulsets={statefulsets}
              daemonsets={daemonsets}
              jobs={jobs}
              cronjobs={cronjobs}
              pods={pods}
              setWorkloadSubTab={setWorkloadSubTab}
              workloadSubTab={workloadSubTab}
              selectedNs={selectedNs}
              setSelectedNs={setSelectedNs}
              namespaces={namespaces}
              searchQuery={searchQuery}
              setSearchQuery={setSearchQuery}
              onlyUnhealthy={onlyUnhealthy}
              setOnlyUnhealthy={setOnlyUnhealthy}
              filteredDeployments={filteredDeployments}
              setInspected={setInspected}
              decision={decision}
              setScaleModal={setScaleModal}
              handleRestartDeployment={handleRestartDeployment}
              filteredPods={filteredPods}
              handleDeletePod={handleDeletePod}
            />
          )}

          {/* TAB 4: NETWORK (Services & Ingresses — unified full-width table layout) */}
          {tab === "network" && (
            <ClusterNetworkTab
              networkCfg={networkCfg}
              setNetworkSubTab={setNetworkSubTab}
              networkSubTab={networkSubTab}
              selectedNs={selectedNs}
              setSelectedNs={setSelectedNs}
              namespaces={namespaces}
              searchQuery={searchQuery}
              setSearchQuery={setSearchQuery}
              filteredServices={filteredServices}
              setInspected={setInspected}
              filteredIngresses={filteredIngresses}
            />
          )}

          {/* TAB 5: CONFIG (ConfigMaps & Secrets — unified full-width table layout) */}
          {tab === "config" && (
            <ClusterConfigTab
              networkCfg={networkCfg}
              setConfigSubTab={setConfigSubTab}
              configSubTab={configSubTab}
              canEditConfig={canEditConfig}
              canCreateSecret={canCreateSecret}
              setShowCreateCM={setShowCreateCM}
              setShowCreateSecret={setShowCreateSecret}
              selectedNs={selectedNs}
              setSelectedNs={setSelectedNs}
              namespaces={namespaces}
              searchQuery={searchQuery}
              setSearchQuery={setSearchQuery}
              filteredConfigMaps={filteredConfigMaps}
              setInspected={setInspected}
              filteredSecrets={filteredSecrets}
            />
          )}

          {/* TAB 6: STORAGE (PersistentVolumeClaims — unified full-width table layout) */}
          {tab === "storage" && (
            <ClusterStorageTab
              selectedNs={selectedNs}
              setSelectedNs={setSelectedNs}
              namespaces={namespaces}
              searchQuery={searchQuery}
              setSearchQuery={setSearchQuery}
              canCreatePVC={canCreatePVC}
              setShowCreatePVC={setShowCreatePVC}
              filteredPVCs={filteredPVCs}
              setInspected={setInspected}
            />
          )}

          {/* TAB 5: EVENTS */}
          {tab === "events" && (
            <ClusterEventsTab
              selectedNs={selectedNs}
              setSelectedNs={setSelectedNs}
              namespaces={namespaces}
              eventTypeFilter={eventTypeFilter}
              setEventTypeFilter={setEventTypeFilter}
              eventKindFilter={eventKindFilter}
              setEventKindFilter={setEventKindFilter}
              eventQuery={eventQuery}
              setEventQuery={setEventQuery}
              eventCounts={eventCounts}
              loading={tabLoading}
              filteredEvents={filteredEvents}
            />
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
        onOpenDrain={(node) => {
          setInspected(null);
          setDrainModalNode(node);
        }}
        onOpenScale={setScaleModal}
        onRestartDeployment={handleRestartDeployment}
        onDeletePod={handleDeletePod}
        onResourceMutated={handleResourceMutated}
      />

      <NodeDrainModal
        clusterId={clusterId}
        node={drainModalNode}
        onClose={() => setDrainModalNode(null)}
        onDrained={async (res) => {
          setNotice({
            kind: res.errors.length > 0 ? "err" : "ok",
            text: `节点 ${res.node_name} 安全驱逐完成：已驱逐 ${res.evicted_pods.length} 个 Pod，跳过 ${res.skipped_pods.length} 个 Pod`,
          });
          await loadOverview(false);
        }}
      />

      {/* Production Create Resource Modals */}
      <ApplyYAMLModal
        open={showApplyYAML && canApply}
        allowedNamespaces={allowed.yaml}
        clusterPerms={clusterPerms}
        clusterId={clusterId}
        namespaces={namespaces}
        selectedNs={selectedNs}
        onClose={() => setShowApplyYAML(false)}
        onSuccess={(msg) => void handleResourceMutated(msg, false)}
      />
      <ConfigMapFormModal
        open={showCreateCM && canEditConfig}
        allowedNamespaces={allowed.configMap}
        clusterId={clusterId}
        namespaces={namespaces}
        selectedNs={selectedNs}
        onClose={() => setShowCreateCM(false)}
        onSuccess={(msg) => void handleResourceMutated(msg, false)}
      />
      <SecretFormModal
        open={showCreateSecret && canCreateSecret}
        allowedNamespaces={allowed.secret}
        clusterId={clusterId}
        namespaces={namespaces}
        selectedNs={selectedNs}
        onClose={() => setShowCreateSecret(false)}
        onSuccess={(msg) => void handleResourceMutated(msg, false)}
      />
      <PVCFormModal
        open={showCreatePVC && canCreatePVC}
        allowedNamespaces={allowed.pvc}
        clusterId={clusterId}
        namespaces={namespaces}
        selectedNs={selectedNs}
        onClose={() => setShowCreatePVC(false)}
        onSuccess={(msg) => void handleResourceMutated(msg, false)}
      />
      <NamespaceFormModal
        open={showCreateNS && createNamespace}
        clusterId={clusterId}
        onClose={() => setShowCreateNS(false)}
        onSuccess={(msg) => void handleResourceMutated(msg, false)}
      />

      {scaleModal && (
        <ScaleDialog
          clusterId={clusterId}
          dep={scaleModal}
          decision={decision(scaleModal.namespace, "resource:scale")}
          onClose={() => setScaleModal(null)}
          onSuccess={(replicas, request) => {
            setScaleModal(null);
            setInspected(null);
            if (request) {
              setNotice({ kind: "ok", text: `已提交扩缩容审批单 #${request.id}，`, approval: true });
              void refreshGovernance();
            } else {
              setNotice({
                kind: "ok",
                text: `已将 ${scaleModal.namespace}/${scaleModal.name} 调整为 ${replicas} 副本`,
              });
              void loadTabData("workloads", selectedNs);
            }
            window.scrollTo({ top: 0, behavior: "smooth" });
          }}
        />
      )}
    </div>
  );
}
