"use client";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import {
  AlertCircle,
  ArrowLeft,
  Check,
  CheckCircle2,
  Copy,
  ExternalLink,
  Hammer,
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
  Artifact,
  PipelineRun,
  ReleaseRecord,
  STRATEGY_META,
  WorkloadStatus,
} from "@/lib/types";
import DockerfileStudio from "@/components/DockerfileStudio";
import K8sConfigEditor from "@/components/K8sConfigEditor";
import PipelineEditor from "@/components/PipelineEditor";
import TriggerRunModal from "@/components/TriggerRunModal";
import CreateEnvModal from "@/components/CreateEnvModal";
import { useGovernance } from "@/components/UserContext";

type WorkbenchTab = "environments" | "runs" | "artifacts" | "ci" | "cd";

export default function AppWorkbenchPage() {
  const params = useParams<{ code: string }>();
  const code = params?.code || "";
  const { actorHeaders, refreshGovernance } = useGovernance();

  const [app, setApp] = useState<AppSummary | null>(null);
  const [runs, setRuns] = useState<PipelineRun[]>([]);
  const [artifacts, setArtifacts] = useState<Artifact[]>([]);
  const [releases, setReleases] = useState<ReleaseRecord[]>([]);

  const [tab, setTab] = useState<WorkbenchTab>("environments");
  const [ciSubTab, setCiSubTab] = useState<"dockerfile" | "pipeline">("dockerfile");
  const [selectedEnvCode, setSelectedEnvCode] = useState<string>("dev");
  const [createEnvOpen, setCreateEnvOpen] = useState(false);
  const [envErr, setEnvErr] = useState("");

  // Live K8s Pod status & logs for the focused environment
  const [workload, setWorkload] = useState<WorkloadStatus | null>(null);
  const [loadingStatus, setLoadingStatus] = useState(false);
  const [podLogs, setPodLogs] = useState<{ pod: string; text: string } | null>(null);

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
      const appRes = await fetch(`${API_BASE}/apps/${encodeURIComponent(code)}`);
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

      const [runsRes, artRes, relRes] = await Promise.all([
        fetch(`${API_BASE}/runs?app=${encodeURIComponent(code)}`).then((r) => r.json()),
        fetch(`${API_BASE}/apps/${encodeURIComponent(code)}/artifacts`).then((r) => r.json()),
        fetch(`${API_BASE}/apps/${encodeURIComponent(code)}/releases`).then((r) => r.json()),
      ]);
      setRuns(runsRes.runs || []);
      setArtifacts(artRes.artifacts || []);
      setReleases(relRes.releases || []);
      setNotFound(false);
    } catch {
      // ignore
    }
  }, [code]);

  const loadWorkloadStatus = useCallback(async () => {
    if (!code || !selectedEnvCode) return;
    setLoadingStatus(true);
    try {
      const res = await fetch(
        `${API_BASE}/apps/${encodeURIComponent(code)}/environments/${encodeURIComponent(selectedEnvCode)}/status`
      );
      if (res.ok) {
        setWorkload(await res.json());
      }
    } finally {
      setLoadingStatus(false);
    }
  }, [code, selectedEnvCode]);

  useEffect(() => {
    loadApp();
  }, [loadApp]);

  useEffect(() => {
    if (tab === "environments") {
      setPodLogs(null);
      loadWorkloadStatus();
    }
  }, [tab, loadWorkloadStatus]);

  const handleViewPodLogs = async (podName: string) => {
    const res = await fetch(
      `${API_BASE}/apps/${encodeURIComponent(code)}/environments/${encodeURIComponent(selectedEnvCode)}/pods/${encodeURIComponent(podName)}/logs?tail=80`
    );
    const data = await res.json().catch(() => ({}));
    setPodLogs({
      pod: podName,
      text: res.ok ? data.logs || "(容器暂无日志输出)" : data.error || "读取日志失败",
    });
  };

  const handleRollback = async (releaseId: number) => {
    setRollingBackId(releaseId);
    try {
      const res = await fetch(`${API_BASE}/releases/${releaseId}/rollback`, {
        method: "POST",
      });
      if (res.ok) {
        await Promise.all([loadApp(), loadWorkloadStatus()]);
      }
    } finally {
      setRollingBackId(null);
    }
  };

  const handleCopyArtifact = async (art: Artifact) => {
    await navigator.clipboard.writeText(art.full_image);
    setCopiedId(art.id);
    setTimeout(() => setCopiedId(null), 1600);
  };

  const handleDeleteEnv = async (envCode: string) => {
    setEnvErr("");
    const res = await fetch(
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
          className="mt-4 inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-4 py-2 text-xs font-semibold text-slate-950"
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
  const envReleases = releases.filter((r) => r.environment === focusedEnv?.code);

  return (
    <div className="space-y-5">
      {/* Breadcrumb */}
      <div className="flex items-center gap-2 text-xs text-slate-400">
        <Link href="/apps" className="inline-flex items-center gap-1 hover:text-sky-300">
          <ArrowLeft className="h-3.5 w-3.5" />
          应用管理
        </Link>
        <span>/</span>
        <span className="text-slate-200">{app.name}</span>
      </div>

      {/* Slim, Calm App Header (Only 2 Clean Actions!) */}
      <section className="rounded-2xl border border-slate-800 bg-[#0f1629] px-6 pt-5 pb-3">
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div>
            <div className="flex items-center gap-2.5">
              <h1 className="text-xl font-semibold text-white">{app.name}</h1>
              <span className="rounded bg-slate-800 px-2 py-0.5 font-mono text-xs text-sky-300">
                {app.code}
              </span>
              {app.tier === "P0" && (
                <span className="rounded bg-rose-500/15 px-1.5 py-0.5 font-mono text-[11px] font-semibold text-rose-300">
                  P0 核心
                </span>
              )}
            </div>
            <p className="mt-1.5 text-xs text-slate-400">
              项目：{app.project_name || app.project_code} · 负责人：
              {(app.owners || []).join("、") || "-"} · 默认分支：
              <span className="font-mono text-slate-300">{app.default_branch}</span>
            </p>
          </div>

          <div className="flex items-center gap-2.5">
            <button
              onClick={() => openTriggerModal("direct", focusedEnv?.code, "nginx:1.27-alpine")}
              className="inline-flex items-center gap-1.5 rounded-xl border border-slate-700 bg-slate-900 px-3.5 py-2 text-xs font-medium text-slate-200 transition hover:border-emerald-500 hover:text-emerald-300"
            >
              <Rocket className="h-3.5 w-3.5" />
              直接部署镜像
            </button>
            <button
              onClick={() => openTriggerModal("pipeline")}
              className="inline-flex items-center gap-1.5 rounded-xl bg-sky-500 px-4 py-2 text-xs font-semibold text-slate-950 shadow-sm transition hover:bg-sky-400"
            >
              <Play className="h-3.5 w-3.5" />
              运行 CI/CD 流水线
            </button>
          </div>
        </div>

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
                onClick={() => setTab(item.id)}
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
                          ? "bg-sky-500 text-slate-950"
                          : "text-slate-400 hover:text-white"
                      }`}
                    >
                      {env.name} ({env.code})
                    </button>
                  );
                })}
              </div>
              <button
                onClick={() => setCreateEnvOpen(true)}
                className="inline-flex items-center gap-1 rounded-xl border border-dashed border-sky-500/50 bg-sky-500/10 px-3 py-2 text-xs font-medium text-sky-300 transition hover:bg-sky-500/20"
              >
                <Plus className="h-3.5 w-3.5" />
                新建环境
              </button>
            </div>

            <div className="flex items-center gap-2">
              {focusedEnv.code !== "prod" && focusedEnv.code !== "dev" && (
                <button
                  onClick={() => handleDeleteEnv(focusedEnv.code)}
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
                onClick={() => setTab("cd")}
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
                onClick={() => openTriggerModal("direct", focusedEnv.code, "nginx:1.27-alpine")}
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
                          重启 {pod.restarts} · 节点 {pod.node_name || "-"}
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
              <div className="mt-4 rounded-xl border border-slate-800 bg-[#070b14] p-4">
                <div className="mb-2 flex items-center justify-between text-xs">
                  <span className="font-mono text-sky-300">容器日志 · {podLogs.pod}</span>
                  <button
                    onClick={() => setPodLogs(null)}
                    className="text-slate-400 hover:text-white"
                  >
                    关闭
                  </button>
                </div>
                <pre className="max-h-56 overflow-auto font-mono text-[11px] leading-5 text-slate-200">
                  {podLogs.text}
                </pre>
              </div>
            )}
          </div>

          {/* Environment Release History & One-Click Rollback */}
          <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
            <div className="mb-3 flex items-center justify-between">
              <h3 className="text-sm font-semibold text-white">
                {focusedEnv.name} · 历史发布与秒级回滚 ({envReleases.length})
              </h3>
              <Link href="/releases" className="text-xs text-sky-400 hover:underline">
                全部发布单 →
              </Link>
            </div>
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
                        <span className="rounded bg-indigo-500/15 px-1.5 py-0.5 text-[10px] text-indigo-300">
                          {rel.strategy}
                        </span>
                        <span className="font-mono text-emerald-300">{rel.image}</span>
                      </div>
                    </Link>
                    <button
                      onClick={() => handleRollback(rel.id)}
                      disabled={rollingBackId === rel.id}
                      className="inline-flex items-center gap-1 rounded-lg border border-amber-500/40 bg-amber-500/10 px-2.5 py-1 text-[11px] font-medium text-amber-300 hover:bg-amber-500/20 disabled:opacity-50"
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
                    {r.execution_mode === "k8s_live" && (
                      <span className="rounded bg-emerald-500/15 px-2 py-0.5 text-[11px] text-emerald-300">
                        ☸️ 真实 K8s Job
                      </span>
                    )}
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
        <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
          <div className="mb-4">
            <h3 className="text-sm font-semibold text-white">不可变镜像制品库</h3>
            <p className="mt-0.5 text-xs text-slate-400">
              一次构建、多环境晋级：选中任意历史镜像即可直接部署到 Dev 或 Prod，无需重新编译。
            </p>
          </div>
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
                    <div className="flex items-center gap-2">
                      <span className="rounded bg-emerald-500/15 px-2 py-0.5 font-mono font-semibold text-emerald-300">
                        {art.tag}
                      </span>
                      <span className="font-mono text-white">{art.full_image}</span>
                    </div>
                    <div className="mt-1 font-mono text-[11px] text-slate-500">
                      {art.digest} · {art.branch} ({art.commit})
                    </div>
                  </div>
                  <div className="flex items-center gap-2">
                    <button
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
                      onClick={() => openTriggerModal("direct", focusedEnv?.code, art.full_image)}
                      className="inline-flex items-center gap-1 rounded-lg bg-sky-500/15 px-3 py-1.5 text-xs font-medium text-sky-300 hover:bg-sky-500 hover:text-slate-950"
                    >
                      <Rocket className="h-3.5 w-3.5" />
                      一键部署 / 晋级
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
                  ? "bg-sky-500 text-slate-950"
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
                  ? "bg-sky-500 text-slate-950"
                  : "text-slate-400 hover:text-white"
              }`}
            >
              <Workflow className="h-3.5 w-3.5" />
              DAG 流水线步骤编排
            </button>
          </div>

          {ciSubTab === "dockerfile" ? (
            <DockerfileStudio app={app} onSaved={setApp} />
          ) : (
            <PipelineEditor app={app} onSaved={setApp} />
          )}
        </div>
      )}

      {/* TAB 5: K8s Deployment Config & Diff */}
      {tab === "cd" && <K8sConfigEditor app={app} onUpdated={loadApp} />}

      <TriggerRunModal
        open={modalOpen}
        app={app}
        defaultTab={modalTab}
        defaultEnvCode={modalEnv}
        defaultImage={modalImage}
        onClose={() => setModalOpen(false)}
        onDeployed={async () => {
          await Promise.all([loadApp(), loadWorkloadStatus()]);
        }}
      />

      <CreateEnvModal
        open={createEnvOpen}
        app={app}
        onClose={() => setCreateEnvOpen(false)}
        onCreated={async (created) => {
          await loadApp();
          setSelectedEnvCode(created.code);
        }}
      />
    </div>
  );
}
