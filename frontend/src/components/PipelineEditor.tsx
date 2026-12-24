"use client";

import { useUnsavedChanges } from "@/lib/useUnsavedChanges";
import { useToast } from "@/components/ui/ToastProvider";

import { apiFetch, responseError } from "@/lib/api";

import BuildClusterSelect from "./BuildClusterSelect";
import React, { useEffect, useState } from "react";
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  Copy,
  Download,
  Layers,
  Plus,
  RotateCcw,
  Save,
  Trash2,
} from "lucide-react";
import {
  API_BASE,
  AppSummary,
  PipelineValidationResult,
  StepDef,
  StepType,
  ValidatedStep,
} from "@/lib/types";

interface Props {
  onDirtyChange?: (dirty: boolean) => void;
  app: AppSummary;
  onSaved: (updated: AppSummary) => void;
}

const STEP_TYPE_LABEL: Record<StepType, string> = {
  container: "容器任务 (测试/检查/脚本)",
  kaniko_build: "Kaniko 镜像构建推送",
  approval: "人工审批卡点",
  k8s_deploy: "K8s 环境发布",
};

const STANDARD_PRESET: StepDef[] = [
  { key: "clone", name: "拉取代码 (Git Clone)", type: "container", depends_on: [] },
  { key: "unit-test", name: "单元测试 (Unit Test)", type: "container", depends_on: ["clone"] },
  { key: "lint", name: "代码检查 (Lint)", type: "container", depends_on: ["clone"] },
  {
    key: "kaniko-build",
    name: "构建推送镜像 (Kaniko)",
    type: "kaniko_build",
    depends_on: ["unit-test", "lint"],
  },
  {
    key: "deploy-dev",
    name: "发布开发环境 (Dev)",
    type: "k8s_deploy",
    depends_on: ["kaniko-build"],
    config: { env: "dev" },
  },
  {
    key: "approve-prod",
    name: "生产环境审批",
    type: "approval",
    depends_on: ["deploy-dev"],
  },
  {
    key: "deploy-prod",
    name: "发布生产环境 (Prod)",
    type: "k8s_deploy",
    depends_on: ["approve-prod"],
    config: { env: "prod" },
  },
];

export default function PipelineEditor({ app, onSaved, onDirtyChange }: Props) {
  const [steps, setSteps] = useState<StepDef[]>(() =>
    (app.pipeline_steps || []).map((s) => ({
      ...s,
      depends_on: [...(s.depends_on || [])],
      config: s.config ? { ...s.config } : undefined,
    }))
  );
  const [clusterId, setClusterId] = useState(app.build_cluster_id ?? 0);
  const [yamlDraft, setYamlDraft] = useState<string | null>(null);
  const [yamlError, setYamlError] = useState("");
  const [parsing, setParsing] = useState(false);

  useEffect(() => {
    setClusterId(app.build_cluster_id ?? 0);
    setYamlDraft(null);
    setYamlError("");
  }, [app.code, app.build_cluster_id]);

  async function importYaml() {
    setParsing(true);
    setYamlError("");
    try {
      const response = await apiFetch(`${API_BASE}/pipelines/parse-yaml`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ yaml: yamlDraft }),
      });
      const result: { valid?: boolean; error?: string; errors?: string[]; steps?: StepDef[]; build_cluster_id?: number } =
        await response.json().catch(() => ({}));
      if (!response.ok || result.valid === false || !Array.isArray(result.steps)) {
        throw new Error(result.error || result.errors?.join("；") || `YAML 流水线无效（HTTP ${response.status}）`);
      }
      setClusterId(result.build_cluster_id ?? 0);
      setValidation(null);
      setSteps(result.steps.map(({ key, name, type, depends_on, config }) => ({
        key, name, type, depends_on: depends_on ?? [], config,
      })));
      setYamlDraft(null);
    } catch (err) {
      setYamlError(err instanceof Error ? err.message : "无法解析 YAML");
    } finally {
      setParsing(false);
    }
  }

  const [validation, setValidation] = useState<PipelineValidationResult | null>(null);
  const [saving, setSaving] = useState(false);
  const [copied, setCopied] = useState(false);
  const toast = useToast();
  const [saveError, setSaveError] = useState("");

  const isDirty = clusterId !== (app.build_cluster_id ?? 0) || JSON.stringify(steps) !== JSON.stringify((app.pipeline_steps || []).map((step) => ({ ...step, depends_on: step.depends_on || [] })));
  useUnsavedChanges(isDirty, onDirtyChange);

  useEffect(() => {
    setSteps(
      (app.pipeline_steps || []).map((s) => ({
        ...s,
        depends_on: [...(s.depends_on || [])],
        config: s.config ? { ...s.config } : undefined,
      }))
    );
  }, [app.code, app.pipeline_steps]);

  // Live DAG validation (cycle detection + topological layering + .pipeline.yaml sync)
  useEffect(() => {
    const controller = new AbortController();
    const timer = setTimeout(() => {
      apiFetch(`${API_BASE}/pipelines/validate`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ app_code: app.code, steps }),
        signal: controller.signal,
      })
        .then((r) => r.json())
        .then((d: PipelineValidationResult) => setValidation(d))
        .catch(() => {});
    }, 120);
    return () => { clearTimeout(timer); controller.abort(); };
  }, [app.code, steps]);

  const handleAddStep = () => {
    const idx = steps.length + 1;
    const lastKey = steps[steps.length - 1]?.key;
    setSteps((prev) => [
      ...prev,
      {
        key: `step-${idx}`,
        name: `自定义步骤 #${idx}`,
        type: "container",
        depends_on: lastKey ? [lastKey] : [],
      },
    ]);
  };

  const handleUpdateStep = (idx: number, patch: Partial<StepDef>) => {
    setSteps((prev) =>
      prev.map((s, i) => {
        if (i !== idx) return s;
        const next = { ...s, ...patch };
        if (patch.type === "k8s_deploy" && !next.config?.env) {
          next.config = { ...(next.config || {}), env: "dev" };
        }
        return next;
      })
    );
  };

  const handleToggleDep = (idx: number, depKey: string) => {
    setSteps((prev) =>
      prev.map((s, i) => {
        if (i !== idx) return s;
        const exists = s.depends_on.includes(depKey);
        return {
          ...s,
          depends_on: exists
            ? s.depends_on.filter((d) => d !== depKey)
            : [...s.depends_on, depKey],
        };
      })
    );
  };

  const handleRemoveStep = (idx: number) => {
    const targetKey = steps[idx]?.key;
    setSteps((prev) =>
      prev
        .filter((_, i) => i !== idx)
        .map((s) => ({
          ...s,
          depends_on: s.depends_on.filter((d) => d !== targetKey),
        }))
    );
  };

  const handleSave = async () => {
    if (!validation?.valid) return;
    setSaving(true);
    setSaveError("");
    try {
      const res = await apiFetch(`${API_BASE}/apps/${app.code}/pipeline`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ steps, build_cluster_id: clusterId }),
      });
      if (!res.ok) throw await responseError(res, "保存失败");
      onSaved(await res.json());
      toast("success", "流水线已保存，可通过「运行流水线」启动。");
    } catch (error) {
      const message = error instanceof Error ? error.message : "保存失败，请重试。";
      setSaveError(message);
      toast("error", message);
    } finally {
      setSaving(false);
    }
  };

  const pipelineYaml = validation?.pipeline_yaml?.replace(/^build_cluster_id:.*\n/m, "")
    .replace(/^version: v1\n/, clusterId ? `version: v1\nbuild_cluster_id: ${clusterId}\n` : "version: v1\n");

  const handleCopyYAML = async () => {
    if (!pipelineYaml) return;
    await navigator.clipboard.writeText(pipelineYaml);
    setCopied(true);
    setTimeout(() => setCopied(false), 1800);
  };

  const handleDownloadYAML = () => {
    if (!pipelineYaml) return;
    const blob = new Blob([pipelineYaml], { type: "text/yaml;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = ".pipeline.yaml";
    a.click();
    URL.revokeObjectURL(url);
  };

  // Group validated steps by layer for live topology preview
  const layersMap = new Map<number, ValidatedStep[]>();
  (validation?.steps || []).forEach((s) => {
    const arr = layersMap.get(s.layer) || [];
    arr.push(s);
    layersMap.set(s.layer, arr);
  });
  const sortedLayers = Array.from(layersMap.entries()).sort((a, b) => a[0] - b[0]);

  return (
    <div className="space-y-5">
      {/* Top Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
        <div className="flex flex-wrap items-center gap-3">
          <h3 className="flex items-center gap-2 text-base font-semibold text-white">
            <Layers className="h-4 w-4 text-sky-400" />
            可视化 DAG 流水线编排（{app.name}）
          </h3>
          {validation && (
            <span
              className={`inline-flex items-center gap-1.5 rounded-full border px-3 py-1 text-xs ${
                validation.valid
                  ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-300"
                  : "border-rose-500/40 bg-rose-500/10 text-rose-300"
              }`}
            >
              {validation.valid ? (
                <>
                  <CheckCircle2 className="h-3.5 w-3.5" />
                  DAG 校验通过 · 无环 · 共 {sortedLayers.length} 层并行编排
                </>
              ) : (
                <>
                  <AlertTriangle className="h-3.5 w-3.5" />
                  校验失败：{validation.error}
                </>
              )}
            </span>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            onClick={() => setSteps(STANDARD_PRESET.map((s) => ({ ...s, depends_on: [...s.depends_on], config: s.config ? { ...s.config } : undefined })))}
            className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-slate-300 hover:text-white"
          >
            <RotateCcw className="h-3.5 w-3.5" />
            重置标准模板
          </button>
          <button
            onClick={handleAddStep}
            className="inline-flex items-center gap-1.5 rounded-lg border border-sky-500/40 bg-sky-500/10 px-3 py-2 text-xs font-medium text-sky-300 hover:bg-sky-500/20"
          >
            <Plus className="h-3.5 w-3.5" />
            添加步骤
          </button>
          <button
            onClick={handleSave}
            disabled={saving || !validation?.valid}
            className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-emerald-400 disabled:opacity-40"
          >
            <Save className="h-3.5 w-3.5" />
            {saving ? "保存中..." : "保存流水线"}
          </button>
        </div>
      </div>

      {saveError && (
        <p role="alert" className="kd-tone-error kd-tinted rounded-lg border p-3 text-sm">{saveError}</p>
      )}

      {/* Live DAG Topology Preview */}
      <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
        <div className="mb-3 flex items-center justify-between">
          <span className="text-xs font-semibold uppercase tracking-wider text-slate-400">
            实时 DAG 拓扑分层预览（勾选下方步骤的「前置依赖」即可动态重组并行流）
          </span>
          <span className="text-[11px] text-slate-500">同列节点将自动并发执行</span>
        </div>

        {!validation?.valid ? (
          <div className="flex items-center gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-4 py-5 text-xs text-rose-200">
            <AlertTriangle className="h-4 w-4 shrink-0" />
            当前编排存在错误（{validation?.error}），请调整下方步骤的依赖关系消除循环或重复 Key。
          </div>
        ) : (
          <div className="overflow-x-auto pb-1">
            <div className="flex min-w-max items-center gap-4">
              {sortedLayers.map(([layerIdx, layerSteps], colIdx) => (
                <React.Fragment key={layerIdx}>
                  <div className="flex flex-col gap-2.5">
                    {layerSteps.map((s) => (
                      <div
                        key={s.key}
                        className="w-48 rounded-xl border border-slate-700 bg-slate-900/80 p-3"
                      >
                        <div className="flex items-center justify-between text-[10px] uppercase tracking-wider text-sky-400">
                          <span>{s.type}</span>
                          <span className="text-slate-500">L{layerIdx}</span>
                        </div>
                        <div className="mt-1 text-xs font-semibold text-white">{s.name}</div>
                        <div className="mt-1 font-mono text-[10px] text-slate-400">
                          key: {s.key}
                          {s.config?.env ? ` · env=${s.config.env}` : ""}
                        </div>
                      </div>
                    ))}
                  </div>
                  {colIdx < sortedLayers.length - 1 && (
                    <div className="select-none text-slate-600">──▶</div>
                  )}
                </React.Fragment>
              ))}
            </div>
          </div>
        )}
      </div>

      <BuildClusterSelect value={clusterId} onChange={setClusterId} />

      {/* Bottom Split: Step Cards Form + .pipeline.yaml Sync */}
      {isDirty && <p role="status" className="mb-2 text-xs text-amber-300">有未保存的修改</p>}
      <div className="grid gap-5 lg:grid-cols-12">
        {/* Step Cards */}
        <div className="space-y-3 lg:col-span-7">
          {steps.map((step, idx) => (
            <div
              key={idx}
              className="rounded-2xl border border-slate-800 bg-[#0f1629] p-4 transition hover:border-slate-700"
            >
              <div className="grid gap-3 sm:grid-cols-12">
                <div className="sm:col-span-3">
                  <label className="mb-1 block text-[11px] text-slate-400">步骤 Key</label>
                  <input
                    value={step.key}
                    onChange={(e) =>
                      handleUpdateStep(idx, {
                        key: e.target.value.toLowerCase().replace(/[^a-z0-9-_]/g, ""),
                      })
                    }
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-xs text-sky-300"
                  />
                </div>
                <div className="sm:col-span-4">
                  <label className="mb-1 block text-[11px] text-slate-400">显示名称</label>
                  <input
                    value={step.name}
                    onChange={(e) => handleUpdateStep(idx, { name: e.target.value })}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-white"
                  />
                </div>
                <div className="sm:col-span-4">
                  <label className="mb-1 block text-[11px] text-slate-400">步骤类型</label>
                  <select
                    value={step.type}
                    onChange={(e) =>
                      handleUpdateStep(idx, { type: e.target.value as StepType })
                    }
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-white"
                  >
                    {(Object.keys(STEP_TYPE_LABEL) as StepType[]).map((t) => (
                      <option key={t} value={t}>
                        {STEP_TYPE_LABEL[t]}
                      </option>
                    ))}
                  </select>
                </div>
                <div className="flex items-end justify-end sm:col-span-1">
                  <button aria-label="删除步骤"
                    onClick={() => handleRemoveStep(idx)}
                    disabled={steps.length <= 1}
                    className="rounded-lg p-1.5 text-slate-500 hover:bg-slate-800 hover:text-rose-400 disabled:opacity-30"
                    title="删除步骤"
                  >
                    <Trash2 className="h-4 w-4" />
                  </button>
                </div>
              </div>

              {step.type === "k8s_deploy" && (
                <div className="mt-3 flex items-center gap-3 text-xs">
                  <span className="text-slate-400">发布目标环境：</span>
                  <select
                    value={step.config?.env || "dev"}
                    onChange={(e) =>
                      handleUpdateStep(idx, {
                        config: { ...(step.config || {}), env: e.target.value },
                      })
                    }
                    className="rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1 text-xs text-white"
                  >
                    {app.environments.map((env) => (
                      <option key={env.code} value={env.code}>
                        {env.name} ({env.code})
                      </option>
                    ))}
                  </select>
                </div>
              )}

              {/* Depends On toggles */}
              <div className="mt-3 border-t border-slate-800/80 pt-2.5">
                <div className="mb-1.5 text-[11px] text-slate-400">
                  前置依赖（depends_on，点击切换；不选表示作为起始节点）：
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {steps
                    .filter((other) => other.key && other.key !== step.key)
                    .map((other) => {
                      const active = step.depends_on.includes(other.key);
                      return (
                        <button
                          key={other.key}
                          onClick={() => handleToggleDep(idx, other.key)}
                          className={`rounded-md border px-2 py-0.5 font-mono text-[11px] transition ${
                            active
                              ? "border-sky-500 bg-sky-500/20 text-sky-200"
                              : "border-slate-800 bg-slate-900 text-slate-400 hover:border-slate-600"
                          }`}
                        >
                          {active ? "✓ " : "+ "}
                          {other.key}
                        </button>
                      );
                    })}
                </div>
              </div>
            </div>
          ))}
        </div>

        {/* .pipeline.yaml Sync Viewer */}
        <div className="flex min-w-0 flex-col self-start rounded-2xl border border-slate-800 bg-[#0f1629] p-5 max-h-[72vh] overflow-auto lg:sticky lg:top-16 lg:col-span-5">
          <div className="mb-3 flex items-center justify-between">
            <div>
              <h4 className="text-sm font-semibold text-white">.pipeline.yaml 同步视图</h4>
              <p className="text-[11px] text-slate-400">
                可一键导出提交到代码仓库根目录实现 GitOps 声明式流水线
              </p>
            </div>
            <div className="flex items-center gap-1.5">
              <button
                onClick={handleCopyYAML}
                className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-slate-300 hover:text-white"
              >
                {copied ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
                {copied ? "已复制" : "复制"}
              </button>
              <button
                onClick={handleDownloadYAML}
                className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-slate-300 hover:text-white"
              >
                <Download className="h-3.5 w-3.5" />
                下载
              </button>
            </div>
          </div>
          <button type="button" disabled={parsing} className="mb-2 self-start text-xs text-sky-300" onClick={() => {
            setYamlError("");
            setYamlDraft(yamlDraft === null ? pipelineYaml ?? "" : null);
          }}>{yamlDraft === null ? "编辑 / 从 YAML 导入" : "返回同步预览"}</button>
          {yamlDraft !== null ? (
            <div className="space-y-2">
              <textarea aria-label=".pipeline.yaml" rows={15} disabled={parsing} value={yamlDraft}
                onChange={(event) => setYamlDraft(event.target.value)}
                className="w-full rounded-xl border border-slate-800 bg-[#070b14] p-4 font-mono text-xs text-sky-300" />
              {yamlError && <p role="alert" className="text-xs text-rose-400">{yamlError}</p>}
              <button type="button" disabled={parsing || !yamlDraft.trim()} onClick={importYaml}
                className="rounded-lg bg-sky-600 px-3 py-2 text-xs text-white disabled:opacity-50">
                解析并同步到表单
              </button>
            </div>
          ) : <pre className="flex-1 overflow-auto rounded-xl border border-slate-800 bg-[#070b14] p-4 font-mono text-xs leading-6 text-sky-300">
            {pipelineYaml || "# 正在生成 .pipeline.yaml..."}
          </pre>}
        </div>
      </div>
    </div>
  );
}
