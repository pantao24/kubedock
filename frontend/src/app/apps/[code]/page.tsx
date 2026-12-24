"use client";
import BlueGreenControls from "@/components/BlueGreenControls";
import Modal from "@/components/ui/Modal";
import StatusBadge from "@/components/ui/StatusBadge";
import { useConfirm } from "@/components/ui/ConfirmDialog";
import { useToast } from "@/components/ui/ToastProvider";

import { formatPodUsage } from "@/components/cluster/format";
import ExecutionModeBadge from "@/components/ExecutionModeBadge";

import { apiFetch, downloadPodLogFile, getRollbackImageDiff, promoteArtifact, rollbackRelease } from "@/lib/api";

import React, { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import Link from "next/link";
import { useParams, useRouter } from "next/navigation";
import {
  AlertCircle,
  AlertTriangle,
  ArrowLeft,
  ArrowUpRight,
  Building2,
  Check,
  CheckCircle2,
  Copy,
  Download,
  Edit3,
  ExternalLink,
  GitFork,
  Hammer,
  History,
  Package,
  Play,
  PlayCircle,
  Plus,
  RefreshCw,
  Rocket,
  RotateCcw,
  Server,
  Sliders,
  Terminal,
  Trash2,
  Workflow,
} from "lucide-react";
import {
  API_BASE,
  AppSummary,
  DriftReport,
  AppWebhookInfo,
  Artifact,
  PipelineRun,
  PromoteArtifactResult,
  ReleaseRecord,
  STRATEGY_META,
  Swimlane,
  Team,
  TeamMember,
  WorkloadStatus,
} from "@/lib/types";
import DockerfileStudio from "@/components/DockerfileStudio";
import K8sConfigEditor from "@/components/K8sConfigEditor";
import PipelineEditor from "@/components/PipelineEditor";
import LogViewer from "@/components/ui/LogViewer";
import { UNSAVED_MESSAGE } from "@/lib/useUnsavedChanges";
import TriggerRunModal from "@/components/TriggerRunModal";
import EnableEnvModal from "@/components/EnableEnvModal";
import { useGovernance } from "@/components/UserContext";

type WorkbenchTab = "environments" | "runs" | "artifacts" | "ci" | "cd";

export default function AppWorkbenchPage() {
  const confirm = useConfirm();
  const toast = useToast();
  const router = useRouter();
  const params = useParams<{ code: string }>();
  const code = params?.code || "";
  const { actorHeaders, refreshGovernance } = useGovernance();

  const [app, setApp] = useState<AppSummary | null>(null);
  const [runs, setRuns] = useState<PipelineRun[]>([]);
  const [artifacts, setArtifacts] = useState<Artifact[]>([]);
  const [releases, setReleases] = useState<ReleaseRecord[]>([]);
  const [appSwimlanes, setAppSwimlanes] = useState<Swimlane[]>([]);
  const [teams, setTeams] = useState<Team[]>([]);
  const [members, setMembers] = useState<TeamMember[]>([]);

  // Inline Ownership Editor & Quick Orphan Claim state
  const [editingOwner, setEditingOwner] = useState(false);
  const [oPrimaryTeamId, setOPrimaryTeamId] = useState("");
  const [oCollabTeamIds, setOCollabTeamIds] = useState<string[]>([]);
  const [oPrimaryOwner, setOPrimaryOwner] = useState("");
  const [oBackupOwner, setOBackupOwner] = useState("");
  const [quickClaimOwner, setQuickClaimOwner] = useState("");
  const [ownerMsg, setOwnerMsg] = useState("");

  const [tab, setTab] = useState<WorkbenchTab>("environments");
  const [editorDirty, setEditorDirty] = useState(false);
  const changeTab = (next: WorkbenchTab) => {
    if (next !== tab && (!editorDirty || window.confirm(UNSAVED_MESSAGE))) setTab(next);
  };

  const [ciSubTab, setCiSubTab] = useState<"dockerfile" | "pipeline" | "webhook">("dockerfile");
  const [webhookInfo,setWebhookInfo]=useState<AppWebhookInfo|null>(null);
  const [webhookProvider,setWebhookProvider]=useState("github");
  const [webhookBranch,setWebhookBranch]=useState("main");
  const [webhookMode,setWebhookMode]=useState("mock");
  const [webhookMessage,setWebhookMessage]=useState("feat: trigger via git push webhook");
  const [webhookResult,setWebhookResult]=useState<{message:string;runId?:number;secret?:string}|null>(null);
  const [webhookBusy,setWebhookBusy]=useState(false);
  const [selectedEnvCode, setSelectedEnvCode] = useState<string>("dev");
  const [enableEnvOpen, setEnableEnvOpen] = useState(false);
  const [envErr, setEnvErr] = useState("");

  // Live K8s Pod status & logs for the focused environment
  const [workload, setWorkload] = useState<WorkloadStatus | null>(null);
  const [driftReport,setDriftReport]=useState<DriftReport|null>(null);
  const [syncFeedback,setSyncFeedback]=useState("");
  const [syncingDrift,setSyncingDrift]=useState(false);
  const [loadingStatus, setLoadingStatus] = useState(false);
  const [podLogs, setPodLogs] = useState<{
    pod: string;
    text: string;
    previous: boolean;
    noPrevious?: boolean;
    loading?: boolean;
  } | null>(null);
  const [downloadingLog, setDownloadingLog] = useState(false);

  // Artifact Promotion Modal state
  const [promoteTarget, setPromoteTarget] = useState<Artifact | null>(null);
  const [promoteEnvCode, setPromoteEnvCode] = useState<string>("");
  const [promoteReason, setPromoteReason] = useState<string>("");
  const [promoting, setPromoting] = useState(false);
  const [promoteError, setPromoteError] = useState("");
  const [lastPromotion, setLastPromotion] = useState<PromoteArtifactResult | null>(null);

  // Trigger / Direct Deploy Modal state
  const [modalOpen, setModalOpen] = useState(false);
  const [modalTab, setModalTab] = useState<"pipeline" | "direct">("pipeline");
  const [modalEnv, setModalEnv] = useState<string | undefined>(undefined);
  const [modalImage, setModalImage] = useState<string | undefined>(undefined);

  const [rollingBackId, setRollingBackId] = useState<number | null>(null);
  const [copiedId, setCopiedId] = useState<number | null>(null);
  const [notFound, setNotFound] = useState(false);

  const loadApp = useCallback(async () => {
    if (!code) return;
    try {
      const appRes = await apiFetch(`${API_BASE}/apps/${encodeURIComponent(code)}`);
      if (!appRes.ok) {
        setNotFound(true);
        return;
      }
      const appData: AppSummary = await appRes.json();
      setApp(appData);
      setSelectedEnvCode((prev) =>
        appData.environments.some((e) => e.code === prev)
          ? prev
          : appData.environments[0]?.code || "dev"
      );

      const [runsRes, artRes, relRes, laneRes, teamsRes, membersRes] = await Promise.all([
        apiFetch(`${API_BASE}/runs?app=${encodeURIComponent(code)}`).then((r) => r.json()),
        apiFetch(`${API_BASE}/apps/${encodeURIComponent(code)}/artifacts`).then((r) => r.json()),
        apiFetch(`${API_BASE}/apps/${encodeURIComponent(code)}/releases`).then((r) => r.json()),
        apiFetch(`${API_BASE}/swimlanes?app=${encodeURIComponent(code)}`).then((r) => r.json()).catch(() => ({ swimlanes: [] })),
        apiFetch(`${API_BASE}/teams`).then((r) => r.json()).catch(() => ({ teams: [] })),
        apiFetch(`${API_BASE}/members`).then((r) => r.json()).catch(() => ({ members: [] })),
      ]);
      setRuns(runsRes.runs || []);
      setArtifacts(artRes.artifacts || []);
      setReleases(relRes.releases || []);
      setAppSwimlanes(laneRes.swimlanes || []);
      setTeams(teamsRes.teams || []);
      const mList: TeamMember[] = membersRes.members || [];
      setMembers(mList);
      const firstActive = mList.find((m) => (m.status || "active") === "active");
      if (firstActive) {
        setQuickClaimOwner((prev) => prev || appData.backup_owner || firstActive.display_name);
      }
      setNotFound(false);
    } catch {
      // ignore
    }
  }, [code]);

  useEffect(()=>{if(!code||ciSubTab!=="webhook")return;setWebhookBranch(app?.default_branch||"main");apiFetch(`${API_BASE}/apps/${encodeURIComponent(code)}/webhooks`).then(r=>r.json()).then(setWebhookInfo).catch(()=>setWebhookInfo(null));},[code,ciSubTab,app?.default_branch]);
  const copyWebhook=async(text:string)=>{await navigator.clipboard.writeText(text);setWebhookResult({message:"已复制到剪贴板"});};
  const rotateWebhook=async()=>{setWebhookBusy(true);try{const r=await apiFetch(`${API_BASE}/apps/${encodeURIComponent(code)}/webhooks/rotate-secret`,{method:"POST",headers:actorHeaders()});const d=await r.json();if(!r.ok)throw new Error(d.error||"重置失败");setWebhookResult({message:"签名密钥已重置，请立即保存。此密钥仅显示一次。",secret:d.secret});const info=await apiFetch(`${API_BASE}/apps/${encodeURIComponent(code)}/webhooks`).then(x=>x.json());setWebhookInfo(info);}catch(e){setWebhookResult({message:e instanceof Error?e.message:"重置失败"});}finally{setWebhookBusy(false);}};
  const simulateWebhook=async()=>{setWebhookBusy(true);setWebhookResult(null);try{const r=await apiFetch(`${API_BASE}/apps/${encodeURIComponent(code)}/webhooks/simulate`,{method:"POST",headers:{"Content-Type":"application/json",...actorHeaders()},body:JSON.stringify({provider:webhookProvider,branch:webhookBranch,commit_message:webhookMessage,mode:webhookMode})});const d=await r.json();if(!r.ok)throw new Error(d.error||"Webhook 模拟失败");setWebhookResult({message:`验签${d.delivery?.signature_valid?"通过":"失败"} · ${d.delivery?.message||d.delivery?.status}`,runId:d.run?.id});const info=await apiFetch(`${API_BASE}/apps/${encodeURIComponent(code)}/webhooks`).then(x=>x.json());setWebhookInfo(info);}catch(e){setWebhookResult({message:e instanceof Error?e.message:"请求失败"});}finally{setWebhookBusy(false);}};

  // A new selection gets its own identity even for dev → prod → dev.
  const selection = useMemo(() => ({
    base: `${API_BASE}/apps/${encodeURIComponent(code)}/environments/${encodeURIComponent(selectedEnvCode)}`,
  }), [code, selectedEnvCode]);
  const current = useRef<typeof selection | null>(null);
  const statusRequest = useRef<AbortController | null>(null);
  const logRequest = useRef(0);
  const [statusError, setStatusError] = useState("");

  useLayoutEffect(() => {
    current.current = selection;
    setWorkload(null);
    setDriftReport(null);
    setStatusError("");
    setPodLogs(null);
    setSyncFeedback("");
    setSyncingDrift(false);
    return () => {
      current.current = null;
      statusRequest.current?.abort();
    };
  }, [selection]);

  const loadWorkloadStatus = useCallback(async () => {
    if (!code || !selectedEnvCode || current.current !== selection) return;
    statusRequest.current?.abort();
    const controller = new AbortController();
    statusRequest.current = controller;
    const { signal } = controller;
    setLoadingStatus(true);
    setStatusError("");
    try {
      const [status, drift] = await Promise.all(["status", "drift"].map(async (path) => {
        const response = await apiFetch(`${selection.base}/${path}`, { signal });
        const data = await response.json();
        if (!response.ok) throw new Error(data.error || "获取环境状态失败");
        return data;
      }));
      if (signal.aborted) return;
      setWorkload(status);
      setDriftReport(drift);
    } catch (err) {
      if (signal.aborted) return;
      setWorkload(null);
      setDriftReport(null);
      setStatusError(err instanceof Error ? err.message : "巡检失败，请重试。");
    } finally {
      if (!signal.aborted) setLoadingStatus(false);
    }
  }, [code, selectedEnvCode, selection]);

  const reconcileDrift = async (action: "sync" | "adopt") => {
    setSyncingDrift(true);
    setSyncFeedback("");
    try {
      const res = await apiFetch(`${selection.base}/${action}`, { method: "POST", headers: actorHeaders() });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || "操作失败，请重新巡检。");
      if (current.current !== selection) return;
      const verb = action === "adopt" ? "吸收线上配置" : "同步纠偏";
      setSyncFeedback(data.live_mode === false
        ? "当前为模拟模式，没有修改真实集群。"
        : data.report?.sync_status === "Synced"
          ? `${verb}已完成，巡检确认平台与线上一致。`
          : `${verb}请求已处理，尚未确认一致，请查看最新巡检结果。`);
      await Promise.all([loadApp(), loadWorkloadStatus()]);
    } catch (err) {
      if (current.current === selection) setSyncFeedback(err instanceof Error ? err.message : "操作失败");
    } finally {
      if (current.current === selection) setSyncingDrift(false);
    }
  };

  useEffect(() => { void loadApp(); }, [loadApp]);
  useEffect(() => {
    if (tab === "environments") void loadWorkloadStatus();
  }, [tab, loadWorkloadStatus]);

  const handleViewPodLogs = async (podName: string, previous = false) => {
    const id = ++logRequest.current;
    setPodLogs({ pod: podName, text: "", previous, loading: true, noPrevious: false });
    try {
      const q = new URLSearchParams({ tail: "100", previous: previous ? "true" : "false", timestamps: "true" });
      const res = await apiFetch(`${selection.base}/pods/${encodeURIComponent(podName)}/logs?${q.toString()}`);
      const data = await res.json().catch(() => ({}));
      if (current.current !== selection || id !== logRequest.current) return;
      if (res.status === 404 && data?.code === "NO_PREVIOUS_CONTAINER") {
        setPodLogs({
          pod: podName,
          text: "",
          previous,
          noPrevious: true,
          loading: false,
        });
        return;
      }
      setPodLogs({
        pod: podName,
        text: res.ok ? data.logs || "(容器暂无日志输出)" : data.error || "读取日志失败",
        previous,
        noPrevious: false,
        loading: false,
      });
    } catch {
      if (current.current === selection && id === logRequest.current) {
        setPodLogs({ pod: podName, text: "读取日志失败，请重试。", previous, loading: false });
      }
    }
  };

  const handleDownloadEnvPodLog = async () => {
    if (!podLogs) return;
    setDownloadingLog(true);
    try {
      const q = new URLSearchParams({
        download: "true",
        previous: podLogs.previous ? "true" : "false",
        timestamps: "true",
      });
      await downloadPodLogFile(
        `${selection.base}/pods/${encodeURIComponent(podLogs.pod)}/logs?${q.toString()}`,
        `${podLogs.pod}${podLogs.previous ? "-previous" : ""}.log`,
      );
      toast("success", `已开始下载 ${podLogs.pod} 完整日志`);
    } catch (err) {
      toast("error", err instanceof Error ? err.message : "下载日志失败");
    } finally {
      setDownloadingLog(false);
    }
  };

  const openPromoteModal = (art: Artifact) => {
    setPromoteTarget(art);
    const preferredEnv =
      app?.environments.find((e) => e.code !== "dev")?.code ||
      app?.environments[0]?.code ||
      "";
    setPromoteEnvCode(preferredEnv);
    setPromoteReason("");
    setPromoteError("");
  };

  const handleConfirmPromote = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!app || !promoteTarget || !promoteEnvCode) return;
    setPromoting(true);
    setPromoteError("");
    try {
      const result = await promoteArtifact(
        app.code,
        promoteTarget.id,
        { target_env: promoteEnvCode, reason: promoteReason },
        actorHeaders(),
      );
      setPromoteTarget(null);
      setLastPromotion(result);
      toast("success", result.message || `制品 ${promoteTarget.tag} 晋级请求已提交`);
      await Promise.all([loadApp(), loadWorkloadStatus(), refreshGovernance()]);
      if (result.mode === "released" && result.release?.id) {
        router.push(`/releases/${result.release.id}`);
      }
    } catch (err) {
      const message = err instanceof Error ? err.message : "制品晋级失败";
      setPromoteError(message);
      toast("error", message);
    } finally {
      setPromoting(false);
    }
  };

  const [rollbackError, setRollbackError] = useState("");
  const handleRollback = async (release: ReleaseRecord) => {
    const releaseId = release.id;
    if (rollingBackId !== null) return;
    setRollingBackId(releaseId);
    setRollbackError("");
    try {
      const imageDiff = await getRollbackImageDiff(release);
      if (!await confirm({
        title: "回滚发布",
        target: `${release.app_code} / ${release.environment} / #${release.id}`,
        warning: "此操作将使用所选版本快照重新部署该环境，可能影响正在运行的服务。",
        imageDiff,
      })) return;
      await rollbackRelease(releaseId, actorHeaders());
      await Promise.all([loadApp(), loadWorkloadStatus()]);
    } catch (err) {
      setRollbackError(err instanceof Error ? err.message : "回滚请求失败，请核对发布记录。");
    } finally {
      setRollingBackId(null);
    }
  };

  const handleCopyArtifact = async (art: Artifact) => {
    await navigator.clipboard.writeText(art.full_image);
    setCopiedId(art.id);
    setTimeout(() => setCopiedId(null), 1600);
  };

  const handleDeleteEnv = async (envCode: string, target: string) => {
    if (!await confirm({ title: "移除环境", target, warning: "此操作将移除该应用的环境配置。" })) return;
    setEnvErr("");
    const res = await apiFetch(
      `${API_BASE}/apps/${encodeURIComponent(code)}/environments/${encodeURIComponent(envCode)}`,
      { method: "DELETE", headers: actorHeaders() }
    );
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      setEnvErr(data.error || "删除环境失败");
      return;
    }
    await Promise.all([loadApp(), refreshGovernance()]);
  };

  const handleSaveOwnership = async (payload: {
    primary_team_id: string;
    collab_team_ids?: string[];
    primary_owner: string;
    backup_owner: string;
  }) => {
    setOwnerMsg("");
    const res = await apiFetch(`${API_BASE}/apps/${encodeURIComponent(code)}/ownership`, {
      method: "PUT",
      headers: { "Content-Type": "application/json", ...actorHeaders() },
      body: JSON.stringify(payload),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setOwnerMsg(data.error || "更新归属失败");
      return;
    }
    setEditingOwner(false);
    setOwnerMsg("");
    await loadApp();
  };

  const openTriggerModal = (
    targetTab: "pipeline" | "direct",
    env?: string,
    image?: string
  ) => {
    setModalTab(targetTab);
    setModalEnv(env);
    setModalImage(image);
    setModalOpen(true);
  };

  if (notFound) {
    return (
      <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-10 text-center">
        <p className="text-sm text-slate-300">未找到应用 `{code}`。</p>
        <Link
          href="/apps"
          className="mt-4 inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-4 py-2 text-xs font-semibold text-white"
        >
          <ArrowLeft className="h-3.5 w-3.5" /> 返回应用管理
        </Link>
      </div>
    );
  }

  if (!app) {
    return (
      <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-10 text-center text-sm text-slate-400">
        正在加载应用工作台...
      </div>
    );
  }

  const focusedEnv =
    app.environments.find((e) => e.code === selectedEnvCode) || app.environments[0];
  const latestRealImage = artifacts.find((artifact) => artifact.execution_mode !== "mock")?.full_image;
  const envReleases = releases.filter((r) => r.environment === focusedEnv?.code);
  const activeCanary = envReleases.find((r) => r.canary_state === "waiting_promote");
  const activeBlueGreen = envReleases.find(
    (r) =>
      r.bluegreen_state === "waiting_cutover" ||
      r.bluegreen_state === "cutover_done" ||
      r.bluegreen_state === "deploying_preview",
  );

  return (
    <div className="space-y-5">
      {/* Orphan Warning Banner with 1-Click Claim */}
      {app.orphan_warning && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-rose-500/50 bg-rose-500/10 px-5 py-3.5 text-xs text-rose-200">
          <div className="flex items-start gap-2.5">
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-rose-400" />
            <div>
              <div className="font-semibold text-rose-200">
                孤儿服务拦截：{app.orphan_warning}
              </div>
              <div className="mt-0.5 text-[11px] text-rose-300/80">
                该服务生产环境的常规审批与发布已自动锁定（紧急回滚不受影响），请立即指定新的在职负责人认领。
              </div>
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <select
              value={quickClaimOwner}
              onChange={(e) => setQuickClaimOwner(e.target.value)}
              className="rounded-lg border border-rose-500/40 bg-slate-900 px-2.5 py-1.5 text-xs text-white"
            >
              {members
                .filter((m) => (m.status || "active") === "active")
                .map((m) => (
                  <option key={m.id} value={m.display_name}>
                    指派给：{m.display_name}
                  </option>
                ))}
            </select>
            <button
              onClick={() =>
                handleSaveOwnership({
                  primary_team_id: app.primary_team_id || "",
                  primary_owner: quickClaimOwner,
                  backup_owner: app.backup_owner === quickClaimOwner ? "" : app.backup_owner || "",
                })
              }
              className="rounded-lg bg-emerald-500 px-3.5 py-1.5 text-xs font-semibold text-slate-950 hover:bg-emerald-400"
            >
              立即认领生效
            </button>
          </div>
        </div>
      )}

      {/* Slim, Calm App Header (Only 2 Clean Actions!) */}
      <section className="rounded-2xl border border-slate-800 bg-[#0f1629] px-6 pt-5 pb-3">
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div>
            <div className="flex flex-wrap items-center gap-2.5">
              <h1 className="text-xl font-semibold text-white">{app.name}</h1>
              <span className="rounded bg-slate-800 px-2 py-0.5 font-mono text-xs text-sky-300">
                {app.code}
              </span>
              {app.tier === "P0" && (
                <span className="rounded bg-rose-500/15 px-1.5 py-0.5 font-mono text-[11px] font-semibold text-rose-300">
                  P0 核心
                </span>
              )}
              {app.primary_team_name && (
                <span className="inline-flex items-center gap-1 rounded bg-sky-500/10 px-2 py-0.5 text-[11px] text-sky-300">
                  <Building2 className="h-3 w-3" />
                  {app.department ? `${app.department} / ` : ""}
                  {app.primary_team_name}
                </span>
              )}
              {(app.collab_team_names || []).map((cn) => (
                <span
                  key={cn}
                  className="rounded bg-indigo-500/15 px-2 py-0.5 text-[11px] text-indigo-300"
                >
                  协责：{cn}
                </span>
              ))}
            </div>
            <p className="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-slate-400">
              <span>
                项目：{app.project_name || app.project_code} · 主负责人：
                <strong className="text-slate-200">{app.primary_owner || app.owners?.[0] || "-"}</strong>
                {app.backup_owner ? ` · 备份：${app.backup_owner}` : ""} · 分支：
                <span className="font-mono text-slate-300">{app.default_branch}</span>
              </span>
              <button
                type="button"
                onClick={() => {
                  setEditingOwner((v) => !v);
                  setOPrimaryTeamId(app.primary_team_id || teams[0]?.id || "");
                  setOCollabTeamIds(app.collab_team_ids || []);
                  setOPrimaryOwner(app.primary_owner || app.owners?.[0] || "");
                  setOBackupOwner(app.backup_owner || "");
                  setOwnerMsg("");
                }}
                className="inline-flex items-center gap-1 rounded border border-slate-700 px-2 py-0.5 text-[11px] text-slate-300 hover:border-sky-500/50 hover:text-sky-300"
              >
                <Edit3 className="h-3 w-3" />
                调整归属
              </button>
              {appSwimlanes.length > 0 && (
                <Link
                  href="/swimlanes"
                  className="inline-flex items-center gap-1 rounded-full bg-emerald-500/15 px-2.5 py-0.5 text-[11px] font-medium text-emerald-300 hover:bg-emerald-500/25"
                >
                  <GitFork className="h-3 w-3" />
                  {appSwimlanes.length} 条并行研发泳道运行中 →
                </Link>
              )}
            </p>
          </div>

          <div className="flex items-center gap-2.5">
            <button
              onClick={() => openTriggerModal("direct", focusedEnv?.code, latestRealImage || focusedEnv?.current_image || "")}
              className="inline-flex items-center gap-1.5 rounded-xl border border-slate-700 bg-slate-900 px-3.5 py-2 text-xs font-medium text-slate-200 transition hover:border-emerald-500 hover:text-emerald-300"
            >
              <Rocket className="h-3.5 w-3.5" />
              直接部署镜像
            </button>
            <button
              onClick={() => openTriggerModal("pipeline")}
              className="inline-flex items-center gap-1.5 rounded-xl bg-sky-500 px-4 py-2 text-xs font-semibold text-white shadow-sm transition hover:bg-sky-400"
            >
              <Play className="h-3.5 w-3.5" />
              运行 CI/CD 流水线
            </button>
          </div>
        </div>

        {/* Inline Ownership Editor */}
        {editingOwner && (
          <div className="mt-4 space-y-3 rounded-xl border border-sky-500/30 bg-slate-900/70 p-4 text-xs">
            <div className="grid gap-3 sm:grid-cols-3">
              <div>
                <label className="mb-1 block text-[11px] text-slate-400">主责小组</label>
                <select
                  value={oPrimaryTeamId}
                  onChange={(e) => {
                    const next = e.target.value;
                    setOPrimaryTeamId(next);
                    setOCollabTeamIds((prev) => prev.filter((id) => id !== next));
                  }}
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
                >
                  {teams.map((t) => (
                    <option key={t.id} value={t.id}>
                      [{t.department}] {t.name}
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label className="mb-1 block text-[11px] text-slate-400">主负责人</label>
                <select
                  value={oPrimaryOwner}
                  onChange={(e) => setOPrimaryOwner(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
                >
                  {members
                    .filter((m) => (m.status || "active") === "active")
                    .map((m) => (
                      <option key={m.id} value={m.display_name}>
                        {m.display_name}
                      </option>
                    ))}
                </select>
              </div>
              <div>
                <label className="mb-1 block text-[11px] text-slate-400">备份负责人</label>
                <select
                  value={oBackupOwner}
                  onChange={(e) => setOBackupOwner(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white"
                >
                  <option value="">暂不指定</option>
                  {members
                    .filter((m) => (m.status || "active") === "active")
                    .map((m) => (
                      <option key={m.id} value={m.display_name}>
                        {m.display_name}
                      </option>
                    ))}
                </select>
              </div>
            </div>
            <div>
              <label className="mb-1 block text-[11px] text-slate-400">协责小组（多组共维）</label>
              <div className="flex flex-wrap gap-1.5">
                {teams
                  .filter((t) => t.id !== oPrimaryTeamId)
                  .map((t) => {
                    const active = oCollabTeamIds.includes(t.id);
                    return (
                      <button
                        key={t.id}
                        type="button"
                        onClick={() =>
                          setOCollabTeamIds((prev) =>
                            prev.includes(t.id) ? prev.filter((id) => id !== t.id) : [...prev, t.id]
                          )
                        }
                        className={`rounded-lg border px-2.5 py-1 text-[11px] ${
                          active
                            ? "border-indigo-500 bg-indigo-500/20 text-indigo-200"
                            : "border-slate-700 bg-slate-950 text-slate-400"
                        }`}
                      >
                        {active ? "✓ " : "+ "}
                        {t.name}
                      </button>
                    );
                  })}
              </div>
            </div>
            {ownerMsg && <div className="text-rose-300">{ownerMsg}</div>}
            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setEditingOwner(false)}
                className="rounded-lg border border-slate-700 px-3 py-1 text-xs text-slate-300"
              >
                取消
              </button>
              <button
                type="button"
                onClick={() =>
                  handleSaveOwnership({
                    primary_team_id: oPrimaryTeamId,
                    collab_team_ids: oCollabTeamIds,
                    primary_owner: oPrimaryOwner,
                    backup_owner: oBackupOwner,
                  })
                }
                className="rounded-lg bg-emerald-500 px-3.5 py-1 text-xs font-semibold text-slate-950"
              >
                保存归属变更
              </button>
            </div>
          </div>
        )}

        {/* 5 Clean Single-Responsibility Tabs */}
        <div className="mt-5 flex gap-1 overflow-x-auto border-t border-slate-800/80 pt-3">
          {[
            { id: "environments" as const, label: "环境与运行态", icon: Server },
            { id: "runs" as const, label: `流水线记录 (${runs.length})`, icon: PlayCircle },
            { id: "artifacts" as const, label: `镜像制品 (${artifacts.length})`, icon: Package },
            { id: "ci" as const, label: "构建与流水线", icon: Hammer },
            { id: "cd" as const, label: "部署配置 (K8s)", icon: Sliders },
          ].map((item) => {
            const Icon = item.icon;
            const active = tab === item.id;
            return (
              <button
                key={item.id}
                onClick={() => changeTab(item.id)}
                className={`inline-flex shrink-0 items-center gap-1.5 rounded-lg px-3.5 py-2 text-xs font-medium transition ${
                  active
                    ? "bg-sky-500/15 text-sky-300"
                    : "text-slate-400 hover:bg-slate-800/60 hover:text-slate-100"
                }`}
              >
                <Icon className="h-3.5 w-3.5" />
                {item.label}
              </button>
            );
          })}
        </div>
      </section>

      {/* TAB 1: Environments & Live Pods (Focused on 1 Environment at a time!) */}
      {tab === "environments" && focusedEnv && (
        <div className="space-y-5">
          {/* Environment Segmented Switcher + Add Custom Environment */}
          {envErr && (
            <div className="flex items-center gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-200">
              <AlertCircle className="h-4 w-4 shrink-0" />
              {envErr}
            </div>
          )}
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex flex-wrap items-center gap-2">
              <div className="inline-flex flex-wrap gap-1.5 rounded-xl border border-slate-800 bg-[#0f1629] p-1">
                {app.environments.map((env) => {
                  const active = env.code === focusedEnv.code;
                  return (
                    <button
                      key={env.code}
                      onClick={() => {
                        setSelectedEnvCode(env.code);
                        setEnvErr("");
                      }}
                      className={`rounded-lg px-4 py-1.5 text-xs font-medium transition ${
                        active
                          ? "bg-sky-500 text-white"
                          : "text-slate-400 hover:text-white"
                      }`}
                    >
                      {env.name} ({env.code})
                    </button>
                  );
                })}
              </div>
              <button
                onClick={() => setEnableEnvOpen(true)}
                className="inline-flex items-center gap-1 rounded-xl border border-dashed border-sky-500/50 bg-sky-500/10 px-3 py-2 text-xs font-medium text-sky-300 transition hover:bg-sky-500/20"
              >
                <Plus className="h-3.5 w-3.5" />
                启用环境
              </button>
            </div>

            <div className="flex items-center gap-2">
              {focusedEnv.code !== "prod" && focusedEnv.code !== "dev" && (
                <button
                  onClick={() => handleDeleteEnv(focusedEnv.code, `${code} / ${focusedEnv.name} (${focusedEnv.code})`)}
                  className="inline-flex items-center gap-1 rounded-lg border border-rose-500/40 bg-rose-500/10 px-2.5 py-1.5 text-xs text-rose-300 hover:bg-rose-500/20"
                  title="删除此自定义环境"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                  移除环境
                </button>
              )}
              <button
                onClick={loadWorkloadStatus}
                disabled={loadingStatus}
                className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-slate-300 hover:border-sky-500 hover:text-white"
              >
                <RefreshCw className={`h-3.5 w-3.5 ${loadingStatus ? "animate-spin" : ""}`} />
                刷新集群状态
              </button>
              <button
                onClick={() => changeTab("cd")}
                className="rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-slate-300 hover:border-sky-500 hover:text-white"
              >
                编辑 K8s 配置 →
              </button>
            </div>
          </div>

          {/* Focused Environment Summary Card */}
          <div className="grid gap-4 rounded-2xl border border-slate-800 bg-[#0f1629] p-5 sm:grid-cols-4">
            <div className="sm:col-span-2">
              <div className="text-[11px] text-slate-400">当前线上镜像</div>
              <div className="mt-1 truncate font-mono text-sm font-medium text-emerald-300" title={focusedEnv.current_image}>
                {focusedEnv.current_image}
              </div>
              <div className="mt-1 text-xs text-slate-500">
                集群 {focusedEnv.cluster} · Namespace{" "}
                <span className="font-mono text-slate-300">{focusedEnv.namespace}</span>
              </div>
            </div>
            <div>
              <div className="text-[11px] text-slate-400">发布策略</div>
              <div className="mt-1 text-sm font-semibold text-white">
                {STRATEGY_META[focusedEnv.strategy]?.short}
                {focusedEnv.strategy === "blue_green" ? ` · ${focusedEnv.active_color}` : ""}
              </div>
              <div className="mt-1 text-xs text-slate-500">
                {focusedEnv.require_approve ? "需人工审批放行" : "免审批自动发布"}
              </div>
            </div>
            <div>
              <div className="text-[11px] text-slate-400">副本与配额</div>
              <div className="mt-1 text-sm font-semibold text-white">
                {workload ? `${workload.ready_replicas}/${workload.desired_replicas} Ready` : `${focusedEnv.replicas} 副本`}
              </div>
              <div className="mt-1 font-mono text-[11px] text-slate-500">
                {focusedEnv.manifest?.cpu_limit || "1000m"} / {focusedEnv.manifest?.memory_limit || "1Gi"} · :{focusedEnv.manifest?.port || 8080}
              </div>
            </div>
          </div>

          <section className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div><h3 className="text-sm font-semibold text-white">配置一致性巡检（Drift Detection）</h3><p className="mt-1 text-xs text-slate-400">{statusError || driftReport?.summary || "正在读取集群配置…"}</p></div>
              <div className="flex flex-wrap items-center gap-2"><span className={`inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 text-xs font-semibold ${driftReport?.sync_status==="Synced"?"bg-emerald-500/15 text-emerald-300":driftReport?.sync_status==="Missing"?"bg-rose-500/15 text-rose-300":"bg-amber-500/15 text-amber-300"}`}>{!driftReport ? (loadingStatus ? "巡检中…" : "暂无结果") : driftReport.sync_status==="Synced"?"● Synced · 平台与线上一致":driftReport?.sync_status==="Missing"?"● Missing · 集群未部署":`● OutOfSync · 发现 ${driftReport?.drifts?.length||0} 项线上漂移`}</span><button onClick={loadWorkloadStatus} className="rounded-lg border border-slate-700 px-3 py-1.5 text-xs text-slate-300 hover:bg-slate-800">重新巡检</button>{driftReport&&driftReport.sync_status!=="Synced"&&<button disabled={syncingDrift} onClick={() => reconcileDrift("sync")} className="rounded-lg bg-sky-500 px-3 py-1.5 text-xs font-semibold text-white hover:bg-sky-400 disabled:opacity-50">{syncingDrift?"同步中…":driftReport.sync_status==="Missing"?"按平台配置首次部署":"一键同步纠偏（以平台为准）"}</button>}{driftReport?.sync_status==="OutOfSync"&&<button disabled={syncingDrift} onClick={() => reconcileDrift("adopt")} className="rounded-lg border border-emerald-600/60 bg-emerald-500/10 px-3 py-1.5 text-xs font-semibold text-emerald-300 hover:bg-emerald-500/20 disabled:opacity-50">吸收线上配置（以线上为准）</button>}</div>
            </div>
            {syncFeedback&&<div className="mt-3 rounded-lg border border-slate-700 bg-slate-900/60 px-3 py-2 text-xs text-slate-200">{syncFeedback}</div>}
            {!!driftReport?.drifts?.length&&<div className="mt-4 overflow-x-auto rounded-xl border border-slate-800"><table className="w-full text-left text-xs"><thead className="bg-slate-900/60 text-slate-400"><tr><th className="px-4 py-3">配置项</th><th className="px-4 py-3">平台期望配置</th><th className="px-4 py-3">线上集群实际值</th></tr></thead><tbody>{driftReport.drifts.map((d,i)=><tr key={`${d.field}-${i}`} className="border-t border-slate-800"><td className="px-4 py-3 font-medium text-white">{d.label}<div className="mt-1 font-normal text-slate-400">{d.summary}</div></td><td className="px-4 py-3 font-mono text-emerald-300">{d.desired}</td><td className="px-4 py-3 font-mono text-amber-300">{d.actual}</td></tr>)}</tbody></table></div>}
          </section>

          <section className="kd-surface rounded-xl p-5">
            <div className="mb-4 flex items-center justify-between gap-2">
              <div>
                <h3 className="text-sm font-semibold tracking-tight text-white">实时 K8s 资源拓扑图</h3>
                <p className="mt-0.5 font-mono text-[11px] text-slate-400">Ingress → Service → Deployment → Pod</p>
              </div>
            </div>
            <div className="grid grid-cols-1 gap-3 md:grid-cols-4">
              {["Ingress", "Service", "Deployment", "Pod"].map((kind, index) => {
                const nodes = driftReport?.resources?.filter((n) => n.kind === kind) || [];
                return (
                  <div key={kind} className="relative min-h-28 rounded-xl border border-slate-800 bg-slate-900/40 p-3">
                    <div className="mb-2.5 flex items-center justify-between">
                      <span className="font-mono text-[10px] font-semibold tracking-wider text-slate-400 uppercase">
                        {kind}
                      </span>
                      <span className="font-mono text-[10px] text-slate-500">{nodes.length}</span>
                    </div>
                    {nodes.length ? (
                      <div className="space-y-2">
                        {nodes.map((n) => {
                          const color =
                            n.status === "Healthy" || n.status === "Synced"
                              ? "bg-emerald-500"
                              : n.status === "OutOfSync"
                              ? "bg-amber-500"
                              : "bg-rose-500";
                          const Card = n.kind === "Pod" ? "button" : "div";
                          return (
                            <Card
                              key={n.id}
                              onClick={n.kind === "Pod" ? () => handleViewPodLogs(n.name) : undefined}
                              className={`block w-full rounded-lg border border-slate-800 bg-[#0f1629] p-2.5 text-left transition ${
                                kind === "Pod" ? "cursor-pointer hover:border-sky-500/50" : "cursor-default"
                              }`}
                            >
                              <div className="flex items-center justify-between gap-2">
                                <span className="flex min-w-0 items-center gap-1.5 truncate font-mono text-xs font-semibold text-white">
                                  <i className={`h-1.5 w-1.5 shrink-0 rounded-full ${color}`} />
                                  {n.name}
                                </span>
                                <span className="shrink-0 font-mono text-[10px] text-slate-400">{n.status}</span>
                              </div>
                              <div className="mt-1.5 break-all font-mono text-[11px] text-slate-400">{n.detail}</div>
                              {kind === "Pod" && (
                                <div className="mt-1.5 text-[10px] font-medium text-sky-400">查看容器日志 →</div>
                              )}
                            </Card>
                          );
                        })}
                      </div>
                    ) : (
                      <div className="rounded-lg border border-dashed border-slate-800 p-3 text-center text-xs text-slate-500">
                        未发现资源
                      </div>
                    )}
                    {index < 3 && (
                      <span className="pointer-events-none absolute -right-2.5 top-1/2 z-10 hidden -translate-y-1/2 text-xs text-slate-500 md:block">
                        →
                      </span>
                    )}
                  </div>
                );
              })}
            </div>
          </section>

          {activeCanary && (
            <div className="kd-surface flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-slate-800 p-4">
              <StatusBadge status="waiting_promote" weight={activeCanary.canary_weight} />
              <Link href={`/releases/${activeCanary.id}`} className="rounded-lg border px-3 py-2 text-sm font-semibold">管理灰度</Link>
            </div>
          )}

          {activeBlueGreen && (
            <div className="space-y-2">
              <div className="flex items-center justify-between text-xs">
                <span className="font-mono text-slate-400">
                  当前环境存在进行中的蓝绿发布 · Release #{activeBlueGreen.id}
                </span>
                <Link
                  href={`/releases/${activeBlueGreen.id}`}
                  className="inline-flex items-center gap-1 text-sky-400 hover:underline"
                >
                  查看发布单详情
                  <ExternalLink className="h-3 w-3" />
                </Link>
              </div>
              <BlueGreenControls
                compact
                release={activeBlueGreen}
                onUpdate={async () => {
                  await Promise.all([loadApp(), loadWorkloadStatus()]);
                }}
              />
            </div>
          )}

          {/* Live K8s Pods Card */}
          <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
            <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
              <div className="text-sm font-semibold text-white">
                实时 Pod 实例与健康诊断
                {workload && (
                  <span className="ml-2 text-xs font-normal text-slate-400">
                    {workload.summary}
                  </span>
                )}
              </div>
              <button
                onClick={() => openTriggerModal("direct", focusedEnv.code, latestRealImage || focusedEnv?.current_image || "")}
                className="inline-flex items-center gap-1 rounded-lg bg-emerald-500/15 px-3 py-1.5 text-xs font-medium text-emerald-300 hover:bg-emerald-500 hover:text-slate-950"
              >
                <Rocket className="h-3.5 w-3.5" />
                部署镜像到此环境
              </button>
            </div>

            {workload?.pods && workload.pods.length > 0 ? (
              <div className="divide-y divide-slate-800/80">
                {workload.pods.map((pod) => (
                  <div
                    key={pod.name}
                    className="flex flex-wrap items-center justify-between gap-3 py-3 text-xs"
                  >
                    <div className="space-y-0.5">
                      <div className="flex items-center gap-2">
                        {pod.ready ? (
                          <CheckCircle2 className="h-3.5 w-3.5 text-emerald-400" />
                        ) : (
                          <AlertCircle className="h-3.5 w-3.5 text-amber-400" />
                        )}
                        <span className="font-mono font-semibold text-white">{pod.name}</span>
                        <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[11px] text-sky-300">
                          {pod.phase}
                        </span>
                        <span className="text-[11px] text-slate-500">
                          重启 {pod.restarts} · 节点 {pod.node_name || "-"} · 实时 CPU / 内存 {formatPodUsage(pod)}
                        </span>
                      </div>
                      <div className="text-[11px] text-slate-400">
                        {pod.diagnosis}
                      </div>
                    </div>
                    <button
                      onClick={() => handleViewPodLogs(pod.name)}
                      className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-slate-300 hover:border-sky-500 hover:text-white"
                    >
                      <Terminal className="h-3.5 w-3.5" />
                      容器日志
                    </button>
                  </div>
                ))}
              </div>
            ) : (
              <div className="rounded-xl border border-dashed border-slate-800 py-8 text-center text-xs text-slate-500">
                命名空间 <span className="font-mono">{focusedEnv.namespace}</span> 暂无在线 Pod，点右上角「部署镜像到此环境」可直接在本地 K8s 拉起容器。
              </div>
            )}

            {podLogs && (
              <div className="mt-4 space-y-2.5 rounded-xl border border-slate-800 bg-slate-900/40 p-3.5">
                <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-mono font-medium text-sky-400">
                      容器日志 · {podLogs.pod}
                    </span>
                    <span className="rounded-full border border-slate-700 bg-slate-900 px-2 py-0.5 text-[10px] text-slate-300">
                      {podLogs.previous ? "上次崩溃前遗言日志 (Previous)" : "当前容器运行日志"}
                    </span>
                  </div>
                  <div className="flex flex-wrap items-center gap-1.5">
                    <button
                      type="button"
                      disabled={podLogs.loading}
                      onClick={() => void handleViewPodLogs(podLogs.pod, !podLogs.previous)}
                      className={`inline-flex items-center gap-1 rounded-lg border px-2.5 py-1 text-[11px] font-medium transition ${
                        podLogs.previous
                          ? "border-amber-500/45 bg-amber-500/15 text-amber-300"
                          : "border-slate-700 bg-slate-900 text-slate-300 hover:border-slate-600 hover:text-white"
                      }`}
                    >
                      <History className="h-3 w-3" />
                      上次崩溃日志 (Previous)
                    </button>
                    <button
                      type="button"
                      disabled={downloadingLog || podLogs.noPrevious}
                      onClick={() => void handleDownloadEnvPodLog()}
                      className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1 text-[11px] font-medium text-slate-200 transition hover:border-sky-500/50 hover:text-white disabled:opacity-50"
                    >
                      <Download className="h-3 w-3" />
                      {downloadingLog ? "下载中..." : "下载完整日志"}
                    </button>
                    <button
                      type="button"
                      onClick={() => setPodLogs(null)}
                      className="rounded-md px-2 py-1 text-slate-400 transition hover:bg-slate-800 hover:text-white"
                    >
                      关闭
                    </button>
                  </div>
                </div>

                {podLogs.noPrevious ? (
                  <div className="flex items-center gap-2 rounded-xl border border-amber-500/30 bg-amber-500/10 px-3.5 py-3 text-xs text-amber-200">
                    <History className="h-4 w-4 shrink-0 text-amber-400" />
                    <span>该容器尚未发生崩溃重启，暂无上一次终止容器的日志。</span>
                  </div>
                ) : podLogs.loading ? (
                  <div className="rounded-xl border border-slate-800 bg-slate-950/60 px-4 py-6 text-center text-xs text-slate-400">
                    正在读取容器日志...
                  </div>
                ) : (
                  <LogViewer
                    key={`${podLogs.pod}-${podLogs.previous ? "prev" : "curr"}`}
                    lines={podLogs.text.split(/\r?\n/)}
                    filename={`${podLogs.pod}${podLogs.previous ? "-previous" : ""}.log`}
                  />
                )}
              </div>
            )}
          </div>

          {/* Environment Release History & One-Click Rollback */}
          <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
            <div className="mb-3 flex items-center justify-between">
              <h3 className="text-sm font-semibold text-white">
                {focusedEnv.name} · 历史发布与秒级回滚 ({envReleases.length})
              </h3>
              <Link href={`/releases?app=${encodeURIComponent(app.code)}`} className="text-xs text-sky-400 hover:underline">
                本应用全部发布单 →
              </Link>
            </div>
            {rollbackError && <p role="alert" className="rounded-lg border border-rose-500/40 bg-rose-500/10 p-3 text-sm text-rose-300">{rollbackError}</p>}
            {envReleases.length === 0 ? (
              <p className="py-6 text-center text-xs text-slate-500">该环境暂无发布快照。</p>
            ) : (
              <div className="divide-y divide-slate-800/80">
                {envReleases.slice(0, 8).map((rel) => (
                  <div
                    key={rel.id}
                    className="flex flex-wrap items-center justify-between gap-3 py-3 text-xs"
                  >
                    <Link href={`/releases/${rel.id}`} className="min-w-0 flex-1 hover:text-sky-300">
                      <div className="flex items-center gap-2">
                        <span className="font-mono font-semibold text-white">#{rel.id}</span>
                        <ExecutionModeBadge mode={rel.execution_mode} />
                        <span className="rounded bg-indigo-500/15 px-1.5 py-0.5 text-[10px] text-indigo-300">
                          {rel.strategy}
                        </span>
                        <span className="font-mono text-emerald-300">{rel.image}</span>
                      </div>
                    </Link>
                    <button
                      onClick={() => handleRollback(rel)}
                      aria-disabled={rollingBackId !== null}
                      className="inline-flex items-center gap-1 rounded-lg border border-amber-500/40 bg-amber-500/10 px-2.5 py-1 text-[11px] font-medium text-amber-300 hover:bg-amber-500/20 aria-disabled:opacity-50"
                    >
                      <RotateCcw className="h-3 w-3" />
                      {rollingBackId === rel.id ? "回滚中..." : "回滚到此版本"}
                    </button>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>
      )}

      {/* TAB 2: Pipeline Runs */}
      {tab === "runs" && (
        <div className="overflow-hidden rounded-2xl border border-slate-800 bg-[#0f1629]">
          {runs.length === 0 ? (
            <div className="py-14 text-center text-xs text-slate-400">
              还没有流水线记录，点击右上角「运行 CI/CD 流水线」即可启动。
            </div>
          ) : (
            <div className="divide-y divide-slate-800/80">
              {runs.map((r) => (
                <Link
                  key={r.id}
                  href={`/runs/${r.id}`}
                  className="flex flex-wrap items-center justify-between gap-4 px-5 py-4 text-xs transition hover:bg-slate-900/60"
                >
                  <div className="flex flex-wrap items-center gap-2.5">
                    <span className="font-mono text-sm font-semibold text-white">
                      Run #{r.run_number}
                    </span>
                    <span className="rounded-full bg-slate-800 px-2.5 py-0.5 text-sky-300">
                      {r.status}
                    </span>
                    <ExecutionModeBadge mode={r.execution_mode} />
                    <span className="font-mono text-slate-400">
                      {r.branch} ({r.commit})
                    </span>
                  </div>
                  <span className="inline-flex items-center gap-1 text-sky-400">
                    查看 DAG 与日志
                    <ExternalLink className="h-3.5 w-3.5" />
                  </span>
                </Link>
              ))}
            </div>
          )}
        </div>
      )}

      {/* TAB 3: Artifacts & Promote */}
      {tab === "artifacts" && (
        <div className="kd-surface rounded-2xl p-5">
          <div className="mb-4 flex flex-wrap items-start justify-between gap-3">
            <div>
              <h3 className="text-sm font-semibold tracking-tight text-white">不可变镜像制品库</h3>
              <p className="mt-0.5 text-xs text-slate-400">
                一次构建、多环境晋级：直接复用带 Digest 的不可变制品跨环境晋级发布，受控环境自动触发审批红线。
              </p>
            </div>
          </div>

          {lastPromotion && (
            <div className="mb-4 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-sky-500/35 bg-sky-500/10 px-4 py-3 text-xs text-sky-200">
              <div className="space-y-0.5">
                <div className="font-medium text-white">{lastPromotion.message}</div>
                <div className="font-mono text-[11px] text-sky-300/80">
                  不可变引用：{lastPromotion.immutable_ref} · 目标环境：{lastPromotion.target_env}
                </div>
              </div>
              <div className="flex items-center gap-2">
                {lastPromotion.release?.id && (
                  <Link
                    href={`/releases/${lastPromotion.release.id}`}
                    className="inline-flex items-center gap-1 rounded-lg bg-sky-500 px-3 py-1.5 text-xs font-medium text-white hover:bg-sky-400"
                  >
                    查看发布单 #{lastPromotion.release.id}
                    <ArrowUpRight className="h-3.5 w-3.5" />
                  </Link>
                )}
                {lastPromotion.run?.id && (
                  <Link
                    href={`/runs/${lastPromotion.run.id}`}
                    className="inline-flex items-center gap-1 rounded-lg border border-sky-500/40 bg-sky-500/15 px-3 py-1.5 text-xs font-medium text-sky-200 hover:bg-sky-500/25"
                  >
                    查看审批流水线 #{lastPromotion.run.run_number}
                    <ArrowUpRight className="h-3.5 w-3.5" />
                  </Link>
                )}
                {lastPromotion.mode === "waiting_approval" && (
                  <Link
                    href={
                      lastPromotion.workflow_instance_id
                        ? `/itsm/tickets/${lastPromotion.workflow_instance_id}`
                        : "/itsm/tickets"
                    }
                    className="inline-flex items-center gap-1 rounded-lg bg-amber-500 px-3 py-1.5 text-xs font-semibold text-slate-950 hover:bg-amber-400"
                  >
                    {lastPromotion.workflow_ticket_no
                      ? `查看审批流 ${lastPromotion.workflow_ticket_no}`
                      : "前往审批中心"}
                    <ArrowUpRight className="h-3.5 w-3.5" />
                  </Link>
                )}
              </div>
            </div>
          )}

          {artifacts.length === 0 ? (
            <p className="py-10 text-center text-xs text-slate-500">暂无镜像制品。</p>
          ) : (
            <div className="divide-y divide-slate-800/80">
              {artifacts.map((art) => (
                <div
                  key={art.id}
                  className="flex flex-wrap items-center justify-between gap-3 py-3.5 text-xs"
                >
                  <div>
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="rounded bg-emerald-500/15 px-2 py-0.5 font-mono font-semibold text-emerald-300">
                        {art.tag}
                      </span>
                      <span className="font-mono text-white">{art.full_image}</span>
                      <ExecutionModeBadge mode={art.execution_mode} />
                      {art.build_context === "demo-context" && (
                        <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-400">
                          示例构建上下文
                        </span>
                      )}
                    </div>
                    <div className="mt-1 font-mono text-[11px] text-slate-500">
                      {art.digest} · {art.branch} ({art.commit})
                    </div>
                  </div>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      onClick={() => handleCopyArtifact(art)}
                      className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-slate-300 hover:text-white"
                    >
                      {copiedId === art.id ? (
                        <Check className="h-3.5 w-3.5 text-emerald-400" />
                      ) : (
                        <Copy className="h-3.5 w-3.5" />
                      )}
                      {copiedId === art.id ? "已复制" : "复制"}
                    </button>
                    <button
                      type="button"
                      onClick={() => openPromoteModal(art)}
                      className="inline-flex items-center gap-1 rounded-lg bg-sky-500 px-3 py-1.5 text-xs font-medium text-white transition hover:bg-sky-400"
                    >
                      <Rocket className="h-3.5 w-3.5" />
                      晋级发布
                    </button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {/* TAB 4: Build & Pipeline Config (Dockerfile | DAG) */}
      {tab === "ci" && (
        <div className="space-y-4">
          <div className="inline-flex gap-1.5 rounded-xl border border-slate-800 bg-[#0f1629] p-1">
            <button
              onClick={() => setCiSubTab("dockerfile")}
              className={`inline-flex items-center gap-1.5 rounded-lg px-3.5 py-1.5 text-xs font-medium transition ${
                ciSubTab === "dockerfile"
                  ? "bg-sky-500 text-white"
                  : "text-slate-400 hover:text-white"
              }`}
            >
              <Hammer className="h-3.5 w-3.5" />
              Dockerfile 模板配置
            </button>
            <button
              onClick={() => setCiSubTab("pipeline")}
              className={`inline-flex items-center gap-1.5 rounded-lg px-3.5 py-1.5 text-xs font-medium transition ${
                ciSubTab === "pipeline"
                  ? "bg-sky-500 text-white"
                  : "text-slate-400 hover:text-white"
              }`}
            >
              <Workflow className="h-3.5 w-3.5" />
              DAG 流水线步骤编排
            </button>
            <button onClick={()=>setCiSubTab("webhook")} className={`inline-flex items-center gap-1.5 rounded-lg px-3.5 py-1.5 text-xs font-medium transition ${ciSubTab==="webhook"?"bg-sky-500 text-white":"text-slate-400 hover:text-white"}`}>
              <GitFork className="h-3.5 w-3.5" /> Git Webhook 触发
            </button>
          </div>

          {ciSubTab === "dockerfile" ? (
            <DockerfileStudio onDirtyChange={setEditorDirty} app={app} onSaved={setApp} />
          ) : ciSubTab === "pipeline" ? (
            <PipelineEditor onDirtyChange={setEditorDirty} app={app} onSaved={setApp} />
          ) : <div className="space-y-5">
            <section className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5"><h3 className="font-semibold text-white">Webhook 接入地址</h3><p className="mt-1 text-xs text-slate-400">将对应地址配置到 Git 服务的 Push 事件 Webhook。</p><div className="mt-4 space-y-2">{["github","gitlab","gitea"].map(p=>{const url=`${API_BASE}/webhooks/${p}/${encodeURIComponent(code)}`;return <div key={p} className="flex flex-wrap items-center gap-3 rounded-lg bg-slate-900/70 p-3"><span className="w-14 text-xs font-semibold uppercase text-sky-300">{p}</span><code className="min-w-0 flex-1 break-all text-xs text-slate-300">{url}</code><button onClick={()=>copyWebhook(url)} className="rounded-md border border-slate-700 px-2.5 py-1.5 text-xs text-slate-200"><Copy className="mr-1 inline h-3 w-3"/>复制</button></div>})}</div><div className="mt-4 flex flex-wrap items-center gap-3 border-t border-slate-800 pt-4"><span className="text-xs text-slate-400">签名密钥</span><code className="rounded bg-slate-950 px-3 py-2 text-xs text-slate-200">{webhookInfo?.secret_masked||"加载中…"} {webhookInfo?.secret_hint}</code><button disabled={webhookBusy} onClick={rotateWebhook} className="rounded-lg border border-rose-800 px-3 py-2 text-xs text-rose-300 disabled:opacity-50">重置签名密钥</button></div>{webhookResult?.secret&&<div className="mt-3 flex flex-wrap items-center gap-2 rounded-lg border kd-tone-warning kd-tinted p-3"><code className="flex-1 break-all text-xs text-amber-200">{webhookResult.secret}</code><button onClick={()=>copyWebhook(webhookResult.secret!)} className="text-xs kd-tone-warning"><Copy className="mr-1 inline h-3 w-3"/>复制</button></div>}</section>
            <section className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5"><h3 className="font-semibold text-white">本地模拟真实 Webhook 测试</h3><p className="mt-1 text-xs text-slate-400">服务端会用此应用的密钥签名并执行相同验签流程。</p><div className="mt-4 grid gap-3 md:grid-cols-2"><label className="text-xs text-slate-400">Git 提供商<select value={webhookProvider} onChange={e=>setWebhookProvider(e.target.value)} className="mt-1 block w-full rounded-lg border border-slate-700 bg-slate-900 p-2 text-white"><option value="github">GitHub</option><option value="gitlab">GitLab</option><option value="gitea">Gitea</option></select></label><label className="text-xs text-slate-400">分支<input value={webhookBranch} onChange={e=>setWebhookBranch(e.target.value)} className="mt-1 block w-full rounded-lg border border-slate-700 bg-slate-900 p-2 text-white"/></label><label className="text-xs text-slate-400">Commit Message<input value={webhookMessage} onChange={e=>setWebhookMessage(e.target.value)} className="mt-1 block w-full rounded-lg border border-slate-700 bg-slate-900 p-2 text-white"/></label><label className="text-xs text-slate-400">执行模式<select value={webhookMode} onChange={e=>setWebhookMode(e.target.value)} className="mt-1 block w-full rounded-lg border border-slate-700 bg-slate-900 p-2 text-white"><option value="mock">mock 本地模拟</option><option value="k8s_live">k8s_live 真实 K8s Job</option><option value="k8s_kaniko">k8s_kaniko 真实 Kaniko 构建推送</option></select></label></div><button disabled={webhookBusy} onClick={simulateWebhook} className="mt-4 rounded-lg bg-sky-500 px-4 py-2.5 text-sm font-semibold text-white disabled:opacity-50">{webhookBusy?"发送中…":"模拟发送签名 Webhook"}</button>{webhookResult&&<div className="mt-3 rounded-lg border border-slate-700 p-3 text-sm text-slate-200">{webhookResult.message} {webhookResult.runId&&<Link className="ml-2 text-sky-300 hover:underline" href={`/runs/${webhookResult.runId}`}>查看 Run →</Link>}</div>}</section>
            <section className="overflow-hidden rounded-2xl border border-slate-800 bg-[#0f1629]"><div className="border-b border-slate-800 p-5"><h3 className="font-semibold text-white">Webhook 投递历史</h3></div><div className="overflow-x-auto"><table className="w-full text-left text-xs"><thead className="text-slate-400"><tr>{["提供商 / 事件","分支","Commit","签名校验","结果","运行"].map(x=><th key={x} className="px-4 py-3">{x}</th>)}</tr></thead><tbody>{webhookInfo?.deliveries?.length?webhookInfo.deliveries.map(d=><tr key={d.id} className="border-t border-slate-800 text-slate-300"><td className="px-4 py-3"><span className="uppercase text-sky-300">{d.provider}</span><div className="mt-1 text-slate-500">{d.event_type}</div></td><td className="px-4 py-3">{d.branch||"—"}</td><td className="px-4 py-3 font-mono">{d.commit?d.commit.slice(0,8):"—"}</td><td className="px-4 py-3"><span className={d.signature_valid?"text-emerald-400":"text-rose-400"}>{d.signature_valid?"验签通过":"验签失败"}</span></td><td className="px-4 py-3"><span className={d.status==="triggered"?"text-emerald-300":"text-slate-400"}>{d.status}</span><div className="mt-1 text-slate-500">{d.message}</div></td><td className="px-4 py-3">{d.run_id?<Link className="text-sky-300 hover:underline" href={`/runs/${d.run_id}`}>Run #{d.run_number} →</Link>:"—"}</td></tr>):<tr><td colSpan={6} className="px-4 py-8 text-center text-slate-500">暂无投递记录</td></tr>}</tbody></table></div></section>
          </div>}
        </div>
      )}

      {/* TAB 5: K8s Deployment Config & Diff */}
      {tab === "cd" && <K8sConfigEditor onDirtyChange={setEditorDirty} app={app} onUpdated={loadApp} />}

      <TriggerRunModal
        open={modalOpen}
        app={app}
        defaultTab={modalTab}
        defaultEnvCode={modalEnv}
        defaultImage={modalImage}
        recentImages={[...new Set(artifacts.slice(0, 5).map((artifact) => artifact.full_image))]}
        onClose={() => setModalOpen(false)}
        onDeployed={async () => {
          await Promise.all([loadApp(), loadWorkloadStatus()]);
        }}
      />

      <EnableEnvModal
        open={enableEnvOpen}
        app={app}
        onClose={() => setEnableEnvOpen(false)}
        onEnabled={async (created) => {
          await loadApp();
          setSelectedEnvCode(created.code);
        }}
      />

      {promoteTarget && (
        <Modal
          title="制品跨环境晋级发布"
          description="复用不可变镜像 Digest 晋级至目标环境，受控生产环境将自动触发审批与封网校验。"
          icon={<Rocket className="h-4 w-4 text-sky-400" />}
          size="md"
          busy={promoting}
          onClose={() => setPromoteTarget(null)}
        >
          <form onSubmit={handleConfirmPromote} className="flex flex-col">
            <div className="space-y-4 p-5 text-xs">
              <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-3.5">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="rounded bg-emerald-500/15 px-2 py-0.5 font-mono font-semibold text-emerald-300">
                    {promoteTarget.tag}
                  </span>
                  <span className="break-all font-mono text-white">
                    {promoteTarget.full_image}
                  </span>
                </div>
                <div className="mt-1.5 break-all font-mono text-[11px] text-slate-400">
                  Digest: {promoteTarget.digest || "—"} · {promoteTarget.branch} ({promoteTarget.commit})
                </div>
              </div>

              {promoteError && (
                <div
                  role="alert"
                  className="flex items-start gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-3 py-2.5 text-rose-200"
                >
                  <AlertCircle className="mt-0.5 h-4 w-4 shrink-0 text-rose-400" />
                  <span>{promoteError}</span>
                </div>
              )}

              <div>
                <label className="mb-1.5 block text-xs font-medium text-slate-300">
                  目标已启用环境
                </label>
                <div className="space-y-2">
                  {app.environments.map((env) => {
                    const selected = promoteEnvCode === env.code;
                    return (
                      <label
                        key={env.code}
                        className={`flex cursor-pointer items-center justify-between gap-3 rounded-xl border px-3.5 py-2.5 transition ${
                          selected
                            ? "border-sky-500 bg-sky-500/10 text-white"
                            : "border-slate-800 bg-slate-900/50 text-slate-300 hover:border-slate-700"
                        }`}
                      >
                        <div className="flex items-center gap-2.5">
                          <input
                            type="radio"
                            name="promote_target_env"
                            value={env.code}
                            checked={selected}
                            onChange={() => setPromoteEnvCode(env.code)}
                            className="accent-sky-500"
                          />
                          <div>
                            <div className="font-medium">
                              {env.name}{" "}
                              <span className="font-mono text-[11px] text-slate-400">
                                ({env.code})
                              </span>
                            </div>
                            <div className="font-mono text-[10px] text-slate-400">
                              {env.cluster} / {env.namespace} ·{" "}
                              {STRATEGY_META[env.strategy]?.short || env.strategy}
                            </div>
                          </div>
                        </div>
                        <span
                          className={`rounded-full border px-2 py-0.5 text-[10px] font-medium ${
                            env.require_approve
                              ? "border-amber-500/35 bg-amber-500/10 text-amber-300"
                              : "border-emerald-500/30 bg-emerald-500/10 text-emerald-300"
                          }`}
                        >
                          {env.require_approve ? "需审批放行" : "直通发布"}
                        </span>
                      </label>
                    );
                  })}
                </div>
              </div>

              <div>
                <label className="mb-1.5 block text-xs font-medium text-slate-300">
                  发布备注 / 变更说明（选填）
                </label>
                <textarea
                  rows={3}
                  value={promoteReason}
                  onChange={(e) => setPromoteReason(e.target.value)}
                  placeholder="例如：QA 回归通过，晋级至生产环境执行蓝绿预览验证"
                  className="w-full rounded-xl border border-slate-700 bg-slate-900 p-2.5 text-xs text-white outline-none focus:border-sky-500 focus:ring-2 focus:ring-sky-500/20"
                />
              </div>
            </div>

            <div className="flex items-center justify-end gap-2 border-t border-slate-800 px-5 py-3">
              <button
                type="button"
                disabled={promoting}
                onClick={() => setPromoteTarget(null)}
                className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300 hover:bg-slate-800"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={promoting || !promoteEnvCode}
                className="inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-4 py-1.5 text-xs font-medium text-white hover:bg-sky-400 disabled:opacity-50"
              >
                <Rocket className="h-3.5 w-3.5" />
                {promoting ? "正在提交晋级..." : "确认晋级发布"}
              </button>
            </div>
          </form>
        </Modal>
      )}
    </div>
  );
}
