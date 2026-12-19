"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  AlertCircle,
  CheckCircle2,
  Loader2,
  RefreshCw,
  Rocket,
  Terminal,
} from "lucide-react";
import {
  API_BASE,
  AppSummary,
  STRATEGY_META,
  Strategy,
  WorkloadStatus,
} from "@/lib/types";
import { useGovernance } from "@/components/UserContext";

interface Props {
  app: AppSummary;
  onDeployed: () => Promise<void>;
}

export default function LiveK8sPanel({ app, onDeployed }: Props) {
  const { runtimeStatus, actorHeaders, refreshGovernance } = useGovernance();
  const [envCode, setEnvCode] = useState<string>(app.environments[0]?.code || "dev");
  const [image, setImage] = useState<string>("nginx:1.27-alpine");
  const [strategy, setStrategy] = useState<Strategy>("rolling");

  const [deploying, setDeploying] = useState(false);
  const [deployLogs, setDeployLogs] = useState<{ level: string; message: string }[]>([]);
  const [deployErr, setDeployErr] = useState("");
  const [workload, setWorkload] = useState<WorkloadStatus | null>(null);
  const [loadingStatus, setLoadingStatus] = useState(false);
  const [podLogs, setPodLogs] = useState<{ pod: string; text: string } | null>(null);

  const fetchWorkloadStatus = useCallback(async () => {
    setLoadingStatus(true);
    try {
      const res = await fetch(
        `${API_BASE}/apps/${encodeURIComponent(app.code)}/environments/${encodeURIComponent(envCode)}/status`
      );
      if (res.ok) {
        setWorkload(await res.json());
      }
    } finally {
      setLoadingStatus(false);
    }
  }, [app.code, envCode]);

  useEffect(() => {
    const env = app.environments.find((e) => e.code === envCode);
    if (env) setStrategy(env.strategy);
    fetchWorkloadStatus();
  }, [app.code, app.environments, envCode, fetchWorkloadStatus]);

  const handleLiveDeploy = async () => {
    setDeploying(true);
    setDeployErr("");
    setDeployLogs([]);
    try {
      const res = await fetch(
        `${API_BASE}/apps/${encodeURIComponent(app.code)}/environments/${encodeURIComponent(envCode)}/deploy-live`,
        {
          method: "POST",
          headers: { "Content-Type": "application/json", ...actorHeaders() },
          body: JSON.stringify({ image, strategy }),
        }
      );
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setDeployErr(data.error || "真实 K8s 发布失败");
        return;
      }
      setDeployLogs(data.logs || []);
      await Promise.all([onDeployed(), fetchWorkloadStatus(), refreshGovernance()]);
    } finally {
      setDeploying(false);
    }
  };

  const handleViewPodLogs = async (podName: string) => {
    const res = await fetch(
      `${API_BASE}/apps/${encodeURIComponent(app.code)}/environments/${encodeURIComponent(envCode)}/pods/${encodeURIComponent(podName)}/logs?tail=80`
    );
    const data = await res.json().catch(() => ({}));
    if (res.ok) {
      setPodLogs({ pod: podName, text: data.logs || "(容器暂无日志输出)" });
    } else {
      setPodLogs({ pod: podName, text: data.error || "读取日志失败" });
    }
  };

  return (
    <section className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5 shadow-xl">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <div className="flex flex-wrap items-center gap-2">
            <Rocket className="h-4 w-4 text-emerald-400" />
            <h3 className="text-sm font-semibold text-white">
              真实 K8s 集群直连发布与 Pod 运行态（client-go）
            </h3>
            <span
              className={`rounded-full px-2.5 py-0.5 text-[11px] font-medium ${
                runtimeStatus?.k8s_connected
                  ? "bg-emerald-500/15 text-emerald-300"
                  : "bg-slate-800 text-slate-400"
              }`}
            >
              {runtimeStatus?.k8s_connected
                ? `已连接本地 K8s (${runtimeStatus.k8s_version})`
                : "Mock 模式"}
            </span>
          </div>
          <p className="mt-1 text-xs text-slate-400">
            可直接把任意镜像通过真实 Kubernetes Deployment / Service 部署到本机 OrbStack 集群，实时查看 Pod 健康与中文诊断日志。
          </p>
        </div>
        <button
          onClick={fetchWorkloadStatus}
          disabled={loadingStatus}
          className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-slate-300 hover:border-sky-500 hover:text-white"
        >
          <RefreshCw className={`h-3.5 w-3.5 ${loadingStatus ? "animate-spin" : ""}`} />
          刷新实时 Pod 状态
        </button>
      </div>

      {/* Live Deploy Form */}
      <div className="mt-4 grid gap-3 rounded-xl border border-slate-800 bg-slate-900/60 p-4 lg:grid-cols-12">
        <div className="lg:col-span-2">
          <label className="mb-1 block text-[11px] text-slate-400">目标环境</label>
          <select
            value={envCode}
            onChange={(e) => setEnvCode(e.target.value)}
            className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-xs text-white"
          >
            {app.environments.map((e) => (
              <option key={e.code} value={e.code}>
                {e.name} ({e.namespace})
              </option>
            ))}
          </select>
        </div>
        <div className="lg:col-span-3">
          <label className="mb-1 block text-[11px] text-slate-400">发布策略</label>
          <select
            value={strategy}
            onChange={(e) => setStrategy(e.target.value as Strategy)}
            className="w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 text-xs text-white"
          >
            {(Object.keys(STRATEGY_META) as Strategy[]).map((st) => (
              <option key={st} value={st}>
                {STRATEGY_META[st].name}
              </option>
            ))}
          </select>
        </div>
        <div className="lg:col-span-4">
          <label className="mb-1 block text-[11px] text-slate-400">
            目标容器镜像（可直接填公网或本地 localhost:5001 镜像）
          </label>
          <input
            value={image}
            onChange={(e) => setImage(e.target.value)}
            className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-xs text-emerald-300"
            placeholder="nginx:1.27-alpine"
          />
        </div>
        <div className="flex items-end lg:col-span-3">
          <button
            onClick={handleLiveDeploy}
            disabled={deploying}
            className="inline-flex w-full items-center justify-center gap-1.5 rounded-lg bg-emerald-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-emerald-400 disabled:opacity-50"
          >
            {deploying ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <Rocket className="h-3.5 w-3.5" />
            )}
            {deploying ? "正在发布到 K8s..." : "一键真实部署到 K8s"}
          </button>
        </div>
      </div>

      {deployErr && (
        <div className="mt-3 flex items-center gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-200">
          <AlertCircle className="h-4 w-4 shrink-0" />
          {deployErr}
        </div>
      )}

      {deployLogs.length > 0 && (
        <div className="mt-3 rounded-xl border border-slate-800 bg-[#070b14] p-3.5 font-mono text-xs leading-5">
          <div className="mb-1.5 text-[11px] font-semibold text-sky-300">
            最近一次 client-go 实时发布输出：
          </div>
          {deployLogs.map((l, idx) => (
            <div
              key={idx}
              className={
                l.level === "warn"
                  ? "text-amber-300"
                  : l.level === "error"
                  ? "text-rose-400"
                  : "text-slate-200"
              }
            >
              {l.message}
            </div>
          ))}
        </div>
      )}

      {/* Live Pods List */}
      {workload && (
        <div className="mt-4 space-y-2.5">
          <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
            <span className="font-medium text-slate-300">
              实时集群状态（ns: <span className="font-mono text-sky-300">{workload.namespace}</span>）
              ：{workload.summary}
            </span>
            <span className="font-mono text-slate-400">
              Ready {workload.ready_replicas}/{workload.desired_replicas}
              {workload.active_color ? ` · 活跃色 ${workload.active_color}` : ""}
            </span>
          </div>

          {workload.pods && workload.pods.length > 0 ? (
            <div className="space-y-2">
              {workload.pods.map((pod) => (
                <div
                  key={pod.name}
                  className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-800 bg-slate-900/60 px-4 py-3 text-xs"
                >
                  <div className="space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      {pod.ready ? (
                        <CheckCircle2 className="h-3.5 w-3.5 text-emerald-400" />
                      ) : (
                        <AlertCircle className="h-3.5 w-3.5 text-amber-400" />
                      )}
                      <span className="font-mono font-semibold text-white">{pod.name}</span>
                      <span className="rounded bg-slate-800 px-2 py-0.5 text-[11px] text-sky-300">
                        {pod.phase}
                      </span>
                      <span className="text-[11px] text-slate-400">
                        重启 {pod.restarts} 次 · 节点 {pod.node_name || "-"}
                      </span>
                    </div>
                    <div className="font-mono text-[11px] text-emerald-300">{pod.image}</div>
                    <div className="text-[11px] text-slate-400">
                      诊断：{pod.diagnosis}
                      {pod.suggestion ? `（${pod.suggestion}）` : ""}
                    </div>
                  </div>
                  <button
                    onClick={() => handleViewPodLogs(pod.name)}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-xs text-slate-300 hover:border-sky-500 hover:text-white"
                  >
                    <Terminal className="h-3.5 w-3.5" />
                    查看实时日志
                  </button>
                </div>
              ))}
            </div>
          ) : (
            <div className="rounded-xl border border-dashed border-slate-800 py-6 text-center text-xs text-slate-500">
              当前命名空间 `{workload.namespace}` 尚未部署 `{app.code}` 的真实 Pod，点击上方「一键真实部署到 K8s」即可在你的本地 OrbStack 集群中拉起真实容器！
            </div>
          )}
        </div>
      )}

      {podLogs && (
        <div className="mt-4 rounded-xl border border-slate-800 bg-[#070b14] p-4">
          <div className="mb-2 flex items-center justify-between text-xs">
            <span className="font-mono text-sky-300">Pod 日志：{podLogs.pod}</span>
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
    </section>
  );
}
