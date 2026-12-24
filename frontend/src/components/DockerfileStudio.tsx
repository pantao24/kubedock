"use client";

import { useUnsavedChanges } from "@/lib/useUnsavedChanges";
import { useToast } from "@/components/ui/ToastProvider";

import { apiFetch, responseError } from "@/lib/api";

import React, { useEffect, useState } from "react";
import {
  Check,
  Copy,
  Download,
  FileCode2,
  Save,
  ShieldCheck,
  Sparkles,
} from "lucide-react";
import {
  API_BASE,
  AppSummary,
  DockerfileConfig,
  RenderedDockerfile,
  StackTemplateMeta,
} from "@/lib/types";

interface Props {
  onDirtyChange?: (dirty: boolean) => void;
  app: AppSummary;
  onSaved: (updated: AppSummary) => void;
}

export default function DockerfileStudio({ app, onSaved, onDirtyChange }: Props) {
  const [stacks, setStacks] = useState<StackTemplateMeta[]>([]);
  const [cfg, setCfg] = useState<DockerfileConfig>(app.dockerfile);
  const [rendered, setRendered] = useState<RenderedDockerfile | null>(null);
  const [copied, setCopied] = useState(false);
  const [saving, setSaving] = useState(false);
  const toast = useToast();
  const [saveError, setSaveError] = useState("");

  const isDirty = JSON.stringify(cfg) !== JSON.stringify(app.dockerfile);
  useUnsavedChanges(isDirty, onDirtyChange);

  useEffect(() => {
    setCfg(app.dockerfile);
  }, [app.code, app.dockerfile]);

  useEffect(() => {
    apiFetch(`${API_BASE}/templates/dockerfile`)
      .then((r) => r.json())
      .then((d) => setStacks(d.stacks || []))
      .catch(() => {});
  }, []);

  useEffect(() => {
    if (cfg.mode !== "template") return;
    const timer = setTimeout(() => {
      apiFetch(`${API_BASE}/templates/dockerfile/render`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(cfg),
      })
        .then((r) => r.json())
        .then((d) => {
          if (d.content) setRendered(d);
        })
        .catch(() => {});
    }, 120);
    return () => clearTimeout(timer);
  }, [cfg]);

  const handleSelectStack = (meta: StackTemplateMeta) => {
    setCfg({ ...meta.defaults, mode: "template" });
  };

  const handleCopy = async () => {
    if (!rendered?.content) return;
    await navigator.clipboard.writeText(rendered.content);
    setCopied(true);
    setTimeout(() => setCopied(false), 1800);
  };

  const handleDownload = () => {
    if (!rendered?.content) return;
    const blob = new Blob([rendered.content], { type: "text/plain;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `Dockerfile.${app.code}`;
    a.click();
    URL.revokeObjectURL(url);
  };

  const handleSave = async () => {
    setSaving(true);
    setSaveError("");
    try {
      const res = await apiFetch(`${API_BASE}/apps/${app.code}/dockerfile`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(cfg),
      });
      if (!res.ok) throw await responseError(res, "保存失败");
      onSaved(await res.json());
      toast("success", "已保存到应用配置，下次触发 Kaniko 构建将自动生效！");
    } catch (error) {
      const message = error instanceof Error ? error.message : "保存失败，请重试。";
      setSaveError(message);
      toast("error", message);
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-5">
      {/* Mode Switch Banner */}
      <div className="flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
        <div>
          <h3 className="flex items-center gap-2 text-base font-semibold text-white">
            <Sparkles className="h-4 w-4 text-sky-400" />
            Dockerfile 构建模式（{app.name}）
          </h3>
          <p className="mt-1 text-xs text-slate-400">
            没有手写 Dockerfile 也没关系：选一个语言栈，KubeDock 自动生成多阶段编译 + 非 root 安全镜像，也可随时导出提交回仓库。
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button
            onClick={() => setCfg((p) => ({ ...p, mode: "template" }))}
            className={`rounded-lg px-3.5 py-2 text-xs font-medium transition ${
              cfg.mode === "template"
                ? "bg-sky-500 text-white"
                : "border border-slate-700 bg-slate-900 text-slate-300 hover:text-white"
            }`}
          >
            内置模板自动生成
          </button>
          <button
            onClick={() => setCfg((p) => ({ ...p, mode: "repo" }))}
            className={`rounded-lg px-3.5 py-2 text-xs font-medium transition ${
              cfg.mode === "repo"
                ? "bg-sky-500 text-white"
                : "border border-slate-700 bg-slate-900 text-slate-300 hover:text-white"
            }`}
          >
            使用仓库已有 Dockerfile
          </button>
          <button
            onClick={handleSave}
            disabled={saving}
            className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-emerald-400 disabled:opacity-50"
          >
            <Save className="h-3.5 w-3.5" />
            {saving ? "保存中..." : "保存配置"}
          </button>
        </div>
      </div>

      {saveError && (
        <p role="alert" className="kd-tone-error kd-tinted rounded-lg border p-3 text-sm">{saveError}</p>
      )}

      {isDirty && <p role="status" className="text-xs text-amber-300">有未保存的修改</p>}

      {cfg.mode === "repo" ? (
        <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-6">
          <label className="mb-2 block text-sm font-medium text-white">
            仓库内 Dockerfile 相对路径
          </label>
          <p className="mb-3 text-xs text-slate-400">
            Kaniko 构建时将直接读取你 Git 仓库中指定路径的 Dockerfile（支持 Monorepo 子目录，如 <code className="text-sky-300">./deploy/Dockerfile</code>）。
          </p>
          <input
            value={cfg.dockerfile_path}
            onChange={(e) => setCfg((p) => ({ ...p, dockerfile_path: e.target.value }))}
            className="w-full max-w-md rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-sm text-white focus:border-sky-500 focus:outline-none"
            placeholder="./Dockerfile"
          />
        </div>
      ) : (
        <div className="grid gap-5 lg:grid-cols-12">
          {/* Left Form */}
          <div className="space-y-5 lg:col-span-5">
            <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
              <div className="mb-3 text-xs font-semibold uppercase tracking-wider text-slate-400">
                1. 选择语言与框架栈
              </div>
              <div className="grid grid-cols-2 gap-2.5">
                {stacks.map((s) => (
                  <button
                    key={s.id}
                    onClick={() => handleSelectStack(s)}
                    className={`rounded-xl border p-3 text-left transition ${
                      cfg.stack === s.id
                        ? "border-sky-500 bg-sky-500/15 shadow-md shadow-sky-500/10"
                        : "border-slate-800 bg-slate-900/60 hover:border-slate-700"
                    }`}
                  >
                    <div className="flex items-center justify-between">
                      <span className="text-xs font-semibold text-white">{s.name}</span>
                      <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-400">
                        {s.category}
                      </span>
                    </div>
                    <p className="mt-1 line-clamp-2 text-[11px] leading-4 text-slate-400">
                      {s.subtitle}
                    </p>
                  </button>
                ))}
              </div>
            </div>

            <div className="space-y-3.5 rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
              <div className="text-xs font-semibold uppercase tracking-wider text-slate-400">
                2. 微调构建与启动参数
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="mb-1 block text-xs text-slate-300">运行时版本</label>
                  <input
                    value={cfg.runtime_version}
                    onChange={(e) => setCfg((p) => ({ ...p, runtime_version: e.target.value }))}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white focus:border-sky-500 focus:outline-none"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-slate-300">暴露端口 (EXPOSE)</label>
                  <input
                    type="number"
                    value={cfg.port}
                    onChange={(e) =>
                      setCfg((p) => ({ ...p, port: Number(e.target.value) || 8080 }))
                    }
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white focus:border-sky-500 focus:outline-none"
                  />
                </div>
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">编译构建命令</label>
                <input
                  value={cfg.build_command}
                  onChange={(e) => setCfg((p) => ({ ...p, build_command: e.target.value }))}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white focus:border-sky-500 focus:outline-none"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">容器启动命令</label>
                <input
                  value={cfg.start_command}
                  onChange={(e) => setCfg((p) => ({ ...p, start_command: e.target.value }))}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white focus:border-sky-500 focus:outline-none"
                />
              </div>
            </div>
          </div>

          {/* Right Live Preview */}
          <div className="flex min-w-0 flex-col self-start rounded-2xl border border-slate-800 bg-[#0f1629] p-5 max-h-[72vh] overflow-auto lg:sticky lg:top-16 lg:col-span-7">
            <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <FileCode2 className="h-4 w-4 text-emerald-400" />
                <span className="text-sm font-semibold text-white">
                  .generated.Dockerfile 实时预览
                </span>
                {rendered && (
                  <span className="rounded-full border border-emerald-500/30 bg-emerald-500/10 px-2.5 py-0.5 text-xs text-emerald-300">
                    预计产物 {rendered.estimated_image_size}
                  </span>
                )}
              </div>
              <div className="flex items-center gap-2">
                <button
                  onClick={handleCopy}
                  className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-slate-300 hover:text-white"
                >
                  {copied ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
                  {copied ? "已复制" : "复制"}
                </button>
                <button
                  onClick={handleDownload}
                  className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-slate-300 hover:text-white"
                >
                  <Download className="h-3.5 w-3.5" />
                  导出文件
                </button>
              </div>
            </div>

            {rendered?.highlights && (
              <div className="mb-3 flex flex-wrap gap-2">
                {rendered.highlights.map((h) => (
                  <span
                    key={h}
                    className="inline-flex items-center gap-1 rounded-lg border border-sky-500/20 bg-sky-500/10 px-2.5 py-1 text-[11px] text-sky-200"
                  >
                    <ShieldCheck className="h-3 w-3 text-sky-400" />
                    {h}
                  </span>
                ))}
              </div>
            )}

            <pre className="flex-1 overflow-auto rounded-xl border border-slate-800 bg-[#070b14] p-4 font-mono text-xs leading-6 text-emerald-300">
              {rendered?.content || "正在生成最佳实践 Dockerfile..."}
            </pre>
          </div>
        </div>
      )}
    </div>
  );
}
