"use client";

import { apiFetch } from "@/lib/api";

import React, { useEffect, useState } from "react";
import Link from "next/link";
import { AlertCircle, CheckCircle2, GitFork, Layers, Plus, X } from "lucide-react";
import {
  API_BASE,
  AppSummary,
  EnvState,
  EnvironmentTemplate,
  STRATEGY_META,
} from "@/lib/types";
import { useGovernance } from "@/components/UserContext";

interface Props {
  open: boolean;
  app: AppSummary;
  onClose: () => void;
  onEnabled: (env: EnvState) => void;
}

/**
 * EnableEnvModal lets developers simply opt-in an app to SRE-managed standard environments.
 * Cluster, Namespace rules, approval guardrails, and resource caps are inherited automatically.
 */
export default function EnableEnvModal({ open, app, onClose, onEnabled }: Props) {
  const { actorHeaders, refreshGovernance } = useGovernance();
  const [catalog, setCatalog] = useState<EnvironmentTemplate[]>([]);
  const [busyCode, setBusyCode] = useState<string>("");
  const [error, setError] = useState("");

  useEffect(() => {
    if (!open) return;
    setError("");
    apiFetch(`${API_BASE}/environments/catalog`)
      .then((r) => r.json())
      .then((d) => setCatalog(d.environments || []))
      .catch(() => {});
  }, [open]);

  if (!open) return null;

  const enabledCodes = new Set(app.environments.map((e) => e.code));

  const handleEnable = async (envCode: string) => {
    setBusyCode(envCode);
    setError("");
    try {
      const res = await apiFetch(
        `${API_BASE}/apps/${encodeURIComponent(app.code)}/environments/enable`,
        {
          method: "POST",
          headers: { "Content-Type": "application/json", ...actorHeaders() },
          body: JSON.stringify({ env_code: envCode }),
        }
      );
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setError(data.error || "启用环境失败");
        return;
      }
      await refreshGovernance();
      onEnabled(data);
      onClose();
    } finally {
      setBusyCode("");
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm">
      <div className="flex max-h-[88vh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl border border-slate-700/80 bg-[#0d1425] shadow-2xl">
        <div className="flex items-center justify-between border-b border-slate-800 px-6 py-4">
          <div className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-sky-500/20 text-sky-400">
              <Layers className="h-4 w-4" />
            </div>
            <div>
              <h2 className="text-base font-semibold text-white">
                启用部署环境 · {app.name}
              </h2>
              <p className="text-xs text-slate-400">
                从运维维护的标准环境目录中直接启用，集群、Namespace 与审批红线自动继承
              </p>
            </div>
          </div>
          <button
            onClick={onClose}
            className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white"
          >
            <X className="h-5 w-5" />
          </button>
        </div>

        <div className="flex-1 space-y-3 overflow-y-auto p-6">
          {error && (
            <div className="flex items-center gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-4 py-3 text-xs text-rose-200">
              <AlertCircle className="h-4 w-4 shrink-0" />
              {error}
            </div>
          )}

          {catalog.map((tpl) => {
            const isEnabled = enabledCodes.has(tpl.code);
            return (
              <div
                key={tpl.code}
                className={`flex flex-wrap items-center justify-between gap-4 rounded-xl border p-4 transition ${
                  isEnabled
                    ? "border-emerald-500/30 bg-emerald-500/5"
                    : "border-slate-800 bg-slate-900/60 hover:border-sky-500/40"
                }`}
              >
                <div className="space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-sm font-semibold text-white">{tpl.name}</span>
                    <span className="rounded bg-slate-800 px-2 py-0.5 font-mono text-xs text-sky-300">
                      {tpl.code}
                    </span>
                    <span className="rounded bg-indigo-500/15 px-2 py-0.5 text-[11px] text-indigo-300">
                      {STRATEGY_META[tpl.default_strategy]?.short || tpl.default_strategy}
                    </span>
                    {tpl.allow_swimlane && (
                      <span className="inline-flex items-center gap-1 rounded bg-emerald-500/15 px-2 py-0.5 text-[10px] text-emerald-300">
                        <GitFork className="h-3 w-3" /> 支持特性泳道
                      </span>
                    )}
                  </div>
                  <p className="text-xs text-slate-400">{tpl.description}</p>
                  <div className="font-mono text-[11px] text-slate-500">
                    运维预配：集群 {tpl.cluster} · 规则 {tpl.namespace_pattern} · 上限{" "}
                    {tpl.max_cpu_limit}/{tpl.max_memory_limit}
                    {tpl.require_approve ? " · 需审批" : " · 免审批"}
                  </div>
                </div>

                {isEnabled ? (
                  <span className="inline-flex shrink-0 items-center gap-1 rounded-lg bg-emerald-500/15 px-3 py-1.5 text-xs font-medium text-emerald-300">
                    <CheckCircle2 className="h-3.5 w-3.5" />
                    已启用
                  </span>
                ) : (
                  <button
                    onClick={() => handleEnable(tpl.code)}
                    disabled={busyCode === tpl.code}
                    className="inline-flex shrink-0 items-center gap-1 rounded-lg bg-sky-500 px-3.5 py-2 text-xs font-semibold text-slate-950 hover:bg-sky-400 disabled:opacity-50"
                  >
                    <Plus className="h-3.5 w-3.5" />
                    {busyCode === tpl.code ? "启用中..." : "启用此环境"}
                  </button>
                )}
              </div>
            );
          })}
        </div>

        <div className="flex items-center justify-between border-t border-slate-800 px-6 py-3.5 text-xs">
          <Link
            href="/settings/environments"
            onClick={onClose}
            className="text-sky-400 hover:underline"
          >
            需要新的标准环境？前往运维「标准环境目录」新增 →
          </Link>
          <button
            onClick={onClose}
            className="rounded-lg border border-slate-700 px-4 py-1.5 text-slate-300 hover:bg-slate-800"
          >
            关闭
          </button>
        </div>
      </div>
    </div>
  );
}
