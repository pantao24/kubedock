"use client";

import ExecutionModeBadge from "@/components/ExecutionModeBadge";

import { apiFetch } from "@/lib/api";

import React, { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import {
  AlertCircle,
  Loader2,
  Play,
  Rocket,
  X,
} from "lucide-react";
import {
  API_BASE,
  AppSummary,
  STRATEGY_META,
  Strategy,
} from "@/lib/types";
import { useGovernance } from "@/components/UserContext";

interface Props {
  open: boolean;
  app: AppSummary;
  defaultTab?: "pipeline" | "direct";
  defaultEnvCode?: string;
  defaultImage?: string;
  recentImages?: string[];
  onClose: () => void;
  onDeployed?: () => Promise<void>;
}

export default function TriggerRunModal({
  open,
  app,
  defaultTab = "pipeline",
  defaultEnvCode,
  defaultImage,
  recentImages = [],
  onClose,
  onDeployed,
}: Props) {
  const router = useRouter();
  const { runtimeStatus, actorHeaders, refreshGovernance } = useGovernance();

  const [modeTab, setModeTab] = useState<"pipeline" | "direct">(defaultTab);

  // Pipeline trigger state
  const [branch, setBranch] = useState(app.default_branch || "main");
  const [prodStrategy, setProdStrategy] = useState<Strategy>(
    app.environments.find((e) => e.code === "prod")?.strategy || "blue_green"
  );
  const [execMode, setExecMode] = useState<"k8s_live" | "k8s_kaniko" | "mock">(
    "mock"
  );
  const [pipelineImage, setPipelineImage] = useState(defaultImage || "nginx:1.27-alpine");

  // Direct deploy state
  const [envCode, setEnvCode] = useState(
    defaultEnvCode || app.environments[0]?.code || "dev"
  );
  const [directStrategy, setDirectStrategy] = useState<Strategy>(
    app.environments[0]?.strategy || "rolling"
  );
  const [directImage, setDirectImage] = useState(defaultImage || "");

  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  const [directLogs, setDirectLogs] = useState<{ level: string; message: string }[]>([]);

  const steps = app.pipeline_steps || [];
  const needsCI = steps.some((s) => s.type === "container" || s.type === "kaniko_build");
  const canRunLive = (!needsCI || runtimeStatus?.k8s_ci_ready) && runtimeStatus?.k8s_connected;
  const canKaniko = steps.some((step) => step.type === "kaniko_build");

  useEffect(() => {
    if (!open) return;
    const lastMode = localStorage.getItem("kubedock-live-run-mode");
    setExecMode(canRunLive ? lastMode === "k8s_kaniko" && canKaniko ? "k8s_kaniko" : "k8s_live" : "mock");
  }, [open, canRunLive, canKaniko, app.code]);

  const selectLiveMode = (mode: "k8s_live" | "k8s_kaniko") => {
    localStorage.setItem("kubedock-live-run-mode", mode);
    setExecMode(mode);
  };

  useEffect(() => {
    if (!open) return;
    setModeTab(defaultTab);
    setBranch(app.default_branch || "main");
    const initialEnv = app.environments.find((env) => env.code === defaultEnvCode) || app.environments[0];
    setEnvCode(initialEnv?.code || "dev");
    setDirectStrategy(initialEnv?.strategy || "rolling");
    setDirectImage(defaultImage ?? initialEnv?.current_image ?? "");
    setPipelineImage(defaultImage || "nginx:1.27-alpine");
    setError("");
    setDirectLogs([]);
  }, [open, defaultTab, defaultEnvCode, defaultImage, app.code, app.default_branch, app.environments]);

  if (!open) return null;

  const targets = modeTab === "direct" ? [envCode] : Array.from(new Set(
    steps.filter((s) => s.type === "k8s_deploy").map((s) => s.config?.env || "dev")
  ));

  const handleRunPipeline = async () => {
    setSubmitting(true);
    setError("");
    try {
      const res = await apiFetch(`${API_BASE}/apps/${encodeURIComponent(app.code)}/runs`, {
        method: "POST",
        headers: { "Content-Type": "application/json", ...actorHeaders() },
        body: JSON.stringify({
          branch,
          strategy: prodStrategy,
          mode: execMode,
          target_image: execMode === "k8s_live" ? pipelineImage : undefined,
        }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setError(data.error || "触发流水线失败");
        await refreshGovernance();
        return;
      }
      await refreshGovernance();
      onClose();
      if (data.id) {
        router.push(`/runs/${data.id}`);
      }
    } catch {
      setError("请求中断，请先核对运行或发布记录，避免重复提交。");
    } finally {
      setSubmitting(false);
    }
  };

  const handleDirectDeploy = async () => {
    setSubmitting(true);
    setError("");
    setDirectLogs([]);
    try {
      const res = await apiFetch(
        `${API_BASE}/apps/${encodeURIComponent(app.code)}/environments/${encodeURIComponent(envCode)}/deploy-live`,
        {
          method: "POST",
          headers: { "Content-Type": "application/json", ...actorHeaders() },
          body: JSON.stringify({
            image: directImage,
            strategy: directStrategy,
          }),
        }
      );
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setError(data.error || "直接部署失败");
        await refreshGovernance();
        return;
      }
      setDirectLogs(data.logs || []);
      await refreshGovernance();
      if (onDeployed) await onDeployed();
    } catch {
      setError("请求中断，请先核对运行或发布记录，避免重复提交。");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm">
      <div className="flex max-h-[90vh] w-full max-w-xl flex-col overflow-hidden rounded-2xl border border-slate-700/80 bg-[#0d1425] shadow-2xl">
        {/* Header */}
        <div className="flex items-center justify-between border-b border-slate-800 px-6 py-4">
          <div>
            <h2 className="text-base font-semibold text-white">
              运行与发布 · {app.name}
            </h2>
            <p className="mt-0.5 font-mono text-xs text-slate-400">{app.code}</p>
          </div>
          <button
            onClick={onClose}
            className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white"
          >
            <X className="h-5 w-5" />
          </button>
        </div>

        {/* Mode Switch */}
        <div className="grid grid-cols-2 gap-2 border-b border-slate-800 bg-slate-900/50 px-6 py-3">
          <button
            type="button"
            onClick={() => {
              setModeTab("pipeline");
              setError("");
            }}
            className={`inline-flex items-center justify-center gap-2 rounded-xl py-2 text-xs font-semibold transition ${
              modeTab === "pipeline"
                ? "bg-sky-500 text-white"
                : "border border-slate-800 bg-slate-900 text-slate-300 hover:text-white"
            }`}
          >
            <Play className="h-3.5 w-3.5" />
            运行完整 CI/CD 流水线
          </button>
          <button
            type="button"
            onClick={() => {
              setModeTab("direct");
              setError("");
            }}
            className={`inline-flex items-center justify-center gap-2 rounded-xl py-2 text-xs font-semibold transition ${
              modeTab === "direct"
                ? "bg-emerald-500 text-slate-950"
                : "border border-slate-800 bg-slate-900 text-slate-300 hover:text-white"
            }`}
          >
            <Rocket className="h-3.5 w-3.5" />
            直接部署镜像到环境
          </button>
        </div>

        {/* Body */}
        <div className="flex-1 space-y-4 overflow-y-auto p-6">
          <div className="space-y-2 rounded-xl border border-slate-700 p-3 text-xs text-slate-300">
            <div className="flex items-center gap-2">
              <ExecutionModeBadge mode={modeTab === "direct" ? "k8s_live" : execMode} />
              {modeTab === "pipeline" && execMode === "mock" ? "仅演练，不修改集群及环境配置" : "将操作以下真实目标"}
            </div>
            {targets.length === 0 && <p>此流水线没有部署步骤</p>}
            {targets.map((code) => {
              const env = app.environments.find((e) => e.code === code);
              return <p className="break-all" key={code}>{code} · {env ? `集群 ${env.cluster} · 命名空间 ${env.namespace}` : "环境未配置"}</p>;
            })}
          </div>
          {error && (
            <div className="flex items-center gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-4 py-3 text-xs text-rose-200">
              <AlertCircle className="h-4 w-4 shrink-0" />
              {error}
            </div>
          )}

          {modeTab === "pipeline" ? (
            <>
              <div className="grid gap-4 sm:grid-cols-2">
                <div>
                  <label className="mb-1.5 block text-xs font-medium text-slate-300">
                    Git 构建分支
                  </label>
                  <input
                    value={branch}
                    onChange={(e) => setBranch(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white focus:border-sky-500 focus:outline-none"
                  />
                </div>
                <div>
                  <label className="mb-1.5 block text-xs font-medium text-slate-300">
                    生产环境发布策略
                  </label>
                  <select
                    value={prodStrategy}
                    onChange={(e) => setProdStrategy(e.target.value as Strategy)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white focus:border-sky-500 focus:outline-none"
                  >
                    {(Object.keys(STRATEGY_META) as Strategy[]).map((st) => (
                      <option key={st} value={st}>
                        {STRATEGY_META[st].name}
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              <div>
                <label className="mb-1.5 block text-xs font-medium text-slate-300">
                  执行引擎模式
                </label>
                <div className="grid grid-cols-1 gap-2.5 md:grid-cols-3">
                  <button
                    type="button"
                    disabled={!canRunLive || !steps.some((s) => s.type === "kaniko_build")}
                    onClick={() => selectLiveMode("k8s_kaniko")}
                    className={`rounded-xl border p-3 text-left transition disabled:opacity-40 ${execMode === "k8s_kaniko" ? "border-amber-500 bg-amber-500/10" : "border-slate-800 bg-slate-900/50"}`}
                  >
                    <div className="text-xs font-semibold text-white">真实 Kaniko · {runtimeStatus?.local_registry_host || "localhost:5001"}</div>
                    <div className="mt-1 text-[11px] text-slate-400">{app.repo_url?.includes("github.com/acme/") ? "示例仓库，构建内置 nginx 示例镜像" : "从 Git 检出源码，构建、推送并校验镜像"}</div>
                  </button>
                  <button
                    type="button"
                    disabled={!canRunLive}
                    onClick={() => selectLiveMode("k8s_live")}
                    className={`rounded-xl border p-3 text-left transition disabled:opacity-40 ${
                      execMode === "k8s_live"
                        ? "border-emerald-500 bg-emerald-500/10"
                        : "border-slate-800 bg-slate-900/50"
                    }`}
                  >
                    <div className="text-xs font-semibold text-white">
                      真实 K8s
                    </div>
                    <div className="mt-1 text-[11px] text-slate-400">
                      部署指定的已有镜像，不构建新镜像
                    </div>
                  </button>
                  <button
                    type="button"
                    onClick={() => setExecMode("mock")}
                    className={`rounded-xl border p-3 text-left transition ${
                      execMode === "mock"
                        ? "border-sky-500 bg-sky-500/10"
                        : "border-slate-800 bg-slate-900/50"
                    }`}
                  >
                    <div className="text-xs font-semibold text-white">
                      Mock 演练
                    </div>
                    <div className="mt-1 text-[11px] text-slate-400">
                      毫秒级演示完整 DAG 编排、日志与审批流
                    </div>
                  </button>
                </div>
              </div>

              {execMode === "k8s_live" && (
                <div>
                  <label className="mb-1.5 block text-xs font-medium text-slate-300">
                    部署到 K8s 的可运行镜像（默认使用轻量 nginx 验证）
                  </label>
                  <input
                    value={pipelineImage}
                    onChange={(e) => setPipelineImage(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-emerald-300 focus:border-sky-500 focus:outline-none"
                    placeholder="nginx:1.27-alpine"
                  />
                </div>
              )}
            </>
          ) : (
            <>
              <div className="grid gap-4 sm:grid-cols-2">
                <div>
                  <label className="mb-1.5 block text-xs font-medium text-slate-300">
                    目标环境
                  </label>
                  <select
                    value={envCode}
                    onChange={(e) => {
                      const next = e.target.value;
                      setEnvCode(next);
                      const found = app.environments.find((ev) => ev.code === next);
                      if (found) setDirectStrategy(found.strategy);
                    }}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                  >
                    {app.environments.map((env) => (
                      <option key={env.code} value={env.code}>
                        {env.name} ({env.namespace})
                      </option>
                    ))}
                  </select>
                </div>
                <div>
                  <label className="mb-1.5 block text-xs font-medium text-slate-300">
                    发布策略
                  </label>
                  <select
                    value={directStrategy}
                    onChange={(e) => setDirectStrategy(e.target.value as Strategy)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                  >
                    {(Object.keys(STRATEGY_META) as Strategy[]).map((st) => (
                      <option key={st} value={st}>
                        {STRATEGY_META[st].name}
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              <div>
                <label className="mb-1.5 block text-xs font-medium text-slate-300">
                  目标容器镜像（跳过重新编译，直接发布到 K8s）
                </label>
                {recentImages.length > 0 && (
                  <select aria-label="选择最近构建制品" value="" onChange={(e) => setDirectImage(e.target.value)}
                    className="mb-2 w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white">
                    <option value="" disabled>选择最近构建制品</option>
                    {recentImages.map((image) => <option key={image} value={image}>{image}</option>)}
                  </select>
                )}
                <input
                  value={directImage}
                  onChange={(e) => setDirectImage(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-emerald-300 focus:border-sky-500 focus:outline-none"
                  placeholder="nginx:1.27-alpine"
                />
              </div>

              {directLogs.length > 0 && (
                <div className="rounded-xl border border-slate-800 bg-[#070b14] p-3 font-mono text-[11px] leading-5">
                  <div className="mb-1 text-emerald-400">✓ K8s 发布完成日志：</div>
                  {directLogs.map((l, i) => (
                    <div key={i} className="text-slate-200">
                      {l.message}
                    </div>
                  ))}
                </div>
              )}
            </>
          )}
        </div>

        {/* Footer */}
        <div className="flex items-center justify-end gap-2.5 border-t border-slate-800 px-6 py-4">
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg border border-slate-700 px-4 py-2 text-xs text-slate-300 hover:bg-slate-800"
          >
            {directLogs.length > 0 ? "完成并关闭" : "取消"}
          </button>
          {modeTab === "pipeline" ? (
            <button
              type="button"
              onClick={handleRunPipeline}
              disabled={submitting}
              className="inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-5 py-2 text-xs font-semibold text-white hover:bg-sky-400 disabled:opacity-50"
            >
              {submitting ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <Play className="h-3.5 w-3.5" />
              )}
              {submitting ? "正在启动..." : "立即启动流水线"}
            </button>
          ) : (
            <button
              type="button"
              onClick={handleDirectDeploy}
              disabled={submitting || !directImage.trim()}
              className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-500 px-5 py-2 text-xs font-semibold text-slate-950 hover:bg-emerald-400 disabled:opacity-50"
            >
              {submitting ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <Rocket className="h-3.5 w-3.5" />
              )}
              {submitting ? "正在部署到 K8s..." : "确认部署到 K8s"}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}
