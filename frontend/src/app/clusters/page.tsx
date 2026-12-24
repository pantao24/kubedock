"use client";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import {
  AlertCircle,
  ArrowRight,
  CheckCircle2,
  Cpu,
  Layers,
  Plus,
  RefreshCw,
  Server,
  ShieldCheck,
  Trash2,
  Wifi,
} from "lucide-react";
import { apiFetch } from "@/lib/api";
import {
  API_BASE,
  ClusterConfig,
  EnvironmentTemplate,
  TestResult,
} from "@/lib/types";
import { useGovernance } from "@/components/UserContext";

export default function ClustersPage() {
  const { currentUser, demoAuthEnabled, hasPermission } = useGovernance();
  const canAdd = hasPermission("cluster:add");

  const [clusters, setClusters] = useState<ClusterConfig[]>([]);
  const [envCatalog, setEnvCatalog] = useState<EnvironmentTemplate[]>([]);
  const [loading, setLoading] = useState(true);
  const [testingId, setTestingId] = useState<number | null>(null);
  const [testBanner, setTestBanner] = useState<TestResult | null>(null);
  const [errorBanner, setErrorBanner] = useState("");
  const [showForm, setShowForm] = useState(false);

  // Add cluster form
  const [cName, setCName] = useState("k8s-staging-cluster");
  const [cEnv, setCEnv] = useState("staging");
  const [cServer, setCServer] = useState("");
  const [cKubeconfig, setCKubeconfig] = useState("");
  const [saving, setSaving] = useState(false);

  const loadAll = useCallback(async () => {
    setLoading(true);
    try {
      const [cRes, eRes] = await Promise.all([
        apiFetch(`${API_BASE}/clusters`),
        apiFetch(`${API_BASE}/environments/catalog`),
      ]);
      const cData = await cRes.json().catch(() => ({}));
      const eData = await eRes.json().catch(() => ({}));
      if (!cRes.ok) {
        setErrorBanner(cData.error || "无法加载集群列表，请确认当前账号权限");
        setClusters([]);
      } else {
        setClusters(cData.clusters || []);
      }
      setEnvCatalog(eData.environments || []);
    } catch {
      setErrorBanner("请求后端失败，请确认 API 服务 (:8080) 正在运行");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    loadAll();
  }, [loadAll]);

  const handleTest = async (id: number) => {
    setTestingId(id);
    setTestBanner(null);
    setErrorBanner("");
    try {
      const res = await apiFetch(`${API_BASE}/clusters/${id}/test`, { method: "POST" });
      const data = await res.json().catch(() => ({}));
      if (res.ok) {
        setTestBanner(data);
        await loadAll();
      } else {
        setErrorBanner(data.error || "集群连通性探测失败");
      }
    } finally {
      setTestingId(null);
    }
  };

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setErrorBanner("");
    try {
      const res = await apiFetch(`${API_BASE}/clusters`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          name: cName,
          environment: cEnv,
          api_server: cServer,
          kubeconfig: cKubeconfig || (demoAuthEnabled ? "demo-kubeconfig-content" : ""),
        }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setErrorBanner(data.error || "接入集群失败，请核对 kubeconfig 格式和权限");
        return;
      }
      setShowForm(false);
      setCKubeconfig("");
      setCServer("");
      await loadAll();
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async (c: ClusterConfig) => {
    if (!window.confirm(`确认移除集群「${c.name}」吗？（不会销毁真实 K8s 节点，仅从平台解绑）`)) {
      return;
    }
    setErrorBanner("");
    const res = await apiFetch(`${API_BASE}/clusters/${c.id}`, { method: "DELETE" });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setErrorBanner(data.error || "移除集群失败");
      return;
    }
    await loadAll();
  };

  const connectedCount = clusters.filter((c) => c.status === "connected").length;
  const totalNodes = clusters.reduce((acc, c) => acc + (c.node_count || 0), 0);

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-white">K8s 集群管理</h1>
          <p className="mt-1 text-xs text-slate-400">
            统一管理多套 Kubernetes 集群接入、节点容量与调度状态、命名空间、实时工作负载、网络配置及告警事件。
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={loadAll}
            className="inline-flex items-center gap-1.5 rounded-lg border border-slate-800 bg-slate-900 px-3 py-1.5 text-xs text-slate-300 hover:border-slate-700 hover:text-white"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${loading ? "animate-spin" : ""}`} />
            刷新状态
          </button>
          {canAdd ? (
            <button
              type="button"
              onClick={() => setShowForm((v) => !v)}
              className="inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-sky-400"
            >
              <Plus className="h-3.5 w-3.5" />
              接入 K8s 集群
            </button>
          ) : (
            <button
              type="button"
              disabled
              title="需要集群接入权限"
              className="inline-flex cursor-not-allowed items-center gap-1.5 rounded-lg border border-slate-800 bg-slate-900/60 px-3.5 py-1.5 text-xs font-medium text-slate-500"
            >
              <Plus className="h-3.5 w-3.5" />
              接入 K8s 集群（未授权）
            </button>
          )}
        </div>
      </div>

      {!canAdd && currentUser && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-amber-500/30 bg-amber-500/10 px-4 py-2.5 text-xs text-amber-200">
          <span>
            进入集群可查看已授权的命名空间和可用操作。接入集群、测试连通性和管理节点分别授权。
          </span>
        </div>
      )}

      {/* KPI Row */}
      <div className="grid gap-3.5 sm:grid-cols-2 lg:grid-cols-4">
        <div className="kd-surface rounded-xl p-4">
          <div className="flex items-center justify-between text-xs font-medium text-slate-400">
            <span className="inline-flex items-center gap-1.5">
              <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" />
              已纳管集群
            </span>
            <Server className="h-3.5 w-3.5 text-slate-500" />
          </div>
          <div className="kd-num mt-2.5 flex items-baseline gap-2 font-mono">
            <span className="text-2xl font-semibold text-white">{clusters.length}</span>
            <span className="text-xs text-emerald-400">{connectedCount} 已连通</span>
          </div>
        </div>
        <div className="kd-surface rounded-xl p-4">
          <div className="flex items-center justify-between text-xs font-medium text-slate-400">
            <span className="inline-flex items-center gap-1.5">
              <span className="h-1.5 w-1.5 rounded-full bg-blue-500" />
              在线节点总数
            </span>
            <Cpu className="h-3.5 w-3.5 text-slate-500" />
          </div>
          <div className="kd-num mt-2.5 flex items-baseline gap-2 font-mono">
            <span className="text-2xl font-semibold text-white">{totalNodes}</span>
            <span className="text-xs text-slate-500">Nodes</span>
          </div>
        </div>
        <div className="kd-surface rounded-xl p-4">
          <div className="flex items-center justify-between text-xs font-medium text-slate-400">
            <span className="inline-flex items-center gap-1.5">
              <span className="h-1.5 w-1.5 rounded-full bg-indigo-500" />
              绑定标准环境
            </span>
            <Layers className="h-3.5 w-3.5 text-slate-500" />
          </div>
          <div className="kd-num mt-2.5 flex items-baseline gap-2 font-mono">
            <span className="text-2xl font-semibold text-white">{envCatalog.length}</span>
            <Link href="/infra/environments" className="font-sans text-xs text-sky-400 hover:underline">
              管理环境目录 →
            </Link>
          </div>
        </div>
        <div className="kd-surface rounded-xl p-4">
          <div className="flex items-center justify-between text-xs font-medium text-slate-400">
            <span className="inline-flex items-center gap-1.5">
              <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" />
              凭据安全策略
            </span>
            <ShieldCheck className="h-3.5 w-3.5 text-emerald-400" />
          </div>
          <div className="mt-2.5 font-mono text-xs font-semibold text-white">AES-256-GCM 静态加密</div>
          <div className="mt-1 text-[11px] text-slate-500">仅允许内嵌证书/Token，禁用 exec 插件</div>
        </div>
      </div>

      {/* Feedback Banners */}
      {errorBanner && (
        <div className="flex items-center gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-4 py-3 text-xs text-rose-300">
          <AlertCircle className="h-4 w-4 shrink-0" />
          <span>{errorBanner}</span>
        </div>
      )}
      {testBanner && (
        <div
          className={`flex items-start gap-2.5 rounded-xl border px-4 py-3 text-xs ${
            testBanner.ok
              ? "border-emerald-500/40 bg-emerald-500/10 text-emerald-300"
              : "border-amber-500/40 bg-amber-500/10 text-amber-300"
          }`}
        >
          {testBanner.ok ? (
            <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0" />
          ) : (
            <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
          )}
          <div>
            <div className="font-medium">
              {testBanner.message}（耗时 {testBanner.latency_ms}ms）
            </div>
            {testBanner.details?.length ? (
              <div className="mt-1 space-y-0.5 font-mono text-[11px] opacity-80">
                {testBanner.details.map((d, idx) => (
                  <div key={idx}>{d}</div>
                ))}
              </div>
            ) : null}
          </div>
        </div>
      )}

      {/* Add Cluster Form */}
      {canAdd && showForm && (
        <form
          onSubmit={handleCreate}
          className="grid gap-4 rounded-xl border border-sky-500/40 bg-[#0f1629] p-5 sm:grid-cols-2"
        >
          <div className="sm:col-span-2">
            <div className="text-sm font-semibold text-white">接入新的 Kubernetes 集群</div>
            <p className="mt-0.5 text-xs text-slate-400">
              粘贴内嵌证书或 Bearer Token 的 kubeconfig（HTTPS 且校验 CA 证书），系统将用 AES-256-GCM 加密存储且永不回显明文。
            </p>
          </div>
          <div>
            <label className="mb-1 block text-xs text-slate-300">集群名称（唯一标识）</label>
            <input
              required
              value={cName}
              onChange={(e) => setCName(e.target.value)}
              placeholder="例如：k8s-staging-cluster"
              className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
            />
          </div>
          <div>
            <label className="mb-1 block text-xs text-slate-300">环境用途</label>
            <select
              value={cEnv}
              onChange={(e) => setCEnv(e.target.value)}
              className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
            >
              <option value="dev">开发集群 (dev)</option>
              <option value="qa">测试集群 (qa)</option>
              <option value="staging">预发集群 (staging)</option>
              <option value="prod">生产集群 (prod)</option>
            </select>
          </div>
          <div className="sm:col-span-2">
            <label className="mb-1 block text-xs text-slate-300">
              K8s API Server 地址（可选，留空自动读取 kubeconfig 当前上下文）
            </label>
            <input
              value={cServer}
              onChange={(e) => setCServer(e.target.value)}
              placeholder="https://10.0.0.10:6443"
              className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
            />
          </div>
          <div className="sm:col-span-2">
            <label className="mb-1 block text-xs text-slate-300">Kubeconfig YAML</label>
            <textarea
              rows={5}
              value={cKubeconfig}
              onChange={(e) => setCKubeconfig(e.target.value)}
              placeholder="粘贴完整的 kubeconfig YAML（使用 certificate-authority-data + client-certificate-data/client-key-data 或 token）"
              className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
            />
          </div>
          <div className="flex justify-end gap-2 sm:col-span-2">
            <button
              type="button"
              onClick={() => setShowForm(false)}
              className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300 hover:bg-slate-800"
            >
              取消
            </button>
            <button
              type="submit"
              disabled={saving}
              className="rounded-lg bg-sky-500 px-4 py-1.5 text-xs font-medium text-white hover:bg-sky-400 disabled:opacity-50"
            >
              {saving ? "保存中..." : "保存并接入集群"}
            </button>
          </div>
        </form>
      )}

      {/* Cluster Cards */}
      <div className="grid gap-4 md:grid-cols-2">
        {clusters.map((c) => {
          const boundEnvs = envCatalog.filter((e) => e.cluster === c.name);
          const connected = c.status === "connected";
          return (
            <div
              key={c.id}
              className="kd-surface-interactive flex flex-col justify-between rounded-xl p-5"
            >
              <div>
                <div className="flex items-start justify-between gap-3">
                  <div>
                    <div className="flex items-center gap-2">
                      <span
                        className={`h-2 w-2 rounded-full ${
                          connected
                            ? "bg-emerald-400"
                            : c.status === "warning"
                            ? "bg-rose-400"
                            : "bg-amber-400"
                        }`}
                      />
                      <Link
                        href={`/clusters/${c.id}`}
                        className="text-base font-semibold text-white hover:text-sky-400"
                      >
                        {c.name}
                      </Link>
                      <span className="rounded bg-slate-800 px-2 py-0.5 font-mono text-[10px] uppercase text-slate-300">
                        {c.environment}
                      </span>
                    </div>
                    <div className="mt-1 font-mono text-xs text-slate-400">
                      {c.api_server || "未配置 API Server"}
                    </div>
                  </div>
                  <span
                    className={`shrink-0 rounded-full px-2.5 py-0.5 text-[11px] font-medium ${
                      connected
                        ? "bg-emerald-500/15 text-emerald-300"
                        : c.status === "warning"
                        ? "bg-rose-500/15 text-rose-300"
                        : "bg-amber-500/15 text-amber-300"
                    }`}
                  >
                    {connected ? "已连通" : c.status === "warning" ? "连接异常" : "待配置/未验证"}
                  </span>
                </div>

                <div className="mt-4 grid grid-cols-3 gap-2 rounded-lg border border-slate-800/80 bg-slate-900/60 p-3 text-xs">
                  <div>
                    <div className="text-[10px] text-slate-500">K8s 版本</div>
                    <div className="mt-0.5 font-mono text-slate-200">
                      {c.k8s_version || "—"}
                    </div>
                  </div>
                  <div>
                    <div className="text-[10px] text-slate-500">在线节点</div>
                    <div className="mt-0.5 font-mono text-slate-200">
                      {c.node_count > 0 ? `${c.node_count} 节点` : "—"}
                    </div>
                  </div>
                  <div>
                    <div className="text-[10px] text-slate-500">认证方式</div>
                    <div className="mt-0.5 truncate text-slate-300">{c.auth_masked}</div>
                  </div>
                </div>

                <div className="mt-3 flex flex-wrap items-center gap-1.5 text-[11px]">
                  <span className="text-slate-500">承载标准环境：</span>
                  {boundEnvs.length > 0 ? (
                    boundEnvs.map((e) => (
                      <span
                        key={e.code}
                        className="rounded border border-slate-800 bg-slate-900 px-2 py-0.5 font-mono text-slate-300"
                      >
                        {e.name} ({e.code})
                      </span>
                    ))
                  ) : (
                    <span className="text-slate-500">暂未绑定标准环境</span>
                  )}
                </div>
              </div>

              <div className="mt-5 flex items-center justify-between border-t border-slate-800 pt-3.5">
                <div className="flex items-center gap-2">
                  <Link
                    href={`/clusters/${c.id}`}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-3 py-1.5 text-xs font-medium text-white hover:bg-sky-400"
                  >
                    进入集群控制台
                    <ArrowRight className="h-3.5 w-3.5" />
                  </Link>
                  {hasPermission("cluster:test") && (
                    <button
                      type="button"
                      disabled={testingId === c.id}
                      onClick={() => handleTest(c.id)}
                      className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-slate-300 hover:border-slate-600 hover:text-white disabled:opacity-50"
                    >
                      <Wifi className="h-3.5 w-3.5" />
                      {testingId === c.id ? "探测中..." : "连通测试"}
                    </button>
                  )}
                </div>
                {hasPermission("cluster:delete") && (
                  <button aria-label="解绑集群"
                    type="button"
                    onClick={() => handleDelete(c)}
                    className="rounded-lg p-1.5 text-slate-500 hover:bg-slate-800 hover:text-rose-400"
                    title="解绑集群"
                  >
                    <Trash2 className="h-4 w-4" />
                  </button>
                )}
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}
