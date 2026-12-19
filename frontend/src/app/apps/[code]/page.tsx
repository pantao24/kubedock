"use client";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { useParams, useRouter } from "next/navigation";
import {
  ArrowLeft,
  Check,
  Copy,
  ExternalLink,
  GitBranch,
  Hammer,
  LayoutDashboard,
  Package,
  Play,
  RotateCcw,
  Sliders,
  Workflow,
} from "lucide-react";
import {
  API_BASE,
  AppSummary,
  Artifact,
  PipelineRun,
  ReleaseRecord,
  STRATEGY_META,
  Strategy,
} from "@/lib/types";
import DockerfileStudio from "@/components/DockerfileStudio";
import K8sConfigEditor from "@/components/K8sConfigEditor";
import PipelineEditor from "@/components/PipelineEditor";
import LiveK8sPanel from "@/components/LiveK8sPanel";
import { useGovernance } from "@/components/UserContext";

type WorkbenchTab = "overview" | "artifacts" | "dockerfile" | "k8s" | "pipeline";

export default function AppWorkbenchPage() {
  const params = useParams<{ code: string }>();
  const router = useRouter();
  const code = params?.code || "";
  const { actorHeaders, runtimeStatus, refreshGovernance } = useGovernance();

  const [app, setApp] = useState<AppSummary | null>(null);
  const [runs, setRuns] = useState<PipelineRun[]>([]);
  const [artifacts, setArtifacts] = useState<Artifact[]>([]);
  const [releases, setReleases] = useState<ReleaseRecord[]>([]);
  const [tab, setTab] = useState<WorkbenchTab>("overview");
  const [branch, setBranch] = useState("main");
  const [strategy, setStrategy] = useState<Strategy>("blue_green");
  const [execMode, setExecMode] = useState<"k8s_live" | "mock">("k8s_live");
  const [targetImage, setTargetImage] = useState("nginx:1.27-alpine");
  const [loading, setLoading] = useState(false);
  const [copiedId, setCopiedId] = useState<number | null>(null);
  const [notFound, setNotFound] = useState(false);
  const [actionError, setActionError] = useState("");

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
      setBranch(appData.default_branch || "main");
      const prod = appData.environments.find((e) => e.code === "prod");
      if (prod) setStrategy(prod.strategy);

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

  useEffect(() => {
    loadApp();
  }, [loadApp]);

  const handleTriggerRun = async () => {
    if (!app) return;
    setLoading(true);
    setActionError("");
    try {
      const effectiveMode =
        execMode === "k8s_live" && runtimeStatus?.k8s_ci_ready ? "k8s_live" : "mock";
      const res = await fetch(`${API_BASE}/apps/${app.code}/runs`, {
        method: "POST",
        headers: { "Content-Type": "application/json", ...actorHeaders() },
        body: JSON.stringify({
          branch,
          strategy,
          mode: effectiveMode,
          target_image: effectiveMode === "k8s_live" ? targetImage : undefined,
        }),
      });
      const data = await res.json();
      if (!res.ok) {
        setActionError(data.error || "触发失败");
        await refreshGovernance();
        return;
      }
      if (data.id) {
        await refreshGovernance();
        router.push(`/runs/${data.id}`);
      }
    } finally {
      setLoading(false);
    }
  };

  const handleRollback = async (releaseId: number) => {
    setLoading(true);
    try {
      const res = await fetch(`${API_BASE}/releases/${releaseId}/rollback`, {
        method: "POST",
      });
      if (res.ok) {
        await loadApp();
      }
    } finally {
      setLoading(false);
    }
  };

  const handleCopyArtifact = async (art: Artifact) => {
    await navigator.clipboard.writeText(art.full_image);
    setCopiedId(art.id);
    setTimeout(() => setCopiedId(null), 1600);
  };

  if (notFound) {
    return (
      <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-10 text-center">
        <p className="text-sm text-slate-300">未找到应用 `{code}`。</p>
        <Link
          href="/apps"
          className="mt-4 inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-4 py-2 text-xs font-semibold text-slate-950"
        >
          <ArrowLeft className="h-3.5 w-3.5" /> 返回应用总览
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

  return (
    <div className="space-y-6">
      {/* Breadcrumb */}
      <div className="flex items-center gap-2 text-xs text-slate-400">
        <Link href="/apps" className="inline-flex items-center gap-1 hover:text-sky-300">
          <ArrowLeft className="h-3.5 w-3.5" />
          应用总览
        </Link>
        <span>/</span>
        <span className="text-slate-200">{app.name}</span>
      </div>

      {/* App Header & Quick Trigger Bar */}
      {actionError && (
        <div className="rounded-xl border border-rose-500/40 bg-rose-500/10 px-4 py-3 text-xs text-rose-200">
          ⚠️ {actionError}
        </div>
      )}
      <section className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5 shadow-xl">
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div>
            <div className="flex flex-wrap items-center gap-2.5">
              <h1 className="text-xl font-semibold text-white">{app.name}</h1>
              <span className="rounded-md bg-slate-800 px-2 py-0.5 font-mono text-xs text-sky-300">
                {app.code}
              </span>
              <span className="rounded-md border border-slate-700 px-2 py-0.5 text-xs text-slate-300">
                {app.registry_type}
              </span>
              <span className="rounded-md border border-emerald-500/30 bg-emerald-500/10 px-2 py-0.5 text-xs text-emerald-300">
                {app.dockerfile?.mode === "template"
                  ? `Dockerfile 模板: ${app.dockerfile.stack}`
                  : `仓库 Dockerfile: ${app.dockerfile?.dockerfile_path}`}
              </span>
            </div>
            <p className="mt-1.5 flex flex-wrap items-center gap-4 text-xs text-slate-400">
              <span className="inline-flex items-center gap-1">
                <GitBranch className="h-3.5 w-3.5" /> {app.repo_url}
              </span>
              <span className="inline-flex items-center gap-1">
                <Package className="h-3.5 w-3.5" /> {app.image_repository}
              </span>
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-2.5">
            {runtimeStatus?.k8s_ci_ready && (
              <select
                value={execMode}
                onChange={(e) => setExecMode(e.target.value as "k8s_live" | "mock")}
                className="rounded-lg border border-emerald-500/40 bg-emerald-500/10 px-3 py-2 text-xs font-medium text-emerald-300 focus:border-sky-500 focus:outline-none"
              >
                <option value="k8s_live" className="bg-slate-900 text-white">
                  ☸️ 真实 K8s Job + 真部署
                </option>
                <option value="mock" className="bg-slate-900 text-white">
                  🧪 本地快速模拟 (Mock)
                </option>
              </select>
            )}
            {runtimeStatus?.k8s_ci_ready && execMode === "k8s_live" && (
              <input
                value={targetImage}
                onChange={(e) => setTargetImage(e.target.value)}
                className="w-44 rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-emerald-300 focus:border-sky-500 focus:outline-none"
                placeholder="部署镜像如 nginx:1.27-alpine"
              />
            )}
            <input
              value={branch}
              onChange={(e) => setBranch(e.target.value)}
              className="w-24 rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white focus:border-sky-500 focus:outline-none"
              placeholder="分支名"
            />
            <select
              value={strategy}
              onChange={(e) => setStrategy(e.target.value as Strategy)}
              className="rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white focus:border-sky-500 focus:outline-none"
            >
              {(Object.keys(STRATEGY_META) as Strategy[]).map((st) => (
                <option key={st} value={st}>
                  生产策略：{STRATEGY_META[st].name}
                </option>
              ))}
            </select>
            <button
              onClick={handleTriggerRun}
              disabled={loading}
              className="inline-flex items-center gap-2 rounded-lg bg-sky-500 px-4 py-2 text-xs font-semibold text-slate-950 transition hover:bg-sky-400 disabled:opacity-50"
            >
              <Play className="h-4 w-4" />
              运行 CI/CD 流水线
            </button>
          </div>
        </div>

        {/* App Sub-Navigation Tabs */}
        <div className="mt-5 flex gap-1.5 overflow-x-auto border-t border-slate-800/80 pt-3.5">
          {[
            { id: "overview" as const, label: "概览与发布", icon: LayoutDashboard },
            { id: "artifacts" as const, label: `镜像制品库 (${artifacts.length})`, icon: Package },
            { id: "dockerfile" as const, label: "Dockerfile 生成器", icon: Hammer },
            { id: "k8s" as const, label: "K8s 环境与 YAML", icon: Sliders },
            { id: "pipeline" as const, label: "可视化流水线编排", icon: Workflow },
          ].map((item) => {
            const Icon = item.icon;
            const active = tab === item.id;
            return (
              <button
                key={item.id}
                onClick={() => setTab(item.id)}
                className={`inline-flex shrink-0 items-center gap-1.5 rounded-lg px-3.5 py-2 text-xs font-medium transition ${
                  active
                    ? "bg-sky-500/15 text-sky-300 ring-1 ring-sky-500/30"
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

      {/* Tab 1: Overview */}
      {tab === "overview" && (
        <div className="space-y-6">
          {/* Environments */}
          <div className="grid gap-4 sm:grid-cols-2">
            {app.environments.map((env) => (
              <div
                key={env.code}
                className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5"
              >
                <div className="flex items-center justify-between">
                  <div className="flex items-center gap-2">
                    <span className="text-base font-semibold text-white">{env.name}</span>
                    <span className="rounded bg-slate-800 px-2 py-0.5 font-mono text-xs text-slate-300">
                      {env.namespace}
                    </span>
                  </div>
                  <span className="rounded-full border border-indigo-500/30 bg-indigo-500/10 px-2.5 py-0.5 text-xs text-indigo-300">
                    {STRATEGY_META[env.strategy]?.name}
                    {env.strategy === "blue_green" ? ` · ${env.active_color}` : ""}
                  </span>
                </div>
                <div className="mt-3 font-mono text-xs text-emerald-300">
                  线上镜像：{env.current_image}
                </div>
                <div className="mt-2 flex items-center justify-between text-xs text-slate-400">
                  <span>
                    集群：{env.cluster} · 副本 {env.replicas}/{env.replicas} Ready · 端口{" "}
                    {env.manifest?.port || 8080}
                  </span>
                  <button
                    onClick={() => setTab("k8s")}
                    className="text-sky-400 hover:underline"
                  >
                    调整配置与 YAML →
                  </button>
                </div>
              </div>
            ))}
          </div>

          {/* Real Kubernetes client-go Live Deploy & Pods */}
          <LiveK8sPanel app={app} onDeployed={loadApp} />

          {/* Runs & Releases Split */}
          <div className="grid gap-5 lg:grid-cols-2">
            {/* Recent Runs */}
            <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
              <div className="mb-3 flex items-center justify-between">
                <h3 className="text-sm font-semibold text-white">最近流水线运行</h3>
                <span className="text-[11px] text-slate-500">点击进入独立 DAG 大屏</span>
              </div>
              {runs.length === 0 ? (
                <div className="rounded-xl border border-dashed border-slate-800 py-10 text-center text-xs text-slate-500">
                  还没有运行过流水线，点击右上角「运行 CI/CD 流水线」立即体验！
                </div>
              ) : (
                <div className="space-y-2.5">
                  {runs.slice(0, 6).map((r) => (
                    <Link
                      key={r.id}
                      href={`/runs/${r.id}`}
                      className="flex items-center justify-between rounded-xl border border-slate-800 bg-slate-900/60 px-3.5 py-2.5 text-xs transition hover:border-sky-500/50"
                    >
                      <div>
                        <span className="font-mono font-semibold text-white">
                          Run #{r.run_number}
                        </span>
                        <span className="ml-2 text-slate-400">
                          {r.branch} ({r.commit})
                        </span>
                      </div>
                      <span className="inline-flex items-center gap-1.5 text-sky-300">
                        {r.status}
                        <ExternalLink className="h-3 w-3" />
                      </span>
                    </Link>
                  ))}
                </div>
              )}
            </div>

            {/* Recent Releases */}
            <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
              <div className="mb-3 flex items-center justify-between">
                <h3 className="text-sm font-semibold text-white">历史发布快照与一键回滚</h3>
                <Link href="/releases" className="text-xs text-sky-400 hover:underline">
                  全部发布单 →
                </Link>
              </div>
              {releases.length === 0 ? (
                <div className="rounded-xl border border-dashed border-slate-800 py-10 text-center text-xs text-slate-500">
                  暂无发布记录。
                </div>
              ) : (
                <div className="space-y-2.5">
                  {releases.slice(0, 6).map((rel) => (
                    <div
                      key={rel.id}
                      className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-800 bg-slate-900/60 px-3.5 py-2.5 text-xs"
                    >
                      <Link href={`/releases/${rel.id}`} className="min-w-0 flex-1 hover:text-sky-300">
                        <div className="flex items-center gap-1.5">
                          <span className="font-mono font-semibold text-white">#{rel.id}</span>
                          <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-sky-300">
                            {rel.environment}
                          </span>
                          <span className="rounded bg-indigo-500/15 px-1.5 py-0.5 text-[10px] text-indigo-300">
                            {rel.strategy}
                          </span>
                        </div>
                        <div className="mt-1 truncate font-mono text-[11px] text-slate-400">
                          {rel.image}
                        </div>
                      </Link>
                      <button
                        onClick={() => handleRollback(rel.id)}
                        disabled={loading}
                        className="inline-flex shrink-0 items-center gap-1 rounded-lg border border-amber-500/40 bg-amber-500/10 px-2.5 py-1 text-[11px] font-medium text-amber-300 hover:bg-amber-500/20"
                      >
                        <RotateCcw className="h-3 w-3" />
                        回滚
                      </button>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Tab 2: Artifacts */}
      {tab === "artifacts" && (
        <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
          <div className="mb-4">
            <h3 className="text-sm font-semibold text-white">
              不可变镜像制品列表（OCI V2 · 一次构建，多环境晋级）
            </h3>
            <p className="mt-1 text-xs text-slate-400">
              每次 Kaniko 构建都会生成带不可变 sha256 Digest 的版本记录，确保开发、测试、生产运行的是完全一致的镜像包。
            </p>
          </div>
          {artifacts.length === 0 ? (
            <p className="py-8 text-center text-xs text-slate-500">暂无镜像制品。</p>
          ) : (
            <div className="space-y-2.5">
              {artifacts.map((art) => (
                <div
                  key={art.id}
                  className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-800 bg-slate-900/60 px-4 py-3 text-xs"
                >
                  <div>
                    <div className="flex items-center gap-2">
                      <span className="rounded bg-emerald-500/15 px-2 py-0.5 font-mono font-semibold text-emerald-300">
                        {art.tag}
                      </span>
                      <span className="font-mono text-white">{art.full_image}</span>
                    </div>
                    <div className="mt-1 flex flex-wrap gap-3 font-mono text-[11px] text-slate-500">
                      <span>{art.digest}</span>
                      <span>
                        分支: {art.branch} ({art.commit})
                      </span>
                    </div>
                  </div>
                  <button
                    onClick={() => handleCopyArtifact(art)}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-slate-300 hover:text-white"
                  >
                    {copiedId === art.id ? (
                      <Check className="h-3.5 w-3.5 text-emerald-400" />
                    ) : (
                      <Copy className="h-3.5 w-3.5" />
                    )}
                    {copiedId === art.id ? "已复制" : "复制镜像地址"}
                  </button>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {/* Tab 3: Dockerfile Studio */}
      {tab === "dockerfile" && <DockerfileStudio app={app} onSaved={setApp} />}

      {/* Tab 4: K8s Config & YAML Diff */}
      {tab === "k8s" && <K8sConfigEditor app={app} onUpdated={loadApp} />}

      {/* Tab 5: Visual DAG Pipeline Editor */}
      {tab === "pipeline" && <PipelineEditor app={app} onSaved={setApp} />}
    </div>
  );
}
