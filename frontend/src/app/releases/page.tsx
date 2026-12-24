"use client";
import StatusBadge from "@/components/ui/StatusBadge";
import { useConfirm } from "@/components/ui/ConfirmDialog";

import ExecutionModeBadge from "@/components/ExecutionModeBadge";

import { apiFetch, getRollbackImageDiff, rollbackRelease } from "@/lib/api";

import React, { Suspense, useCallback, useEffect, useState } from "react";
import { useGovernance } from "@/components/UserContext";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { ArrowLeft, ExternalLink, RotateCcw, X } from "lucide-react";
import { API_BASE, AppSummary, ReleaseRecord, STRATEGY_META } from "@/lib/types";

function ReleasesListContent() {
  const confirm = useConfirm();
  const searchParams = useSearchParams();
  const router = useRouter();
  const { actorHeaders } = useGovernance();
  const urlApp = searchParams.get("app") || "all";

  const [releases, setReleases] = useState<ReleaseRecord[]>([]);
  const [apps, setApps] = useState<AppSummary[]>([]);
  const [appFilter, setAppFilter] = useState<string>(urlApp);
  const [envFilter, setEnvFilter] = useState<string>("all");
  const [loadingId, setLoadingId] = useState<number | null>(null);

  useEffect(() => {
    setAppFilter(urlApp);
  }, [urlApp]);

  const loadData = useCallback(async () => {
    const [relRes, appsRes] = await Promise.all([
      apiFetch(`${API_BASE}/releases`).then((r) => r.json()),
      apiFetch(`${API_BASE}/apps`).then((r) => r.json()).catch(() => ({ apps: [] })),
    ]);
    setReleases(relRes.releases || []);
    setApps(appsRes.apps || []);
  }, []);

  useEffect(() => {
    loadData().catch(() => {});
  }, [loadData]);

  const handleAppFilterChange = (next: string) => {
    setAppFilter(next);
    if (next === "all") {
      router.replace("/releases");
    } else {
      router.replace(`/releases?app=${encodeURIComponent(next)}`);
    }
  };

  const [rollbackError, setRollbackError] = useState("");
  const handleRollback = async (release: ReleaseRecord) => {
    const id = release.id;
    if (loadingId !== null) return;
    setLoadingId(id);
    setRollbackError("");
    try {
      const imageDiff = await getRollbackImageDiff(release);
      if (!await confirm({
        title: "回滚发布",
        target: `${release.app_code} / ${release.environment} / #${release.id}`,
        warning: "此操作将使用所选版本快照重新部署该环境，可能影响正在运行的服务。",
        imageDiff,
      })) return;
      await rollbackRelease(id, actorHeaders());
      await loadData().catch(() => setRollbackError("回滚已完成，发布列表刷新失败，请手动刷新。"));
    } catch (err) {
      setRollbackError(err instanceof Error ? err.message : "回滚请求失败，请核对发布记录。");
    } finally {
      setLoadingId(null);
    }
  };

  const envs = Array.from(new Set(releases.map((r) => r.environment).filter(Boolean)));
  const filteredReleases = releases.filter((r) => {
    if (appFilter !== "all" && r.app_code !== appFilter) return false;
    if (envFilter !== "all" && r.environment !== envFilter) return false;
    return true;
  });

  const activeAppObj = apps.find((a) => a.code === appFilter);

  return (
    <div className="space-y-5">
      {rollbackError && <p role="alert" className="rounded-lg border border-rose-500/40 bg-rose-500/10 p-3 text-sm text-rose-300">{rollbackError}</p>}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          {appFilter !== "all" && (
            <Link
              href={`/apps/${encodeURIComponent(appFilter)}`}
              className="mb-1.5 inline-flex items-center gap-1 text-xs text-sky-400 hover:underline"
            >
              <ArrowLeft className="h-3.5 w-3.5" />
              返回「{activeAppObj?.name || appFilter}」工作台
            </Link>
          )}
          <h1 className="text-2xl font-semibold tracking-tight text-white">
            {appFilter === "all"
              ? "发布与一键回滚"
              : `${activeAppObj?.name || appFilter} · 全部发布单`}
          </h1>
          <p className="mt-1 text-xs text-slate-400">
            每次发布都冻结完整镜像与 K8s YAML 快照，点进任意发布单可查看中文健康诊断，或秒级回滚到历史版本。
          </p>
        </div>
      </div>

      {/* Filter Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-800 bg-[#0f1629] px-4 py-3 text-xs">
        <div className="flex flex-wrap items-center gap-2.5">
          <select
            value={appFilter}
            onChange={(e) => handleAppFilterChange(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-white focus:border-sky-500 focus:outline-none"
          >
            <option value="all">全部应用（{releases.length} 条发布单）</option>
            {apps.map((a) => (
              <option key={a.code} value={a.code}>
                {a.name} ({a.code})
              </option>
            ))}
          </select>

          <select
            value={envFilter}
            onChange={(e) => setEnvFilter(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-white focus:border-sky-500 focus:outline-none"
          >
            <option value="all">全部环境</option>
            {envs.map((env) => (
              <option key={env} value={env}>
                {env}
              </option>
            ))}
          </select>

          {(appFilter !== "all" || envFilter !== "all") && (
            <button
              type="button"
              onClick={() => {
                setEnvFilter("all");
                handleAppFilterChange("all");
              }}
              className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1.5 text-slate-300 hover:border-sky-500 hover:text-white"
            >
              <X className="h-3 w-3" />
              查看全平台发布单
            </button>
          )}
        </div>
        <span className="text-slate-400">共 {filteredReleases.length} 条记录</span>
      </div>

      <div className="overflow-hidden rounded-2xl border border-slate-800 bg-[#0f1629]">
        {filteredReleases.length === 0 ? (
          <div className="px-6 py-12 text-center text-xs text-slate-400">
            {appFilter === "all"
              ? "暂无历史发布记录。"
              : `应用「${activeAppObj?.name || appFilter}」暂无历史发布单。`}
          </div>
        ) : (
          <div className="divide-y divide-slate-800/80">
            {filteredReleases.map((rel) => (
              <div
                key={rel.id}
                className="flex flex-wrap items-center justify-between gap-4 px-5 py-4 transition hover:bg-slate-900/50"
              >
                <div className="space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <Link
                      href={`/releases/${rel.id}`}
                      className="font-mono text-sm font-semibold text-white hover:text-sky-300"
                    >
                      Release #{rel.id}
                    </Link>
                    <Link
                      href={`/apps/${rel.app_code}`}
                      className="rounded bg-slate-800 px-2 py-0.5 font-mono text-xs text-sky-300 hover:bg-slate-700"
                    >
                      {rel.app_code}
                    </Link>
                    <span className="rounded bg-slate-800 px-2 py-0.5 text-xs text-slate-300">
                      {rel.environment}{rel.cluster && ` · ${rel.cluster} / ${rel.namespace}`}
                    </span>
                    {rel.canary_state === "waiting_promote" && <StatusBadge status={rel.canary_state} weight={rel.canary_weight} />}
                    {(rel.bluegreen_state === "waiting_cutover" ||
                      rel.bluegreen_state === "cutover_done" ||
                      rel.bluegreen_state === "deploying_preview") && (
                      <StatusBadge status={rel.bluegreen_state} />
                    )}
                    <ExecutionModeBadge mode={rel.execution_mode} />
                    <span className="rounded bg-indigo-500/15 px-2 py-0.5 text-xs text-indigo-300">
                      {STRATEGY_META[rel.strategy]?.short || rel.strategy}
                    </span>
                    <span
                      className={`rounded px-2 py-0.5 text-xs ${
                        rel.action === "rollback"
                          ? "bg-amber-500/15 text-amber-300"
                          : rel.action === "promote"
                          ? "bg-sky-500/15 text-sky-300"
                          : "bg-emerald-500/15 text-emerald-300"
                      }`}
                    >
                      {rel.action === "rollback"
                        ? "回滚"
                        : rel.action === "promote"
                        ? "晋级"
                        : "发布"}
                    </span>
                  </div>
                  <div className="font-mono text-xs text-slate-400">
                    {rel.previous_image} ──▶ <span className="text-emerald-300">{rel.image}</span>
                  </div>
                </div>

                <div className="flex items-center gap-2">
                  <Link
                    href={`/releases/${rel.id}`}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-slate-300 hover:border-sky-500 hover:text-white"
                  >
                    {rel.canary_state === "waiting_promote"
                      ? "管理灰度"
                      : rel.bluegreen_state === "waiting_cutover" ||
                        rel.bluegreen_state === "cutover_done"
                      ? "管理蓝绿"
                      : "诊断与快照"}
                    <ExternalLink className="h-3.5 w-3.5" />
                  </Link>
                  <button
                    onClick={() => handleRollback(rel)}
                    aria-disabled={loadingId !== null}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-1.5 text-xs font-medium text-amber-300 hover:bg-amber-500/20 aria-disabled:opacity-50"
                  >
                    <RotateCcw className="h-3.5 w-3.5" />
                    {loadingId === rel.id ? "回滚中..." : "一键回滚"}
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}

export default function ReleasesListPage() {
  return (
    <Suspense
      fallback={
        <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-8 text-center text-xs text-slate-400">
          正在加载发布记录...
        </div>
      }
    >
      <ReleasesListContent />
    </Suspense>
  );
}
