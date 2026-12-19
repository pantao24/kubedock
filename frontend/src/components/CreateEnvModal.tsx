"use client";

import React, { useEffect, useState } from "react";
import { AlertCircle, Plus, Server, X } from "lucide-react";
import {
  API_BASE,
  AppSummary,
  ClusterConfig,
  EnvState,
  STRATEGY_META,
  Strategy,
} from "@/lib/types";
import { useGovernance } from "@/components/UserContext";

interface Props {
  open: boolean;
  app: AppSummary;
  onClose: () => void;
  onCreated: (env: EnvState) => void;
}

const ENV_PRESETS = [
  {
    code: "qa",
    name: "测试环境",
    strategy: "rolling" as Strategy,
    replicas: 1,
    requireApprove: false,
    cpuReq: "250m",
    cpuLim: "500m",
    memReq: "256Mi",
    memLim: "512Mi",
  },
  {
    code: "staging",
    name: "预发环境",
    strategy: "blue_green" as Strategy,
    replicas: 2,
    requireApprove: true,
    cpuReq: "500m",
    cpuLim: "1000m",
    memReq: "512Mi",
    memLim: "1Gi",
  },
  {
    code: "perf",
    name: "压测环境",
    strategy: "rolling" as Strategy,
    replicas: 3,
    requireApprove: false,
    cpuReq: "1000m",
    cpuLim: "2000m",
    memReq: "1Gi",
    memLim: "2Gi",
  },
];

export default function CreateEnvModal({ open, app, onClose, onCreated }: Props) {
  const { actorHeaders, refreshGovernance } = useGovernance();
  const [clusters, setClusters] = useState<ClusterConfig[]>([]);

  const [code, setCode] = useState("staging");
  const [name, setName] = useState("预发环境");
  const [cluster, setCluster] = useState("k8s-dev-cluster");
  const [namespace, setNamespace] = useState(`staging-${app.project_code || "default"}`);
  const [strategy, setStrategy] = useState<Strategy>("blue_green");
  const [replicas, setReplicas] = useState<number>(2);
  const [requireApprove, setRequireApprove] = useState<boolean>(true);
  const [cpuRequest, setCpuRequest] = useState("500m");
  const [cpuLimit, setCpuLimit] = useState("1000m");
  const [memoryRequest, setMemoryRequest] = useState("512Mi");
  const [memoryLimit, setMemoryLimit] = useState("1Gi");
  const [port, setPort] = useState<number>(app.environments[0]?.manifest?.port || 8080);

  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!open) return;
    setError("");
    setPort(app.environments[0]?.manifest?.port || 8080);
    fetch(`${API_BASE}/clusters`)
      .then((r) => r.json())
      .then((d) => {
        const list: ClusterConfig[] = d.clusters || [];
        setClusters(list);
        if (list[0]) setCluster(list[0].name);
      })
      .catch(() => {});
  }, [open, app]);

  if (!open) return null;

  const applyPreset = (p: (typeof ENV_PRESETS)[number]) => {
    setCode(p.code);
    setName(p.name);
    setNamespace(`${p.code}-${app.project_code || "default"}`);
    setStrategy(p.strategy);
    setReplicas(p.replicas);
    setRequireApprove(p.requireApprove);
    setCpuRequest(p.cpuReq);
    setCpuLimit(p.cpuLim);
    setMemoryRequest(p.memReq);
    setMemoryLimit(p.memLim);
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    setError("");
    try {
      const res = await fetch(`${API_BASE}/apps/${encodeURIComponent(app.code)}/environments`, {
        method: "POST",
        headers: { "Content-Type": "application/json", ...actorHeaders() },
        body: JSON.stringify({
          code,
          name,
          cluster,
          namespace,
          strategy,
          replicas,
          require_approve: requireApprove,
          manifest: {
            port,
            cpu_request: cpuRequest,
            cpu_limit: cpuLimit,
            memory_request: memoryRequest,
            memory_limit: memoryLimit,
            health_path: app.environments[0]?.manifest?.health_path || "/healthz",
          },
        }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setError(data.error || "新建环境失败");
        return;
      }
      await refreshGovernance();
      onCreated(data);
      onClose();
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm">
      <form
        onSubmit={handleSubmit}
        className="flex max-h-[90vh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl border border-slate-700/80 bg-[#0d1425] shadow-2xl"
      >
        <div className="flex items-center justify-between border-b border-slate-800 px-6 py-4">
          <div className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-sky-500/20 text-sky-400">
              <Server className="h-4 w-4" />
            </div>
            <div>
              <h2 className="text-base font-semibold text-white">
                新建部署环境 · {app.name}
              </h2>
              <p className="text-xs text-slate-400">
                为应用扩展测试 / 预发 / 压测 / 沙箱等独立 K8s 环境
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white"
          >
            <X className="h-5 w-5" />
          </button>
        </div>

        <div className="flex-1 space-y-4 overflow-y-auto p-6">
          {error && (
            <div className="flex items-center gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-4 py-3 text-xs text-rose-200">
              <AlertCircle className="h-4 w-4 shrink-0" />
              {error}
            </div>
          )}

          {/* Quick Presets */}
          <div>
            <div className="mb-2 text-xs font-medium text-slate-400">常用环境一键填充</div>
            <div className="grid grid-cols-3 gap-2">
              {ENV_PRESETS.map((p) => (
                <button
                  key={p.code}
                  type="button"
                  onClick={() => applyPreset(p)}
                  className={`rounded-xl border px-3 py-2 text-left text-xs transition ${
                    code === p.code
                      ? "border-sky-500 bg-sky-500/15 text-sky-300"
                      : "border-slate-800 bg-slate-900/60 text-slate-300 hover:border-slate-700"
                  }`}
                >
                  <div className="font-semibold text-white">{p.name}</div>
                  <div className="mt-0.5 font-mono text-[11px] opacity-80">
                    {p.code} · {p.replicas} 副本
                  </div>
                </button>
              ))}
            </div>
          </div>

          <div className="grid gap-3.5 sm:grid-cols-2">
            <div>
              <label className="mb-1 block text-xs text-slate-300">环境中文名</label>
              <input
                value={name}
                onChange={(e) => setName(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                placeholder="例如：预发环境"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-slate-300">环境英文标识</label>
              <input
                value={code}
                onChange={(e) => {
                  const clean = e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, "");
                  setCode(clean);
                  if (clean) setNamespace(`${clean}-${app.project_code || "default"}`);
                }}
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-sky-300"
                placeholder="例如：staging / qa / perf"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-slate-300">绑定 K8s 集群</label>
              <select
                value={cluster}
                onChange={(e) => setCluster(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
              >
                {clusters.length > 0 ? (
                  clusters.map((c) => (
                    <option key={c.id} value={c.name}>
                      {c.name} ({c.k8s_version})
                    </option>
                  ))
                ) : (
                  <option value="k8s-dev-cluster">k8s-dev-cluster</option>
                )}
              </select>
            </div>
            <div>
              <label className="mb-1 block text-xs text-slate-300">K8s 命名空间 (Namespace)</label>
              <input
                value={namespace}
                onChange={(e) => setNamespace(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-slate-300">发布策略</label>
              <select
                value={strategy}
                onChange={(e) => setStrategy(e.target.value as Strategy)}
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
              >
                {(Object.keys(STRATEGY_META) as Strategy[]).map((st) => (
                  <option key={st} value={st}>
                    {STRATEGY_META[st].name}
                  </option>
                ))}
              </select>
            </div>
            <div className="grid grid-cols-2 gap-2.5">
              <div>
                <label className="mb-1 block text-xs text-slate-300">副本数</label>
                <input
                  type="number"
                  min={1}
                  max={50}
                  value={replicas}
                  onChange={(e) => setReplicas(Math.max(1, Number(e.target.value) || 1))}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">容器端口</label>
                <input
                  type="number"
                  min={1}
                  max={65535}
                  value={port}
                  onChange={(e) => setPort(Number(e.target.value) || 8080)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                />
              </div>
            </div>
          </div>

          <div className="grid grid-cols-4 gap-2.5">
            <div>
              <label className="mb-1 block text-[11px] text-slate-400">CPU Request</label>
              <input
                value={cpuRequest}
                onChange={(e) => setCpuRequest(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-xs text-white"
              />
            </div>
            <div>
              <label className="mb-1 block text-[11px] text-slate-400">CPU Limit</label>
              <input
                value={cpuLimit}
                onChange={(e) => setCpuLimit(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-xs text-white"
              />
            </div>
            <div>
              <label className="mb-1 block text-[11px] text-slate-400">Mem Request</label>
              <input
                value={memoryRequest}
                onChange={(e) => setMemoryRequest(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-xs text-white"
              />
            </div>
            <div>
              <label className="mb-1 block text-[11px] text-slate-400">Mem Limit</label>
              <input
                value={memoryLimit}
                onChange={(e) => setMemoryLimit(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-xs text-white"
              />
            </div>
          </div>

          <label className="inline-flex cursor-pointer items-center gap-2 text-xs text-slate-300">
            <input
              type="checkbox"
              checked={requireApprove}
              onChange={(e) => setRequireApprove(e.target.checked)}
              className="h-4 w-4 accent-sky-500"
            />
            发布到此环境需要人工审批放行
          </label>
        </div>

        <div className="flex items-center justify-end gap-2.5 border-t border-slate-800 px-6 py-4">
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg border border-slate-700 px-4 py-2 text-xs text-slate-300 hover:bg-slate-800"
          >
            取消
          </button>
          <button
            type="submit"
            disabled={submitting}
            className="inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-5 py-2 text-xs font-semibold text-slate-950 hover:bg-sky-400 disabled:opacity-50"
          >
            <Plus className="h-3.5 w-3.5" />
            {submitting ? "创建中..." : "确认新建环境"}
          </button>
        </div>
      </form>
    </div>
  );
}
