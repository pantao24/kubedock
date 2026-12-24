"use client";

import { useUnsavedChanges, UNSAVED_MESSAGE } from "@/lib/useUnsavedChanges";
import { useToast } from "@/components/ui/ToastProvider";

import { useGovernance } from "@/components/UserContext";
import { ClusterConfig } from "@/lib/types";
import { apiFetch, responseError } from "@/lib/api";

import React, { useEffect, useRef, useState } from "react";
import {
  ArrowRight,
  Check,
  Copy,
  FileCode2,
  GitCompare,
  Globe,
  KeyRound,
  Lock,
  Plus,
  Save,
  Server,
  Sparkles,
  Trash2,
} from "lucide-react";
import {
  API_BASE,
  AppSummary,
  EnvState,
  EnvVarSpec,
  ManifestConfig,
  SemanticChange,
  Strategy,
  YAMLPreviewResponse,
} from "@/lib/types";

interface Props {
  onDirtyChange?: (dirty: boolean) => void;
  app: AppSummary;
  onUpdated: () => Promise<void>;
}

const RESOURCE_PRESETS = [
  {
    id: "small",
    label: "小规格",
    desc: "0.25C / 256Mi → 0.5C / 512Mi",
    cpu_request: "250m",
    cpu_limit: "500m",
    memory_request: "256Mi",
    memory_limit: "512Mi",
  },
  {
    id: "medium",
    label: "中规格 (推荐)",
    desc: "0.5C / 512Mi → 1C / 1Gi",
    cpu_request: "500m",
    cpu_limit: "1000m",
    memory_request: "512Mi",
    memory_limit: "1Gi",
  },
  {
    id: "large",
    label: "大规格",
    desc: "1C / 1Gi → 2C / 2Gi",
    cpu_request: "1000m",
    cpu_limit: "2000m",
    memory_request: "1Gi",
    memory_limit: "2Gi",
  },
];

const STRATEGY_CARDS: { id: Strategy; title: string; desc: string }[] = [
  { id: "rolling", title: "滚动发布 (Rolling)", desc: "逐批替换旧 Pod，无额外资源占用" },
  { id: "blue_green", title: "蓝绿发布 (Blue-Green)", desc: "独立新版本 + 预览 Service，毫秒切流与回滚" },
  { id: "canary", title: "金丝雀灰度 (Canary)", desc: "按权重灰度放量，验证健康后再全量" },
];

export default function K8sConfigEditor({ app, onUpdated , onDirtyChange }: Props) {
  const [envCode, setEnvCode] = useState<string>(app.environments[0]?.code || "dev");
  const currentEnv: EnvState | undefined =
    app.environments.find((e) => e.code === envCode) || app.environments[0];

  const { hasPermission } = useGovernance();
  const canChangeCluster = hasPermission("cluster:namespace_create");
  const canEditApproval = hasPermission("approval_policy:manage");
  const [clusters, setClusters] = useState<ClusterConfig[]>([]);
  useEffect(() => {
    if (!canChangeCluster) return;
    const controller = new AbortController();
    apiFetch(`${API_BASE}/clusters`, {signal: controller.signal})
      .then((r) => r.json()).then((data) => setClusters(data.clusters || [])).catch(() => {});
    return () => controller.abort();
  }, [canChangeCluster]);
  const [cluster, setCluster] = useState("");
  const [namespace, setNamespace] = useState("");
  const [strategy, setStrategy] = useState<Strategy>("rolling");
  const [replicas, setReplicas] = useState<number>(2);
  const [draftApproval, setRequireApprove] = useState(true);
  const [manifest, setManifest] = useState<ManifestConfig>({
    port: 8080,
    cpu_request: "250m",
    cpu_limit: "500m",
    memory_request: "256Mi",
    memory_limit: "512Mi",
    health_path: "/healthz",
    env_vars: [],
    enable_ingress: false,
    ingress_host: "",
    ingress_tls: false,
    canary_weight: 10,
  });

  const [preview, setPreview] = useState<YAMLPreviewResponse | null>(null);
  const [viewMode, setViewMode] = useState<"diff" | "yaml">("diff");
  const [saving, setSaving] = useState(false);
  const [copied, setCopied] = useState(false);
  const toast = useToast();
  const [saveError, setSaveError] = useState("");

  useEffect(() => {
    if (!app.environments.some((e) => e.code === envCode) && app.environments[0]) {
      setEnvCode(app.environments[0].code);
    }
  }, [app.code, app.environments, envCode]);

  // A refreshed app object with the same live revision must preserve unsaved edits.
  const loadedRevision = useRef<string | null>(null);
  useEffect(() => {
    if (!currentEnv) {
      loadedRevision.current = null;
      return;
    }
    const revision = JSON.stringify([app.code, currentEnv.code, currentEnv.require_approve, currentEnv.live_yaml]);
    if (loadedRevision.current === revision) return;
    loadedRevision.current = revision;
    setCluster(currentEnv.cluster);
    setNamespace(currentEnv.namespace);
    setStrategy(currentEnv.strategy);
    setReplicas(currentEnv.replicas);
    setRequireApprove(currentEnv.require_approve);
    setManifest({
      ...currentEnv.manifest,
      env_vars: (currentEnv.manifest?.env_vars || []).map((v) => ({ ...v })),
    });
  }, [app.code, currentEnv]);

  const isDirty = !!currentEnv && (
    cluster !== currentEnv.cluster || namespace !== currentEnv.namespace || strategy !== currentEnv.strategy ||
    replicas !== currentEnv.replicas || draftApproval !== currentEnv.require_approve ||
    JSON.stringify(manifest) !== JSON.stringify({ ...currentEnv.manifest, env_vars: currentEnv.manifest?.env_vars || [] })
  );
  useUnsavedChanges(isDirty, onDirtyChange);

  // Real-time YAML & Diff preview via Go backend
  const requireApprove = canEditApproval ? draftApproval : currentEnv?.require_approve ?? true;
  const previewEnv = currentEnv?.code;
  useEffect(() => {
    if (!previewEnv) return;
    const timer = setTimeout(() => {
      apiFetch(`${API_BASE}/apps/${app.code}/environments/${previewEnv}/preview-yaml`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          cluster,
          namespace,
          strategy,
          replicas,
          require_approve: requireApprove,
          manifest,
        }),
      })
        .then((r) => r.json())
        .then((d) => {
          if (d.rendered_yaml) setPreview(d);
        })
        .catch(() => {});
    }, 150);
    return () => clearTimeout(timer);
  }, [app.code, previewEnv, cluster, namespace, strategy, replicas, requireApprove, manifest]);

  const handleAddEnvVar = () => {
    setManifest((p) => ({
      ...p,
      env_vars: [...(p.env_vars || []), { key: "", value: "", is_secret: false }],
    }));
  };

  const handleUpdateEnvVar = (idx: number, patch: Partial<EnvVarSpec>) => {
    setManifest((p) => ({
      ...p,
      env_vars: (p.env_vars || []).map((item, i) => (i === idx ? { ...item, ...patch } : item)),
    }));
  };

  const handleDeleteEnvVar = (idx: number) => {
    setManifest((p) => ({
      ...p,
      env_vars: (p.env_vars || []).filter((_, i) => i !== idx),
    }));
  };

  const handleSave = async () => {
    if (!currentEnv) return;
    setSaving(true);
    setSaveError("");
    try {
      const res = await apiFetch(
        `${API_BASE}/apps/${app.code}/environments/${currentEnv.code}/config`,
        {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            cluster,
            namespace,
            strategy,
            replicas,
            require_approve: requireApprove,
            manifest,
          }),
        }
      );
      if (!res.ok) throw await responseError(res, "保存失败");
      await onUpdated();
      toast("success", `已保存「${currentEnv.name}」部署配置！下次运行流水线发布该环境时将应用这些新配置。`);
    } catch (error) {
      const message = error instanceof Error ? error.message : "保存失败，请重试。";
      setSaveError(message);
      toast("error", message);
    } finally {
      setSaving(false);
    }
  };

  const handleCopyYAML = async () => {
    if (!preview?.rendered_yaml) return;
    await navigator.clipboard.writeText(preview.rendered_yaml);
    setCopied(true);
    setTimeout(() => setCopied(false), 1800);
  };

  if (!currentEnv) return null;

  return (
    <div className="space-y-5">
      {/* Top Environment Switcher & Save Bar */}
      <div className="flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
        <div className="flex flex-wrap items-center gap-3">
          <div className="flex items-center gap-2">
            <Server className="h-4 w-4 text-sky-400" />
            <span className="text-sm font-semibold text-white">选择配置环境：</span>
          </div>
          <div className="flex gap-2">
            {app.environments.map((e) => (
              <button
                key={e.code}
                onClick={() => {
                  if (e.code !== envCode && (!isDirty || window.confirm(UNSAVED_MESSAGE))) setEnvCode(e.code);
                }}
                className={`rounded-lg px-3.5 py-1.5 text-xs font-medium transition ${
                  currentEnv.code === e.code
                    ? "bg-sky-500 text-white"
                    : "border border-slate-700 bg-slate-900 text-slate-300 hover:text-white"
                }`}
              >
                {e.name} ({e.code})
              </button>
            ))}
          </div>
          <span className="font-mono text-xs text-slate-400">
            线上镜像：{currentEnv.current_image}
          </span>
        </div>

        <button
          onClick={handleSave}
          disabled={saving}
          className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-emerald-400 disabled:opacity-50"
        >
          <Save className="h-3.5 w-3.5" />
          {saving ? "保存中..." : `保存「${currentEnv.name}」配置`}
        </button>
      </div>

      {saveError && (
        <p role="alert" className="kd-tone-error kd-tinted rounded-lg border p-3 text-sm">{saveError}</p>
      )}

      {isDirty && <p role="status" className="mb-2 text-xs text-amber-300">有未保存的修改</p>}
      <div className="grid gap-5 lg:grid-cols-12">
        {/* Left: Plain-Chinese Structured Form */}
        <div className="space-y-5 lg:col-span-6">
          {/* Strategy */}
          <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
            <div className="mb-3 text-xs font-semibold uppercase tracking-wider text-slate-400">
              1. 发布策略
            </div>
            <div className="grid gap-2.5 sm:grid-cols-3">
              {STRATEGY_CARDS.map((card) => (
                <button
                  key={card.id}
                  onClick={() => setStrategy(card.id)}
                  className={`rounded-xl border p-3 text-left transition ${
                    strategy === card.id
                      ? "border-sky-500 bg-sky-500/15"
                      : "border-slate-800 bg-slate-900/60 hover:border-slate-700"
                  }`}
                >
                  <div className="text-xs font-semibold text-white">{card.title}</div>
                  <p className="mt-1 text-[11px] leading-4 text-slate-400">{card.desc}</p>
                </button>
              ))}
            </div>
            {strategy === "canary" && (
              <div className="mt-3 flex items-center justify-between rounded-xl border border-indigo-500/30 bg-indigo-500/10 px-4 py-2.5 text-xs">
                <span className="text-indigo-200">
                  金丝雀初始灰度流量权重：<strong>{manifest.canary_weight}%</strong>
                </span>
                <input
                  type="range"
                  min={5}
                  max={50}
                  step={5}
                  value={manifest.canary_weight}
                  onChange={(e) =>
                    setManifest((p) => ({ ...p, canary_weight: Number(e.target.value) }))
                  }
                  className="w-36 accent-sky-400"
                />
              </div>
            )}
          </div>

          {/* Workload & Health */}
          <div className="space-y-4 rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
            <div className="text-xs font-semibold uppercase tracking-wider text-slate-400">
              2. 基础副本、端口与健康检查
            </div>
            <label className="block text-xs text-slate-300">
              目标集群（需命名空间管理权限）
              <select value={cluster} disabled={!canChangeCluster} onChange={(e) => setCluster(e.target.value)}
                className="mt-1 block w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2">
                {!clusters.some((c) => c.name === cluster) && <option value={cluster}>{cluster}</option>}
                {clusters.map((c) => <option key={c.id} value={c.name}>{c.name} · {c.status === "connected" ? "已连通" : "未确认连接"}</option>)}
              </select>
            </label>
            <label className="flex flex-wrap items-center gap-2 text-xs text-slate-300">
              <input type="checkbox" className="accent-sky-500" checked={requireApprove} disabled={!canEditApproval} onChange={(e) => setRequireApprove(e.target.checked)} />
              发布前需要审批
              <span className="text-[11px] text-slate-400">{canEditApproval ? "全局强制审批策略仍然生效" : "仅审批策略管理员可更改"}</span>
            </label>
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
              <div className="sm:col-span-2">
                <label className="mb-1 block text-xs text-slate-300">
                  K8s 命名空间 <span className="text-[10px] text-slate-500">（由运维环境目录锁定）</span>
                </label>
                <input
                  value={namespace}
                  readOnly
                  title="集群与命名空间由运维在「标准环境目录」统一管控"
                  className="w-full cursor-not-allowed rounded-lg border border-slate-800 bg-slate-950/70 px-3 py-1.5 font-mono text-xs text-slate-400"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">副本数 (Replicas)</label>
                <input
                  type="number"
                  min={1}
                  max={50}
                  value={replicas}
                  onChange={(e) => setReplicas(Math.max(1, Number(e.target.value) || 1))}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 font-mono text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">容器端口</label>
                <input
                  type="number"
                  value={manifest.port}
                  onChange={(e) =>
                    setManifest((p) => ({ ...p, port: Number(e.target.value) || 8080 }))
                  }
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 font-mono text-xs text-white"
                />
              </div>
            </div>

            <div>
              <label className="mb-1 block text-xs text-slate-300">
                HTTP 健康检查路径（自动同时生成 readinessProbe 就绪探针与 livenessProbe 存活探针）
              </label>
              <input
                value={manifest.health_path}
                onChange={(e) => setManifest((p) => ({ ...p, health_path: e.target.value }))}
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 font-mono text-xs text-white"
                placeholder="/healthz"
              />
            </div>

            {/* Resource Presets */}
            <div>
              <div className="mb-2 text-xs text-slate-300">CPU / 内存资源配额（防单容器打满节点）</div>
              <div className="mb-2.5 grid grid-cols-3 gap-2">
                {RESOURCE_PRESETS.map((preset) => {
                  const active =
                    manifest.cpu_limit === preset.cpu_limit &&
                    manifest.memory_limit === preset.memory_limit;
                  return (
                    <button
                      key={preset.id}
                      onClick={() =>
                        setManifest((p) => ({
                          ...p,
                          cpu_request: preset.cpu_request,
                          cpu_limit: preset.cpu_limit,
                          memory_request: preset.memory_request,
                          memory_limit: preset.memory_limit,
                        }))
                      }
                      className={`rounded-lg border p-2 text-left transition ${
                        active
                          ? "border-sky-500 bg-sky-500/15"
                          : "border-slate-800 bg-slate-900/50 hover:border-slate-700"
                      }`}
                    >
                      <div className="text-xs font-semibold text-white">{preset.label}</div>
                      <div className="mt-0.5 text-[10px] text-slate-400">{preset.desc}</div>
                    </button>
                  );
                })}
              </div>
              <div className="grid grid-cols-4 gap-2">
                <div>
                  <label className="text-[10px] text-slate-400">CPU Request</label>
                  <input
                    value={manifest.cpu_request}
                    onChange={(e) => setManifest((p) => ({ ...p, cpu_request: e.target.value }))}
                    className="mt-0.5 w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 font-mono text-xs text-white"
                  />
                </div>
                <div>
                  <label className="text-[10px] text-slate-400">CPU Limit</label>
                  <input
                    value={manifest.cpu_limit}
                    onChange={(e) => setManifest((p) => ({ ...p, cpu_limit: e.target.value }))}
                    className="mt-0.5 w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 font-mono text-xs text-white"
                  />
                </div>
                <div>
                  <label className="text-[10px] text-slate-400">Mem Request</label>
                  <input
                    value={manifest.memory_request}
                    onChange={(e) => setManifest((p) => ({ ...p, memory_request: e.target.value }))}
                    className="mt-0.5 w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 font-mono text-xs text-white"
                  />
                </div>
                <div>
                  <label className="text-[10px] text-slate-400">Mem Limit</label>
                  <input
                    value={manifest.memory_limit}
                    onChange={(e) => setManifest((p) => ({ ...p, memory_limit: e.target.value }))}
                    className="mt-0.5 w-full rounded border border-slate-700 bg-slate-900 px-2 py-1 font-mono text-xs text-white"
                  />
                </div>
              </div>
            </div>
          </div>

          {/* Ingress & Env Vars */}
          <div className="space-y-4 rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-slate-400">
                <Globe className="h-3.5 w-3.5 text-sky-400" />
                3. 域名访问 (自动生成 Ingress)
              </div>
              <label className="inline-flex cursor-pointer items-center gap-2 text-xs text-slate-300">
                <input
                  type="checkbox"
                  checked={manifest.enable_ingress}
                  onChange={(e) =>
                    setManifest((p) => ({ ...p, enable_ingress: e.target.checked }))
                  }
                  className="h-4 w-4 accent-sky-500"
                />
                开启外部域名访问
              </label>
            </div>
            {manifest.enable_ingress && (
              <div className="flex flex-wrap items-center gap-3">
                <input
                  value={manifest.ingress_host}
                  onChange={(e) => setManifest((p) => ({ ...p, ingress_host: e.target.value }))}
                  className="flex-1 rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 font-mono text-xs text-white"
                  placeholder="例如：api.example.com"
                />
                <label className="inline-flex cursor-pointer items-center gap-1.5 text-xs text-slate-300">
                  <input
                    type="checkbox"
                    checked={manifest.ingress_tls}
                    onChange={(e) =>
                      setManifest((p) => ({ ...p, ingress_tls: e.target.checked }))
                    }
                    className="h-4 w-4 accent-sky-500"
                  />
                  启用 HTTPS (TLS)
                </label>
              </div>
            )}

            <div className="border-t border-slate-800 pt-4">
              <div className="mb-2.5 flex items-center justify-between">
                <div className="flex items-center gap-1.5 text-xs font-semibold uppercase tracking-wider text-slate-400">
                  <KeyRound className="h-3.5 w-3.5 text-amber-400" />
                  4. 环境变量与密钥（自动分流 ConfigMap / Secret）
                </div>
                <button
                  onClick={handleAddEnvVar}
                  className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1 text-xs text-sky-300 hover:border-sky-500"
                >
                  <Plus className="h-3.5 w-3.5" /> 添加变量
                </button>
              </div>
              <div className="space-y-2">
                {(manifest.env_vars || []).length === 0 ? (
                  <p className="text-xs text-slate-500">暂无环境变量，点击右上角添加。</p>
                ) : (
                  manifest.env_vars.map((ev, idx) => (
                    <div key={idx} className="flex items-center gap-2">
                      <input
                        value={ev.key}
                        onChange={(e) => handleUpdateEnvVar(idx, { key: e.target.value })}
                        placeholder="KEY"
                        className="w-36 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-xs text-white"
                      />
                      <input
                        value={ev.is_secret ? "" : ev.value}
                        disabled={ev.is_secret}
                        onChange={(e) => handleUpdateEnvVar(idx, { value: e.target.value })}
                        placeholder={
                          ev.is_secret ? "通过 secretKeyRef 引用（不落明文）" : "VALUE"
                        }
                        className="flex-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-xs text-white disabled:opacity-60"
                      />
                      <label className="inline-flex shrink-0 cursor-pointer items-center gap-1 text-[11px] text-amber-300">
                        <input
                          type="checkbox"
                          checked={ev.is_secret}
                          onChange={(e) =>
                            handleUpdateEnvVar(idx, {
                              is_secret: e.target.checked,
                              value: e.target.checked ? "" : ev.value,
                            })
                          }
                          className="accent-amber-400"
                        />
                        Secret
                      </label>
                      <button aria-label="删除环境变量"
                        onClick={() => handleDeleteEnvVar(idx)}
                        className="rounded p-1 text-slate-500 hover:bg-slate-800 hover:text-rose-400"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  ))
                )}
              </div>
            </div>
          </div>
        </div>

        {/* Right: Real-time YAML & Diff Preview */}
        <div className="flex min-w-0 flex-col self-start rounded-2xl border border-slate-800 bg-[#0f1629] p-5 max-h-[72vh] overflow-auto lg:sticky lg:top-16 lg:col-span-6">
          <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <button
                onClick={() => setViewMode("diff")}
                className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-medium ${
                  viewMode === "diff"
                    ? "bg-sky-500/15 text-sky-300"
                    : "text-slate-400 hover:text-white"
                }`}
              >
                <GitCompare className="h-3.5 w-3.5" />
                与线上 YAML Diff 对比
                {preview && (
                  <span className="ml-1 font-mono text-[11px]">
                    <span className="text-emerald-400">+{preview.diff.added}</span>{" "}
                    <span className="text-rose-400">-{preview.diff.removed}</span>
                  </span>
                )}
              </button>
              <button
                onClick={() => setViewMode("yaml")}
                className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-medium ${
                  viewMode === "yaml"
                    ? "bg-sky-500/15 text-sky-300"
                    : "text-slate-400 hover:text-white"
                }`}
              >
                <FileCode2 className="h-3.5 w-3.5" />
                完整生成 YAML
              </button>
            </div>
            <button
              onClick={handleCopyYAML}
              className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-slate-300 hover:text-white"
            >
              {copied ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
              {copied ? "已复制" : "复制 YAML"}
            </button>
          </div>

          {/* Semantic Diff Summary Card */}
          <div className="mb-3 rounded-xl border border-slate-800 bg-slate-900/50 p-3.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Sparkles className="h-3.5 w-3.5 text-sky-400" aria-hidden="true" />
                <span className="text-xs font-semibold tracking-tight text-white">
                  本次变更摘要 (Semantic Changes)
                </span>
              </div>
              {preview?.semantic_changes && preview.semantic_changes.length > 0 ? (
                <span className="rounded-full border border-sky-500/30 bg-sky-500/10 px-2 py-0.5 font-mono text-[10px] font-medium text-sky-300">
                  {preview.semantic_changes.length} 项语义变更
                </span>
              ) : (
                <span className="rounded-full border border-emerald-500/25 bg-emerald-500/10 px-2 py-0.5 text-[10px] font-medium text-emerald-300">
                  无语义差异
                </span>
              )}
            </div>

            {preview?.semantic_changes && preview.semantic_changes.length > 0 ? (
              <ul className="mt-2.5 space-y-1.5">
                {preview.semantic_changes.map((chg: SemanticChange, idx: number) => {
                  const categoryLabel: Record<string, string> = {
                    image: "镜像",
                    scaling: "副本",
                    resources: "配额",
                    env: "环境变量",
                    ingress: "Ingress",
                    strategy: "策略",
                  };
                  const sevStyle =
                    chg.severity === "high"
                      ? "border-rose-500/35 bg-rose-500/10 text-rose-300"
                      : chg.severity === "warning"
                      ? "border-amber-500/35 bg-amber-500/10 text-amber-300"
                      : "border-sky-500/30 bg-sky-500/10 text-sky-300";
                  return (
                    <li
                      key={`${chg.field}-${chg.key || idx}`}
                      className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-800/90 bg-slate-950/60 px-2.5 py-2 text-[11px]"
                    >
                      <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                        <span
                          className={`rounded border px-1.5 py-0.5 text-[10px] font-medium ${sevStyle}`}
                        >
                          {categoryLabel[chg.category] || chg.category}
                        </span>
                        <span className="font-medium text-slate-200">
                          {chg.summary}
                        </span>
                        {chg.masked && (
                          <span className="inline-flex items-center gap-1 rounded border border-amber-500/30 bg-amber-500/10 px-1.5 py-0.5 text-[10px] text-amber-300">
                            <Lock className="h-2.5 w-2.5" aria-hidden="true" />
                            已脱敏
                          </span>
                        )}
                      </div>
                      <div className="flex items-center gap-1.5 font-mono text-[11px]">
                        <span className="max-w-[140px] truncate rounded bg-rose-500/10 px-1.5 py-0.5 text-rose-300" title={chg.old_value || "(空)"}>
                          {chg.old_value || "(空)"}
                        </span>
                        <ArrowRight className="h-3 w-3 shrink-0 text-slate-500" aria-hidden="true" />
                        <span className="max-w-[160px] truncate rounded bg-emerald-500/10 px-1.5 py-0.5 text-emerald-300" title={chg.new_value || "(已删除)"}>
                          {chg.new_value || "(已删除)"}
                        </span>
                      </div>
                    </li>
                  );
                })}
              </ul>
            ) : (
              <p className="mt-2 text-[11px] text-slate-400">
                当前配置与线上运行态一致；调整副本数、资源配额、策略、Ingress 或环境变量后，将在此结构化高亮展示变更影响（敏感密钥自动脱敏）。
              </p>
            )}
          </div>

          <div className="flex-1 overflow-auto rounded-xl border border-slate-800 bg-[#070b14] p-3 font-mono text-xs leading-5">
            {viewMode === "diff" ? (
              preview?.diff.lines?.length ? (
                <div>
                  {preview.diff.added === 0 && preview.diff.removed === 0 && (
                    <div className="mb-2 rounded-lg border border-emerald-500/20 bg-emerald-500/10 px-3 py-1.5 text-[11px] text-emerald-300">
                      当前表单配置与线上运行版本完全一致，修改左侧任意表单项即可实时看到红删绿增 Diff。
                    </div>
                  )}
                  {preview.diff.lines.map((line, i) => (
                    <div
                      key={i}
                      className={`flex gap-2 whitespace-pre px-2 ${
                        line.type === "add"
                          ? "bg-emerald-500/15 text-emerald-300"
                          : line.type === "remove"
                          ? "bg-rose-500/15 text-rose-300"
                          : "text-slate-400"
                      }`}
                    >
                      <span className="w-4 select-none opacity-70">
                        {line.type === "add" ? "+" : line.type === "remove" ? "-" : " "}
                      </span>
                      <span>{line.text}</span>
                    </div>
                  ))}
                </div>
              ) : (
                <p className="p-3 text-slate-500">正在计算 YAML Diff...</p>
              )
            ) : (
              <pre className="whitespace-pre p-1 text-emerald-300">
                {preview?.rendered_yaml || "正在渲染 K8s YAML..."}
              </pre>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
