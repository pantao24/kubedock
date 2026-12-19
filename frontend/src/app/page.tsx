"use client";

import React, { useEffect, useRef, useState } from "react";
import {
  CheckCircle2,
  XCircle,
  Loader2,
  Clock,
  ShieldAlert,
  Play,
  RotateCcw,
  Terminal,
  FileCode2,
  Layers,
  GitBranch,
  Package,
  Ban,
} from "lucide-react";
import {
  API_BASE,
  AppSummary,
  Artifact,
  LogRecord,
  PipelineRun,
  ReleaseRecord,
  StepState,
  StepStatus,
  Strategy,
} from "@/lib/types";

const STRATEGY_LABEL: Record<Strategy, { name: string; desc: string }> = {
  rolling: { name: "滚动发布 (Rolling)", desc: "逐批平滑替换旧 Pod" },
  blue_green: { name: "蓝绿发布 (Blue-Green)", desc: "独立新集群验证，Service 毫秒切流与回滚" },
  canary: { name: "金丝雀发布 (Canary)", desc: "10% → 50% → 100% 渐进灰度放量" },
};

function statusBadge(status: StepStatus | string) {
  switch (status) {
    case "succeeded":
      return {
        ring: "border-emerald-500/60 bg-emerald-500/10 text-emerald-300",
        dot: "bg-emerald-400",
        label: "成功",
        icon: <CheckCircle2 className="h-4 w-4 text-emerald-400" />,
      };
    case "running":
      return {
        ring: "border-sky-500/70 bg-sky-500/15 text-sky-200 shadow-lg shadow-sky-500/10",
        dot: "bg-sky-400",
        label: "运行中",
        icon: <Loader2 className="h-4 w-4 animate-spin text-sky-400" />,
      };
    case "waiting_approval":
      return {
        ring: "border-amber-400/80 bg-amber-500/15 text-amber-200 shadow-lg shadow-amber-500/10",
        dot: "bg-amber-400",
        label: "待审批",
        icon: <ShieldAlert className="h-4 w-4 text-amber-400" />,
      };
    case "failed":
    case "rejected":
      return {
        ring: "border-rose-500/70 bg-rose-500/15 text-rose-200",
        dot: "bg-rose-400",
        label: status === "rejected" ? "已拒绝" : "失败",
        icon: <XCircle className="h-4 w-4 text-rose-400" />,
      };
    case "canceled":
    case "skipped":
      return {
        ring: "border-slate-700 bg-slate-800/50 text-slate-400",
        dot: "bg-slate-500",
        label: status === "canceled" ? "已取消" : "已跳过",
        icon: <Ban className="h-4 w-4 text-slate-400" />,
      };
    default:
      return {
        ring: "border-slate-700/80 bg-slate-900/70 text-slate-300",
        dot: "bg-slate-500",
        label: "等待中",
        icon: <Clock className="h-4 w-4 text-slate-400" />,
      };
  }
}

export default function KubeDockConsole() {
  const [app, setApp] = useState<AppSummary | null>(null);
  const [runs, setRuns] = useState<PipelineRun[]>([]);
  const [activeRun, setActiveRun] = useState<PipelineRun | null>(null);
  const [selectedStep, setSelectedStep] = useState<string>("clone");
  const [logs, setLogs] = useState<LogRecord[]>([]);
  const [artifacts, setArtifacts] = useState<Artifact[]>([]);
  const [releases, setReleases] = useState<ReleaseRecord[]>([]);
  const [strategy, setStrategy] = useState<Strategy>("blue_green");
  const [branch, setBranch] = useState<string>("main");
  const [activeTab, setActiveTab] = useState<"logs" | "yaml" | "releases">("logs");
  const [loading, setLoading] = useState<boolean>(false);
  const [errorMsg, setErrorMsg] = useState<string>("");
  const logEndRef = useRef<HTMLDivElement>(null);

  const refreshMetadata = async () => {
    try {
      const [appsRes, runsRes] = await Promise.all([
        fetch(`${API_BASE}/apps`).then((r) => r.json()),
        fetch(`${API_BASE}/runs`).then((r) => r.json()),
      ]);
      const firstApp: AppSummary | undefined = appsRes.apps?.[0];
      if (firstApp) {
        setApp(firstApp);
        const prod = firstApp.environments.find((e) => e.code === "prod");
        if (prod) setStrategy(prod.strategy);
        const [artRes, relRes] = await Promise.all([
          fetch(`${API_BASE}/apps/${firstApp.code}/artifacts`).then((r) => r.json()),
          fetch(`${API_BASE}/apps/${firstApp.code}/releases`).then((r) => r.json()),
        ]);
        setArtifacts(artRes.artifacts || []);
        setReleases(relRes.releases || []);
      }
      setRuns(runsRes.runs || []);
      setErrorMsg("");
    } catch {
      setErrorMsg("无法连接 Go 后端 (:8080)，请确认已运行 `make backend` 或 `make dev`");
    }
  };

  useEffect(() => {
    refreshMetadata();
  }, []);

  // Subscribe to SSE run state updates
  useEffect(() => {
    if (!activeRun?.id) return;
    const es = new EventSource(`${API_BASE}/runs/${activeRun.id}/events/stream`);
    es.onmessage = (ev) => {
      try {
        const parsed = JSON.parse(ev.data);
        if (parsed.type === "run_update" && parsed.data) {
          const updated: PipelineRun = parsed.data;
          setActiveRun(updated);
          if (["succeeded", "failed", "canceled", "rejected"].includes(updated.status)) {
            refreshMetadata();
          }
        }
      } catch {
        // ignore parse errors
      }
    };
    return () => es.close();
  }, [activeRun?.id]);

  // Subscribe to SSE logs for selected step
  useEffect(() => {
    if (!activeRun?.id || !selectedStep) return;
    setLogs([]);
    const es = new EventSource(
      `${API_BASE}/runs/${activeRun.id}/steps/${selectedStep}/logs/stream`
    );
    es.onmessage = (ev) => {
      try {
        const parsed = JSON.parse(ev.data);
        if (parsed.type === "log" && parsed.data) {
          const rec: LogRecord = parsed.data;
          setLogs((prev) =>
            prev.some((l) => l.seq === rec.seq) ? prev : [...prev, rec]
          );
        }
      } catch {
        // ignore
      }
    };
    return () => es.close();
  }, [activeRun?.id, selectedStep]);

  useEffect(() => {
    logEndRef.current?.scrollIntoView({ behavior: "smooth" });
  }, [logs]);

  const triggerRun = async () => {
    if (!app) return;
    setLoading(true);
    try {
      const res = await fetch(`${API_BASE}/apps/${app.code}/runs`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ branch, strategy }),
      });
      const data: PipelineRun = await res.json();
      setActiveRun(data);
      setSelectedStep(data.steps?.[0]?.key || "clone");
      setActiveTab("logs");
      await refreshMetadata();
    } finally {
      setLoading(false);
    }
  };

  const handleApprove = async (stepKey: string, approved: boolean) => {
    if (!activeRun) return;
    await fetch(`${API_BASE}/runs/${activeRun.id}/steps/${stepKey}/approve`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        approved,
        comment: approved ? "Approved via KubeDock UI" : "Rejected via KubeDock UI",
      }),
    });
  };

  const handleCancel = async () => {
    if (!activeRun) return;
    await fetch(`${API_BASE}/runs/${activeRun.id}/cancel`, { method: "POST" });
  };

  const handleRollback = async (releaseId: number) => {
    setLoading(true);
    try {
      await fetch(`${API_BASE}/releases/${releaseId}/rollback`, { method: "POST" });
      await refreshMetadata();
    } finally {
      setLoading(false);
    }
  };

  // Group DAG steps into layers for visual rendering
  const layersMap = new Map<number, StepState[]>();
  (activeRun?.steps || []).forEach((s) => {
    const arr = layersMap.get(s.layer) || [];
    arr.push(s);
    layersMap.set(s.layer, arr);
  });
  const sortedLayers = Array.from(layersMap.entries()).sort((a, b) => a[0] - b[0]);

  return (
    <div className="min-h-screen bg-[#090d16] text-slate-100">
      {/* Top Header */}
      <header className="border-b border-slate-800/80 bg-[#0d1322]/90 backdrop-blur">
        <div className="mx-auto flex max-w-7xl items-center justify-between px-6 py-4">
          <div className="flex items-center gap-3">
            <div className="flex h-9 w-9 items-center justify-center rounded-lg bg-gradient-to-br from-sky-500 to-indigo-600 font-bold text-white shadow-md shadow-sky-500/20">
              KD
            </div>
            <div>
              <h1 className="text-lg font-semibold tracking-tight text-white">
                KubeDock
              </h1>
              <p className="text-xs text-slate-400">
                Kubernetes-Native CI/CD Platform · Local Mock Mode
              </p>
            </div>
          </div>
          <div className="flex items-center gap-3 text-xs text-slate-400">
            <span className="inline-flex items-center gap-1.5 rounded-full border border-emerald-500/30 bg-emerald-500/10 px-3 py-1 text-emerald-300">
              <span className="h-2 w-2 rounded-full bg-emerald-400" />
              Go DAG Engine Ready
            </span>
          </div>
        </div>
      </header>

      <main className="mx-auto max-w-7xl space-y-6 px-6 py-6">
        {errorMsg && (
          <div className="rounded-xl border border-rose-500/40 bg-rose-500/10 px-4 py-3 text-sm text-rose-200">
            {errorMsg}
          </div>
        )}

        {/* App & Trigger Control Bar */}
        {app && (
          <section className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5 shadow-xl">
            <div className="flex flex-wrap items-center justify-between gap-4">
              <div>
                <div className="flex items-center gap-2.5">
                  <h2 className="text-xl font-semibold text-white">{app.name}</h2>
                  <span className="rounded-md bg-slate-800 px-2 py-0.5 font-mono text-xs text-sky-300">
                    {app.code}
                  </span>
                  <span className="rounded-md border border-slate-700 px-2 py-0.5 text-xs text-slate-300">
                    {app.registry_type}
                  </span>
                </div>
                <p className="mt-1 flex items-center gap-3 text-xs text-slate-400">
                  <span className="inline-flex items-center gap-1">
                    <GitBranch className="h-3.5 w-3.5" /> {app.repo_url}
                  </span>
                  <span className="inline-flex items-center gap-1">
                    <Package className="h-3.5 w-3.5" /> {app.image_repository}
                  </span>
                </p>
              </div>

              <div className="flex flex-wrap items-center gap-3">
                <input
                  value={branch}
                  onChange={(e) => setBranch(e.target.value)}
                  className="w-32 rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-sm text-white focus:border-sky-500 focus:outline-none"
                  placeholder="分支名"
                />
                <select
                  value={strategy}
                  onChange={(e) => setStrategy(e.target.value as Strategy)}
                  className="rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-sm text-white focus:border-sky-500 focus:outline-none"
                >
                  {(Object.keys(STRATEGY_LABEL) as Strategy[]).map((st) => (
                    <option key={st} value={st}>
                      生产策略：{STRATEGY_LABEL[st].name}
                    </option>
                  ))}
                </select>
                <button
                  onClick={triggerRun}
                  disabled={loading}
                  className="inline-flex items-center gap-2 rounded-lg bg-sky-500 px-4 py-2 text-sm font-medium text-slate-950 transition hover:bg-sky-400 disabled:opacity-50"
                >
                  <Play className="h-4 w-4" />
                  运行 CI/CD 流水线
                </button>
              </div>
            </div>

            {/* Environment Status Cards */}
            <div className="mt-5 grid gap-3 sm:grid-cols-2">
              {app.environments.map((env) => (
                <div
                  key={env.code}
                  className="rounded-xl border border-slate-800 bg-slate-900/60 p-4"
                >
                  <div className="flex items-center justify-between">
                    <div className="flex items-center gap-2">
                      <span className="font-medium text-white">{env.name}</span>
                      <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-xs text-slate-300">
                        {env.namespace}
                      </span>
                    </div>
                    <span className="rounded-full border border-indigo-500/30 bg-indigo-500/10 px-2.5 py-0.5 text-xs text-indigo-300">
                      {STRATEGY_LABEL[env.strategy]?.name}
                      {env.strategy === "blue_green" ? ` · 当前 ${env.active_color}` : ""}
                    </span>
                  </div>
                  <div className="mt-2 font-mono text-xs text-emerald-300">
                    线上镜像：{env.current_image}
                  </div>
                  <div className="mt-1 text-xs text-slate-400">
                    集群：{env.cluster} · 副本数：{env.replicas}/{env.replicas} Ready
                  </div>
                </div>
              ))}
            </div>
          </section>
        )}

        {/* Visual DAG Pipeline Graph */}
        <section className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5 shadow-xl">
          <div className="mb-4 flex items-center justify-between">
            <div className="flex items-center gap-2">
              <Layers className="h-5 w-5 text-sky-400" />
              <h3 className="font-semibold text-white">
                可视化 DAG 流水线图
                {activeRun ? ` · Run #${activeRun.run_number} (${activeRun.branch})` : ""}
              </h3>
            </div>
            {activeRun && ["running", "waiting_approval"].includes(activeRun.status) && (
              <button
                onClick={handleCancel}
                className="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-1.5 text-xs text-rose-300 hover:bg-rose-500/20"
              >
                中止流水线
              </button>
            )}
          </div>

          {!activeRun ? (
            <div className="flex flex-col items-center justify-center rounded-xl border border-dashed border-slate-700 py-14 text-center">
              <p className="text-sm text-slate-300">
                点击右上角「运行 CI/CD 流水线」，实时观察并行 DAG 节点（单元测试 + 代码检查并行执行）、Kaniko 构建、生产审批卡点与 K8s 发布。
              </p>
            </div>
          ) : (
            <div className="overflow-x-auto pb-2">
              <div className="flex min-w-max items-center gap-5">
                {sortedLayers.map(([layerIdx, layerSteps], colIdx) => (
                  <React.Fragment key={layerIdx}>
                    <div className="flex flex-col gap-3">
                      {layerSteps.map((step) => {
                        const ui = statusBadge(step.status);
                        const isSelected = selectedStep === step.key;
                        return (
                          <div
                            key={step.key}
                            onClick={() => {
                              setSelectedStep(step.key);
                              setActiveTab("logs");
                            }}
                            className={`w-52 cursor-pointer rounded-xl border p-3.5 transition ${ui.ring} ${
                              isSelected ? "ring-2 ring-sky-400" : "hover:border-slate-500"
                            }`}
                          >
                            <div className="flex items-center justify-between gap-2">
                              <span className="text-xs font-medium uppercase tracking-wider opacity-75">
                                {step.type}
                              </span>
                              {ui.icon}
                            </div>
                            <div className="mt-1.5 text-sm font-semibold text-white">
                              {step.name}
                            </div>
                            <div className="mt-2 flex items-center justify-between text-xs opacity-80">
                              <span>{ui.label}</span>
                              {step.depends_on?.length > 0 && (
                                <span className="truncate font-mono text-[10px] opacity-70">
                                  ← {step.depends_on.join(", ")}
                                </span>
                              )}
                            </div>

                            {step.status === "waiting_approval" && (
                              <div className="mt-3 flex gap-2">
                                <button
                                  onClick={(e) => {
                                    e.stopPropagation();
                                    handleApprove(step.key, true);
                                  }}
                                  className="flex-1 rounded-md bg-emerald-500 px-2 py-1 text-xs font-semibold text-slate-950 hover:bg-emerald-400"
                                >
                                  审批通过
                                </button>
                                <button
                                  onClick={(e) => {
                                    e.stopPropagation();
                                    handleApprove(step.key, false);
                                  }}
                                  className="flex-1 rounded-md bg-rose-500/80 px-2 py-1 text-xs font-semibold text-white hover:bg-rose-500"
                                >
                                  拒绝
                                </button>
                              </div>
                            )}
                          </div>
                        );
                      })}
                    </div>
                    {colIdx < sortedLayers.length - 1 && (
                      <div className="text-slate-600 select-none">──▶</div>
                    )}
                  </React.Fragment>
                ))}
              </div>
            </div>
          )}
        </section>

        {/* Bottom Panel: Live Step Logs / K8s YAML Preview / Release History & Rollback */}
        <section className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5 shadow-xl">
          <div className="mb-4 flex items-center gap-2 border-b border-slate-800 pb-3">
            <button
              onClick={() => setActiveTab("logs")}
              className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-sm font-medium ${
                activeTab === "logs"
                  ? "bg-sky-500/15 text-sky-300"
                  : "text-slate-400 hover:text-white"
              }`}
            >
              <Terminal className="h-4 w-4" />
              实时步骤日志 {selectedStep ? `(${selectedStep})` : ""}
            </button>
            <button
              onClick={() => setActiveTab("yaml")}
              className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-sm font-medium ${
                activeTab === "yaml"
                  ? "bg-sky-500/15 text-sky-300"
                  : "text-slate-400 hover:text-white"
              }`}
            >
              <FileCode2 className="h-4 w-4" />
              自动生成的 K8s Deployment YAML
            </button>
            <button
              onClick={() => setActiveTab("releases")}
              className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-sm font-medium ${
                activeTab === "releases"
                  ? "bg-sky-500/15 text-sky-300"
                  : "text-slate-400 hover:text-white"
              }`}
            >
              <RotateCcw className="h-4 w-4" />
              历史发布与一键回滚 ({releases.length})
            </button>
          </div>

          {activeTab === "logs" && (
            <div className="h-72 overflow-y-auto rounded-xl border border-slate-800 bg-[#070b14] p-4 font-mono text-xs leading-6">
              {logs.length === 0 ? (
                <p className="text-slate-500">
                  {activeRun
                    ? "点击上方 DAG 任意节点查看该步骤的实时日志流..."
                    : "尚未触发流水线运行。"}
                </p>
              ) : (
                logs.map((l) => (
                  <div key={l.seq} className="flex gap-3">
                    <span className="select-none text-slate-600">
                      {String(l.seq).padStart(3, "0")}
                    </span>
                    <span
                      className={
                        l.level === "warn"
                          ? "text-amber-300"
                          : l.level === "error"
                          ? "text-rose-400"
                          : "text-slate-200"
                      }
                    >
                      {l.message}
                    </span>
                  </div>
                ))
              )}
              <div ref={logEndRef} />
            </div>
          )}

          {activeTab === "yaml" && (
            <pre className="h-72 overflow-auto rounded-xl border border-slate-800 bg-[#070b14] p-4 font-mono text-xs text-emerald-300">
              {activeRun?.rendered_yaml ||
                releases[0]?.rendered_yaml ||
                "触发一次部署后将在此展示自动生成的 K8s Deployment YAML"}
            </pre>
          )}

          {activeTab === "releases" && (
            <div className="space-y-2.5">
              {releases.map((rel) => (
                <div
                  key={rel.id}
                  className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-800 bg-slate-900/60 px-4 py-3 text-xs"
                >
                  <div className="space-y-1">
                    <div className="flex items-center gap-2">
                      <span className="font-mono font-semibold text-white">
                        #{rel.id}
                      </span>
                      <span className="rounded bg-slate-800 px-2 py-0.5 text-sky-300">
                        {rel.environment}
                      </span>
                      <span className="rounded bg-indigo-500/15 px-2 py-0.5 text-indigo-300">
                        {rel.strategy}
                      </span>
                      <span
                        className={`rounded px-2 py-0.5 ${
                          rel.action === "rollback"
                            ? "bg-amber-500/15 text-amber-300"
                            : "bg-emerald-500/15 text-emerald-300"
                        }`}
                      >
                        {rel.action === "rollback" ? "回滚" : "发布"}
                      </span>
                    </div>
                    <div className="font-mono text-slate-300">
                      {rel.previous_image} ──▶ {rel.image}
                    </div>
                  </div>
                  <button
                    onClick={() => handleRollback(rel.id)}
                    disabled={loading}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-1.5 text-xs font-medium text-amber-300 hover:bg-amber-500/20"
                  >
                    <RotateCcw className="h-3.5 w-3.5" />
                    一键回滚到此版本
                  </button>
                </div>
              ))}
            </div>
          )}
        </section>

        {/* Artifact & Run History Footer */}
        {runs.length > 0 && (
          <section className="grid gap-4 md:grid-cols-2">
            <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-4">
              <h4 className="mb-3 text-sm font-semibold text-white">最近流水线记录</h4>
              <div className="space-y-2">
                {runs.slice(0, 5).map((r) => (
                  <button
                    key={r.id}
                    onClick={() => {
                      setActiveRun(r);
                      setSelectedStep(r.steps?.[0]?.key || "clone");
                    }}
                    className="flex w-full items-center justify-between rounded-lg border border-slate-800 bg-slate-900/50 px-3 py-2 text-left text-xs hover:border-slate-600"
                  >
                    <span className="font-mono text-white">
                      Run #{r.run_number} · {r.branch} ({r.commit})
                    </span>
                    <span className="text-slate-300">{r.status}</span>
                  </button>
                ))}
              </div>
            </div>
            <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-4">
              <h4 className="mb-3 text-sm font-semibold text-white">
                镜像制品库 (OCI V2 模拟)
              </h4>
              <div className="space-y-2">
                {artifacts.slice(0, 5).map((a) => (
                  <div
                    key={a.id}
                    className="flex items-center justify-between rounded-lg border border-slate-800 bg-slate-900/50 px-3 py-2 font-mono text-xs"
                  >
                    <span className="text-emerald-300">{a.full_image}</span>
                    <span className="text-slate-500">{a.commit}</span>
                  </div>
                ))}
              </div>
            </div>
          </section>
        )}
      </main>
    </div>
  );
}
