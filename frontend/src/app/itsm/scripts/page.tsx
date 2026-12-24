"use client";

import React, { useEffect, useMemo, useState } from "react";
import {
  CheckCircle2,
  Clock,
  Container,
  FileCode2,
  History,
  Play,
  Plus,
  RefreshCw,
  Search,
  SlidersHorizontal,
  Terminal,
  Trash2,
  XCircle,
} from "lucide-react";
import Modal from "@/components/ui/Modal";
import LogViewer from "@/components/ui/LogViewer";
import { useToast } from "@/components/ui/ToastProvider";
import { useGovernance } from "@/components/UserContext";
import {
  Heading,
  LoadState,
  fieldClass,
  primaryClass,
  secondaryClass,
  useWorkspaceData,
  useWorkspaceRequest,
} from "@/components/WorkspaceData";
import DynamicFormRenderer from "@/components/itsm/DynamicFormRenderer";
import {
  FORM_FIELD_TYPES,
  FormField,
  OpsScript,
  ScriptExecResult,
  buildInitialFormValues,
  formatDateTime,
  validateDynamicForm,
} from "@/lib/itsmWorkflow";

const IMAGE_PRESETS: Record<"shell" | "python", string[]> = {
  shell: ["alpine:3.21", "bitnami/kubectl:1.31", "curlimages/curl:8.11.1"],
  python: ["python:3.12-alpine", "python:3.12-slim"],
};

const LANG_META: Record<string, { label: string; cls: string }> = {
  shell: { label: "Shell", cls: "border-emerald-500/35 bg-emerald-500/10 text-emerald-300" },
  python: { label: "Python", cls: "border-sky-500/35 bg-sky-500/10 text-sky-300" },
};

export default function OpsScriptsPage() {
  const { hasPermission, currentUser } = useGovernance();
  const canManage =
    currentUser?.role === "platform_admin" || hasPermission("approval_policy:manage");
  const send = useWorkspaceRequest();
  const toast = useToast();

  const scriptsState = useWorkspaceData<{ scripts: OpsScript[] }>("itsm/scripts");
  const scripts = useMemo(() => scriptsState.data?.scripts || [], [scriptsState.data]);

  const [search, setSearch] = useState("");
  const [selectedCode, setSelectedCode] = useState("");

  // Create / Publish New Version Modal
  const [editorOpen, setEditorOpen] = useState(false);
  const [editorMode, setEditorMode] = useState<"create" | "version">("create");
  const [fCode, setFCode] = useState("");
  const [fName, setFName] = useState("");
  const [fLang, setFLang] = useState<"shell" | "python">("shell");
  const [fImage, setFImage] = useState("alpine:3.21");
  const [fTimeout, setFTimeout] = useState(120);
  const [fDesc, setFDesc] = useState("");
  const [fContent, setFContent] = useState("");
  const [fParams, setFParams] = useState<FormField[]>([]);
  const [fBusy, setFBusy] = useState(false);
  const [fError, setFError] = useState("");

  // Version History Modal
  const [versionsOpen, setVersionsOpen] = useState(false);
  const [versions, setVersions] = useState<OpsScript[]>([]);
  const [versionsLoading, setVersionsLoading] = useState(false);

  // Dry-Run Modal
  const [dryRunOpen, setDryRunOpen] = useState(false);
  const [dryParams, setDryParams] = useState<Record<string, unknown>>({});
  const [dryErrors, setDryErrors] = useState<Record<string, string>>({});
  const [dryBusy, setDryBusy] = useState(false);
  const [dryResult, setDryResult] = useState<ScriptExecResult | null>(null);
  const [dryApiError, setDryApiError] = useState("");

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return scripts;
    return scripts.filter(
      (s) =>
        s.name.toLowerCase().includes(q) ||
        s.code.toLowerCase().includes(q) ||
        s.language.toLowerCase().includes(q) ||
        s.description.toLowerCase().includes(q),
    );
  }, [scripts, search]);

  useEffect(() => {
    if (scripts.length > 0 && !selectedCode) {
      setSelectedCode(scripts[0].code);
    }
  }, [scripts, selectedCode]);

  const activeScript = useMemo(
    () => scripts.find((s) => s.code === selectedCode) || scripts[0] || null,
    [scripts, selectedCode],
  );

  const openCreateModal = () => {
    setEditorMode("create");
    setFCode("");
    setFName("");
    setFLang("shell");
    setFImage("alpine:3.21");
    setFTimeout(120);
    setFDesc("");
    setFContent(
      '#!/bin/sh\nset -eu\necho "[ops-script] env=${OPS_PARAM_ENV:-prod}"\necho \'{"status":"ok"}\'\n',
    );
    setFParams([{ key: "env", label: "目标环境", type: "env_select", required: true, default: "prod" }]);
    setFError("");
    setEditorOpen(true);
  };

  const openNewVersionModal = (sc: OpsScript) => {
    setEditorMode("version");
    setFCode(sc.code);
    setFName(sc.name);
    setFLang(sc.language === "python" ? "python" : "shell");
    setFImage(sc.image);
    setFTimeout(sc.timeout_sec);
    setFDesc(sc.description);
    setFContent(sc.content);
    setFParams(structuredClone(sc.params_schema || []));
    setFError("");
    setEditorOpen(true);
  };

  const handlePublishScript = async (e: React.FormEvent) => {
    e.preventDefault();
    setFBusy(true);
    setFError("");
    try {
      const saved = await send<OpsScript>("itsm/scripts", "POST", {
        code: fCode.trim(),
        name: fName.trim(),
        language: fLang,
        image: fImage.trim(),
        timeout_sec: Number(fTimeout) || 120,
        description: fDesc.trim(),
        content: fContent,
        params_schema: fParams,
      });
      toast("success", `已发布运维脚本「${saved.name}」v${saved.version}`);
      setSelectedCode(saved.code);
      setEditorOpen(false);
      scriptsState.reload();
    } catch (err) {
      setFError((err as Error).message);
    } finally {
      setFBusy(false);
    }
  };

  const openVersions = async (sc: OpsScript) => {
    setVersionsOpen(true);
    setVersionsLoading(true);
    try {
      const res = await send<{ versions: OpsScript[] }>(
        `itsm/scripts/${encodeURIComponent(sc.code)}/versions`,
      );
      setVersions(res.versions || []);
    } catch (err) {
      toast("error", (err as Error).message);
    } finally {
      setVersionsLoading(false);
    }
  };

  const openDryRun = (sc: OpsScript) => {
    setDryParams(buildInitialFormValues(sc.params_schema));
    setDryErrors({});
    setDryResult(null);
    setDryApiError("");
    setDryRunOpen(true);
  };

  const handleDryRun = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeScript) return;
    const { valid, errors } = validateDynamicForm(activeScript.params_schema, dryParams);
    setDryErrors(errors);
    if (!valid) return;

    setDryBusy(true);
    setDryApiError("");
    try {
      const stringParams: Record<string, string> = {};
      for (const [k, v] of Object.entries(dryParams)) {
        if (v !== undefined && v !== null && String(v) !== "") {
          stringParams[k] = String(v);
        }
      }
      const res = await send<ScriptExecResult>(
        `itsm/scripts/${encodeURIComponent(activeScript.code)}/dry-run`,
        "POST",
        {
          version: activeScript.version,
          params: stringParams,
        },
      );
      setDryResult(res);
      toast(
        res.exit_code === 0 ? "success" : "warning",
        `干跑完成（exit=${res.exit_code} · ${res.duration_ms}ms）`,
      );
    } catch (err) {
      setDryApiError((err as Error).message);
    } finally {
      setDryBusy(false);
    }
  };

  return (
    <div className="space-y-5">
      <Heading
        title="自动化运维脚本库"
        subtitle="版本化托管 Shell / Python 运维脚本，通过无特权隔离 K8s Job 容器沙箱执行，入参自动脱敏并注入 OPS_PARAM_* 环境变量。"
      >
        <div className="flex flex-wrap items-center gap-2">
          <button type="button" onClick={scriptsState.reload} className={secondaryClass}>
            <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
            刷新
          </button>
          {canManage && (
            <button type="button" onClick={openCreateModal} className={primaryClass}>
              <Plus className="h-3.5 w-3.5" aria-hidden="true" />
              新建脚本
            </button>
          )}
        </div>
      </Heading>

      <LoadState error={scriptsState.error} loaded={!!scriptsState.data} />

      <div className="grid gap-4 lg:grid-cols-[320px_minmax(0,1fr)]">
        {/* Left Script Catalog */}
        <aside className="kd-surface flex flex-col rounded-xl p-3">
          <div className="relative mb-3">
            <Search
              className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-500"
              aria-hidden="true"
            />
            <input
              aria-label="搜索运维脚本"
              placeholder="搜脚本名称、编码或语言…"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              className="h-8 w-full rounded-lg border border-slate-800 bg-slate-900 pr-2.5 pl-8 text-xs text-white placeholder:text-slate-500 outline-none focus:border-sky-500"
            />
          </div>

          <div className="space-y-2">
            {filtered.map((sc) => {
              const selected = activeScript?.code === sc.code;
              const lang = LANG_META[sc.language] || {
                label: sc.language,
                cls: "border-slate-700 bg-slate-800 text-slate-300",
              };
              return (
                <button
                  key={sc.code}
                  type="button"
                  onClick={() => setSelectedCode(sc.code)}
                  className={`w-full rounded-xl border p-3.5 text-left transition ${
                    selected
                      ? "border-sky-500/50 bg-sky-500/10"
                      : "border-slate-800 bg-slate-900/30 hover:border-slate-700 hover:bg-slate-800/40"
                  }`}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="truncate text-[13px] font-semibold text-white">{sc.name}</span>
                    <span className="shrink-0 rounded border border-slate-700 bg-slate-900 px-1.5 py-0.5 font-mono text-[10px] text-sky-300">
                      v{sc.version}
                    </span>
                  </div>
                  <div className="mt-1 truncate font-mono text-[11px] text-slate-400">
                    {sc.code}
                  </div>
                  <div className="mt-2.5 flex flex-wrap items-center gap-1.5 text-[10px]">
                    <span className={`rounded border px-1.5 py-0.5 font-mono font-medium ${lang.cls}`}>
                      {lang.label}
                    </span>
                    <span className="rounded border border-slate-800 bg-slate-900 px-1.5 py-0.5 font-mono text-slate-400">
                      {sc.timeout_sec}s
                    </span>
                    <span className="rounded border border-slate-800 bg-slate-900 px-1.5 py-0.5 font-mono text-slate-400">
                      {sc.params_schema?.length || 0} 入参
                    </span>
                  </div>
                </button>
              );
            })}
          </div>
        </aside>

        {/* Right Script Detail & Sandbox Preview */}
        {activeScript ? (
          <div className="min-w-0 space-y-4">
            <section className="kd-surface space-y-4 rounded-xl p-5">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span
                      className={`rounded-md border px-2 py-0.5 font-mono text-[11px] font-medium ${
                        (LANG_META[activeScript.language] || LANG_META.shell).cls
                      }`}
                    >
                      {(LANG_META[activeScript.language] || LANG_META.shell).label}
                    </span>
                    <h2 className="text-base font-semibold tracking-tight text-white">
                      {activeScript.name}
                    </h2>
                    <span className="rounded-md border border-sky-500/35 bg-sky-500/10 px-2 py-0.5 font-mono text-[11px] font-medium text-sky-300">
                      v{activeScript.version}
                    </span>
                  </div>
                  <p className="text-xs text-slate-400">
                    {activeScript.description || "版本化受控运维脚本"}
                  </p>
                </div>

                <div className="flex flex-wrap items-center gap-2">
                  <button
                    type="button"
                    onClick={() => void openVersions(activeScript)}
                    className={secondaryClass}
                  >
                    <History className="h-3.5 w-3.5" aria-hidden="true" />
                    历史版本
                  </button>
                  {canManage && (
                    <button
                      type="button"
                      onClick={() => openNewVersionModal(activeScript)}
                      className={secondaryClass}
                    >
                      <FileCode2 className="h-3.5 w-3.5" aria-hidden="true" />
                      发布新版本
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => openDryRun(activeScript)}
                    className={primaryClass}
                  >
                    <Play className="h-3.5 w-3.5" aria-hidden="true" />
                    干跑校验 (Dry-Run)
                  </button>
                </div>
              </div>

              {/* Metadata Pills */}
              <div className="grid gap-3 border-y border-slate-800 py-3 sm:grid-cols-4">
                <div>
                  <span className="kd-section-eyebrow">脚本标识</span>
                  <p className="mt-1 font-mono text-xs text-white">{activeScript.code}</p>
                </div>
                <div>
                  <span className="kd-section-eyebrow">沙箱容器镜像</span>
                  <p className="mt-1 inline-flex items-center gap-1.5 font-mono text-xs text-slate-200">
                    <Container className="h-3.5 w-3.5 text-sky-400" aria-hidden="true" />
                    {activeScript.image}
                  </p>
                </div>
                <div>
                  <span className="kd-section-eyebrow">超时控制</span>
                  <p className="mt-1 inline-flex items-center gap-1.5 font-mono text-xs text-slate-200">
                    <Clock className="h-3.5 w-3.5 text-amber-400" aria-hidden="true" />
                    {activeScript.timeout_sec} 秒
                  </p>
                </div>
                <div>
                  <span className="kd-section-eyebrow">发布信息</span>
                  <p className="mt-1 text-xs text-slate-300">
                    {activeScript.created_by} · {formatDateTime(activeScript.created_at)}
                  </p>
                </div>
              </div>

              {/* Script Code Viewer */}
              <div>
                <div className="mb-2 flex items-center justify-between text-xs">
                  <span className="inline-flex items-center gap-1.5 font-medium text-slate-300">
                    <Terminal className="h-3.5 w-3.5 text-emerald-400" aria-hidden="true" />
                    脚本源码（v{activeScript.version} 不可变快照）
                  </span>
                  <span className="font-mono text-[11px] text-slate-500">
                    {activeScript.content.split("\n").length} 行
                  </span>
                </div>
                <pre className="kd-code-surface max-h-72 overflow-auto rounded-xl border p-4 font-mono text-xs leading-relaxed text-slate-200">
                  {activeScript.content}
                </pre>
              </div>

              {/* Params Schema Table */}
              <div>
                <div className="mb-2 flex items-center gap-1.5 text-xs font-medium text-slate-300">
                  <SlidersHorizontal className="h-3.5 w-3.5 text-sky-400" aria-hidden="true" />
                  入参 Schema ({activeScript.params_schema?.length || 0})
                </div>
                {activeScript.params_schema?.length ? (
                  <div className="overflow-x-auto rounded-xl border border-slate-800">
                    <table className="w-full text-left text-xs">
                      <thead>
                        <tr className="border-b border-slate-800 bg-slate-900/40 text-[11px] text-slate-400">
                          <th className="px-3.5 py-2">参数键</th>
                          <th className="px-3.5 py-2">注入环境变量</th>
                          <th className="px-3.5 py-2">标签</th>
                          <th className="px-3.5 py-2">类型</th>
                          <th className="px-3.5 py-2">默认值</th>
                          <th className="px-3.5 py-2">约束</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-slate-800">
                        {activeScript.params_schema.map((p) => (
                          <tr key={p.key}>
                            <td className="px-3.5 py-2 font-mono text-white">{p.key}</td>
                            <td className="px-3.5 py-2 font-mono text-[11px] text-emerald-300">
                              OPS_PARAM_{p.key.toUpperCase()}
                            </td>
                            <td className="px-3.5 py-2 text-slate-300">{p.label}</td>
                            <td className="px-3.5 py-2 font-mono text-slate-400">{p.type}</td>
                            <td className="px-3.5 py-2 font-mono text-slate-400">
                              {p.default !== undefined ? String(p.default) : "—"}
                            </td>
                            <td className="px-3.5 py-2">
                              <div className="flex gap-1">
                                {p.required && (
                                  <span className="rounded border border-amber-500/30 bg-amber-500/10 px-1.5 py-0.5 text-[10px] text-amber-300">
                                    必填
                                  </span>
                                )}
                                {(p.secret || p.type === "secret") && (
                                  <span className="rounded border border-rose-500/30 bg-rose-500/10 px-1.5 py-0.5 text-[10px] text-rose-300">
                                    脱敏
                                  </span>
                                )}
                              </div>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                ) : (
                  <p className="text-xs text-slate-500">该脚本无入参定义。</p>
                )}
              </div>
            </section>
          </div>
        ) : null}
      </div>

      {/* Create / Publish New Version Modal */}
      {editorOpen && (
        <Modal
          title={editorMode === "create" ? "新建运维脚本" : `发布新版本：${fName}`}
          description="脚本以不可变版本存储（code + version），禁止控制面裸跑，仅在无特权隔离容器沙箱中执行。"
          size="2xl"
          busy={fBusy}
          onClose={() => setEditorOpen(false)}
        >
          <form onSubmit={handlePublishScript} className="space-y-4 overflow-y-auto p-5 text-xs">
            <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
              <label className="block font-medium text-slate-400">
                脚本编码 (Code) <span className="text-rose-400">*</span>
                <input
                  required
                  disabled={editorMode === "version"}
                  className={`${fieldClass} font-mono`}
                  placeholder="check-redis-latency"
                  value={fCode}
                  onChange={(e) => setFCode(e.target.value)}
                />
              </label>
              <label className="block font-medium text-slate-400">
                脚本名称 <span className="text-rose-400">*</span>
                <input
                  required
                  className={fieldClass}
                  placeholder="Redis 延迟巡检脚本"
                  value={fName}
                  onChange={(e) => setFName(e.target.value)}
                />
              </label>
              <label className="block font-medium text-slate-400">
                语言
                <select
                  className={fieldClass}
                  value={fLang}
                  onChange={(e) => {
                    const nextLang = e.target.value as "shell" | "python";
                    setFLang(nextLang);
                    setFImage(IMAGE_PRESETS[nextLang][0]);
                  }}
                >
                  <option value="shell">Shell (sh)</option>
                  <option value="python">Python 3</option>
                </select>
              </label>
              <label className="block font-medium text-slate-400">
                超时（秒）
                <input
                  type="number"
                  min={5}
                  max={3600}
                  className={`${fieldClass} font-mono`}
                  value={fTimeout}
                  onChange={(e) => setFTimeout(Number(e.target.value) || 120)}
                />
              </label>
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <label className="block font-medium text-slate-400">
                沙箱容器镜像
                <input
                  className={`${fieldClass} font-mono`}
                  value={fImage}
                  onChange={(e) => setFImage(e.target.value)}
                  list="kd-script-images"
                />
                <datalist id="kd-script-images">
                  {IMAGE_PRESETS[fLang].map((img) => (
                    <option key={img} value={img} />
                  ))}
                </datalist>
              </label>
              <label className="block font-medium text-slate-400">
                功能描述
                <input
                  className={fieldClass}
                  placeholder="说明脚本用途、幂等性与输出 JSON 结构"
                  value={fDesc}
                  onChange={(e) => setFDesc(e.target.value)}
                />
              </label>
            </div>

            <div>
              <div className="mb-1.5 flex items-center justify-between">
                <span className="font-medium text-slate-400">
                  脚本内容 <span className="text-rose-400">*</span>
                </span>
                <span className="font-mono text-[10px] text-slate-500">
                  参数自动注入为 OPS_PARAM_&lt;KEY&gt;，末行输出 JSON 将自动解析写入 steps.&lt;node&gt;.output_json
                </span>
              </div>
              <textarea
                required
                rows={10}
                spellCheck={false}
                value={fContent}
                onChange={(e) => setFContent(e.target.value)}
                className="kd-code-surface w-full rounded-xl border p-3.5 font-mono text-xs leading-relaxed text-slate-100 outline-none focus:border-sky-500"
              />
            </div>

            {/* Dynamic Params Schema Builder */}
            <div className="space-y-2 rounded-xl border border-slate-800 bg-slate-900/40 p-3.5">
              <div className="flex items-center justify-between">
                <span className="font-medium text-slate-300">入参 Schema ({fParams.length})</span>
                <button
                  type="button"
                  onClick={() =>
                    setFParams((prev) => [
                      ...prev,
                      {
                        key: `param_${prev.length + 1}`,
                        label: `参数 ${prev.length + 1}`,
                        type: "text",
                        required: false,
                      },
                    ])
                  }
                  className={secondaryClass}
                >
                  <Plus className="h-3.5 w-3.5" aria-hidden="true" />
                  添加参数
                </button>
              </div>
              {fParams.map((p, idx) => (
                <div
                  key={idx}
                  className="grid gap-2 sm:grid-cols-[120px_120px_140px_1fr_auto]"
                >
                  <input
                    placeholder="key (如 env)"
                    className={`${fieldClass} mt-0 font-mono`}
                    value={p.key}
                    onChange={(e) =>
                      setFParams((prev) =>
                        prev.map((item, i) => (i === idx ? { ...item, key: e.target.value } : item)),
                      )
                    }
                  />
                  <input
                    placeholder="展示名称"
                    className={`${fieldClass} mt-0`}
                    value={p.label}
                    onChange={(e) =>
                      setFParams((prev) =>
                        prev.map((item, i) =>
                          i === idx ? { ...item, label: e.target.value } : item,
                        ),
                      )
                    }
                  />
                  <select
                    className={`${fieldClass} mt-0`}
                    value={p.type}
                    onChange={(e) =>
                      setFParams((prev) =>
                        prev.map((item, i) =>
                          i === idx ? { ...item, type: e.target.value } : item,
                        ),
                      )
                    }
                  >
                    {FORM_FIELD_TYPES.map((t) => (
                      <option key={t.value} value={t.value}>
                        {t.label}
                      </option>
                    ))}
                  </select>
                  <div className="flex items-center gap-2">
                    <input
                      placeholder="默认值"
                      className={`${fieldClass} mt-0 flex-1 font-mono`}
                      value={p.default === undefined ? "" : String(p.default)}
                      onChange={(e) =>
                        setFParams((prev) =>
                          prev.map((item, i) =>
                            i === idx ? { ...item, default: e.target.value } : item,
                          ),
                        )
                      }
                    />
                    <label className="inline-flex shrink-0 items-center gap-1 text-[11px] text-slate-300">
                      <input
                        type="checkbox"
                        checked={!!p.required}
                        onChange={(e) =>
                          setFParams((prev) =>
                            prev.map((item, i) =>
                              i === idx ? { ...item, required: e.target.checked } : item,
                            ),
                          )
                        }
                        className="h-3.5 w-3.5 accent-blue-600"
                      />
                      必填
                    </label>
                    <label className="inline-flex shrink-0 items-center gap-1 text-[11px] text-slate-300">
                      <input
                        type="checkbox"
                        checked={!!p.secret || p.type === "secret"}
                        onChange={(e) =>
                          setFParams((prev) =>
                            prev.map((item, i) =>
                              i === idx ? { ...item, secret: e.target.checked } : item,
                            ),
                          )
                        }
                        className="h-3.5 w-3.5 accent-blue-600"
                      />
                      脱敏
                    </label>
                  </div>
                  <button
                    type="button"
                    aria-label="删除参数"
                    onClick={() => setFParams((prev) => prev.filter((_, i) => i !== idx))}
                    className="inline-flex h-9 w-9 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 hover:bg-rose-500/20"
                  >
                    <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                  </button>
                </div>
              ))}
            </div>

            {fError && (
              <p role="alert" className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-rose-300">
                {fError}
              </p>
            )}

            <div className="flex justify-end gap-2 border-t border-slate-800 pt-4">
              <button type="button" disabled={fBusy} onClick={() => setEditorOpen(false)} className={secondaryClass}>
                取消
              </button>
              <button type="submit" disabled={fBusy} className={primaryClass}>
                {fBusy ? "发布中…" : editorMode === "create" ? "创建并发布 v1" : "发布新版本"}
              </button>
            </div>
          </form>
        </Modal>
      )}

      {/* Version History Modal */}
      {versionsOpen && activeScript && (
        <Modal
          title={`脚本版本历史：${activeScript.name}`}
          description={`编码 ${activeScript.code} · 每次修改均生成不可变新版本`}
          size="xl"
          onClose={() => setVersionsOpen(false)}
        >
          <div className="space-y-3 p-5 text-xs">
            {versionsLoading ? (
              <div className="py-8 text-center text-slate-400">正在加载版本历史…</div>
            ) : (
              versions.map((ver) => (
                <div
                  key={ver.id}
                  className="space-y-2 rounded-xl border border-slate-800 bg-slate-900/50 p-3.5"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2">
                      <span className="rounded border border-sky-500/35 bg-sky-500/10 px-2 py-0.5 font-mono text-[11px] font-semibold text-sky-300">
                        v{ver.version}
                      </span>
                      <span className="font-mono text-[11px] text-slate-300">{ver.image}</span>
                      <span className="text-[11px] text-slate-400">
                        {ver.created_by} · {formatDateTime(ver.created_at)}
                      </span>
                    </div>
                    {canManage && (
                      <button
                        type="button"
                        onClick={() => {
                          setVersionsOpen(false);
                          openNewVersionModal(ver);
                        }}
                        className={secondaryClass}
                      >
                        基于此版本衍生新版
                      </button>
                    )}
                  </div>
                  <pre className="kd-code-surface max-h-40 overflow-auto rounded-lg border p-2.5 font-mono text-[11px] text-slate-300">
                    {ver.content}
                  </pre>
                </div>
              ))
            )}
          </div>
        </Modal>
      )}

      {/* Dry-Run Sandbox Modal */}
      {dryRunOpen && activeScript && (
        <Modal
          title={`干跑校验 (Dry-Run)：${activeScript.name}`}
          description={`${activeScript.code}@v${activeScript.version} · 镜像 ${activeScript.image} · 敏感参数自动脱敏`}
          size="2xl"
          busy={dryBusy}
          onClose={() => setDryRunOpen(false)}
        >
          <div className="space-y-4 overflow-y-auto p-5 text-xs">
            <form onSubmit={handleDryRun} className="space-y-4">
              <DynamicFormRenderer
                schema={activeScript.params_schema}
                values={dryParams}
                errors={dryErrors}
                onChange={(k, v) => setDryParams((prev) => ({ ...prev, [k]: v }))}
                disabled={dryBusy}
              />

              {dryApiError && (
                <p role="alert" className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-rose-300">
                  {dryApiError}
                </p>
              )}

              <div className="flex justify-end gap-2">
                <button type="button" disabled={dryBusy} onClick={() => setDryRunOpen(false)} className={secondaryClass}>
                  关闭
                </button>
                <button type="submit" disabled={dryBusy} className={primaryClass}>
                  <Play className="h-3.5 w-3.5" aria-hidden="true" />
                  {dryBusy ? "沙箱运行中…" : "立即执行干跑校验"}
                </button>
              </div>
            </form>

            {dryResult && (
              <div className="space-y-3 border-t border-slate-800 pt-4">
                <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-800 bg-slate-900/50 px-3.5 py-2.5">
                  <div className="flex flex-wrap items-center gap-2">
                    {dryResult.exit_code === 0 ? (
                      <span className="inline-flex items-center gap-1 rounded-full border border-emerald-500/35 bg-emerald-500/10 px-2.5 py-0.5 font-mono text-[11px] font-semibold text-emerald-300">
                        <CheckCircle2 className="h-3.5 w-3.5" aria-hidden="true" />
                        exit_code = 0
                      </span>
                    ) : (
                      <span className="inline-flex items-center gap-1 rounded-full border border-rose-500/35 bg-rose-500/10 px-2.5 py-0.5 font-mono text-[11px] font-semibold text-rose-300">
                        <XCircle className="h-3.5 w-3.5" aria-hidden="true" />
                        exit_code = {dryResult.exit_code}
                      </span>
                    )}
                    <span className="rounded border border-slate-700 bg-slate-900 px-2 py-0.5 font-mono text-[11px] text-sky-300">
                      {dryResult.mode}
                    </span>
                    <span className="font-mono text-[11px] text-slate-400">
                      耗时 {dryResult.duration_ms} ms
                    </span>
                  </div>
                  <span className="font-mono text-[11px] text-slate-500">
                    {dryResult.external_ref}
                  </span>
                </div>

                {dryResult.output_json && Object.keys(dryResult.output_json).length > 0 && (
                  <div className="rounded-xl border border-emerald-500/25 bg-emerald-500/5 p-3">
                    <p className="mb-1.5 font-mono text-[11px] font-semibold text-emerald-300">
                      结构化输出 (output_json)
                    </p>
                    <pre className="font-mono text-[11px] text-slate-200">
                      {JSON.stringify(dryResult.output_json, null, 2)}
                    </pre>
                  </div>
                )}

                <LogViewer
                  lines={(dryResult.logs_text || "").split("\n").filter(Boolean)}
                  filename={`${dryResult.script_code}-v${dryResult.script_version}-dryrun.log`}
                  empty="本次干跑未产生日志输出"
                />
              </div>
            )}
          </div>
        </Modal>
      )}
    </div>
  );
}
