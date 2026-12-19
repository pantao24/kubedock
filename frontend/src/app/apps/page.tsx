"use client";

import React, { useEffect, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import {
  AlertCircle,
  ArrowRight,
  LayoutGrid,
  List,
  Play,
  Plus,
  Search,
} from "lucide-react";
import {
  API_BASE,
  AppSummary,
  PipelineRun,
  Project,
  ReleaseRecord,
  STRATEGY_META,
} from "@/lib/types";
import CreateAppModal from "@/components/CreateAppModal";
import TriggerRunModal from "@/components/TriggerRunModal";
import { useGovernance } from "@/components/UserContext";

function shortImageTag(fullImage: string): string {
  if (!fullImage) return "-";
  const idx = fullImage.lastIndexOf(":");
  if (idx > 0) return fullImage.slice(idx + 1);
  return fullImage;
}

export default function AppsOverviewPage() {
  const router = useRouter();
  const { currentUser, pendingApprovalCount } = useGovernance();

  const [apps, setApps] = useState<AppSummary[]>([]);
  const [projects, setProjects] = useState<Project[]>([]);
  const [runs, setRuns] = useState<PipelineRun[]>([]);
  const [releases, setReleases] = useState<ReleaseRecord[]>([]);

  const [projectFilter, setProjectFilter] = useState<string>("all");
  const [onlyMine, setOnlyMine] = useState<boolean>(false);
  const [search, setSearch] = useState("");
  const [viewMode, setViewMode] = useState<"table" | "cards">("table");

  const [showCreate, setShowCreate] = useState(false);
  const [triggerApp, setTriggerApp] = useState<AppSummary | null>(null);
  const [error, setError] = useState("");

  const loadData = async () => {
    try {
      const [appsRes, projRes, runsRes, relRes] = await Promise.all([
        fetch(`${API_BASE}/apps`).then((r) => r.json()),
        fetch(`${API_BASE}/projects`).then((r) => r.json()),
        fetch(`${API_BASE}/runs`).then((r) => r.json()),
        fetch(`${API_BASE}/releases`).then((r) => r.json()),
      ]);
      setApps(appsRes.apps || []);
      setProjects(projRes.projects || []);
      setRuns(runsRes.runs || []);
      setReleases(relRes.releases || []);
      setError("");
    } catch {
      setError("无法连接 Go 后端 (:8080)，请确认后端服务正在运行。");
    }
  };

  useEffect(() => {
    loadData();
  }, []);

  const filteredApps = apps.filter((a) => {
    if (projectFilter !== "all" && a.project_code !== projectFilter) return false;
    if (onlyMine && currentUser) {
      if (!(a.owners || []).includes(currentUser.display_name)) return false;
    }
    if (search.trim()) {
      const q = search.toLowerCase();
      return (
        a.name.toLowerCase().includes(q) ||
        a.code.toLowerCase().includes(q) ||
        (a.project_name || "").toLowerCase().includes(q) ||
        (a.owners || []).some((o) => o.toLowerCase().includes(q))
      );
    }
    return true;
  });

  return (
    <div className="space-y-5">
      {/* Minimal Clean Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-white">应用管理</h1>
          <p className="mt-1 text-xs text-slate-400">
            按业务线项目集中管理全部微服务，点击任意应用进入独立工作台。
          </p>
        </div>
        <button
          onClick={() => setShowCreate(true)}
          className="inline-flex items-center gap-1.5 rounded-xl bg-sky-500 px-4 py-2 text-xs font-semibold text-slate-950 shadow-sm transition hover:bg-sky-400"
        >
          <Plus className="h-4 w-4" />
          新建应用
        </button>
      </div>

      {error && (
        <div className="flex items-center gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-4 py-3 text-xs text-rose-200">
          <AlertCircle className="h-4 w-4 shrink-0" />
          {error}
        </div>
      )}

      {/* Compact Metrics Strip */}
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <div className="rounded-xl border border-slate-800 bg-[#0f1629] px-4 py-3">
          <div className="text-[11px] text-slate-400">纳管应用 / 项目</div>
          <div className="mt-1 text-lg font-semibold text-white">
            {apps.length} <span className="text-xs font-normal text-slate-500">/ {projects.length} 项目</span>
          </div>
        </div>
        <Link
          href="/approvals"
          className="rounded-xl border border-slate-800 bg-[#0f1629] px-4 py-3 transition hover:border-amber-500/40"
        >
          <div className="text-[11px] text-slate-400">待审批发布单</div>
          <div className="mt-1 text-lg font-semibold text-amber-300">{pendingApprovalCount}</div>
        </Link>
        <Link
          href="/runs"
          className="rounded-xl border border-slate-800 bg-[#0f1629] px-4 py-3 transition hover:border-sky-500/40"
        >
          <div className="text-[11px] text-slate-400">CI/CD 运行记录</div>
          <div className="mt-1 text-lg font-semibold text-white">{runs.length}</div>
        </Link>
        <Link
          href="/releases"
          className="rounded-xl border border-slate-800 bg-[#0f1629] px-4 py-3 transition hover:border-emerald-500/40"
        >
          <div className="text-[11px] text-slate-400">历史发布快照</div>
          <div className="mt-1 text-lg font-semibold text-white">{releases.length}</div>
        </Link>
      </div>

      {/* Single-Row Unified Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-800 bg-[#0f1629] px-4 py-3">
        <div className="flex flex-wrap items-center gap-3">
          <select
            value={projectFilter}
            onChange={(e) => setProjectFilter(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-white focus:border-sky-500 focus:outline-none"
          >
            <option value="all">全部项目（{apps.length}）</option>
            {projects.map((p) => (
              <option key={p.code} value={p.code}>
                {p.name}（{p.app_count}）
              </option>
            ))}
          </select>

          <div className="relative w-60">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" />
            <input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="搜应用名、标识或负责人..."
              className="w-full rounded-lg border border-slate-700 bg-slate-900 py-1.5 pl-8 pr-3 text-xs text-white placeholder:text-slate-500 focus:border-sky-500 focus:outline-none"
            />
          </div>

          <label className="inline-flex cursor-pointer items-center gap-1.5 text-xs text-slate-300">
            <input
              type="checkbox"
              checked={onlyMine}
              onChange={(e) => setOnlyMine(e.target.checked)}
              className="h-3.5 w-3.5 accent-sky-500"
            />
            只看我负责的
          </label>
        </div>

        {/* View Mode Toggle */}
        <div className="flex items-center gap-1 rounded-lg border border-slate-800 bg-slate-900 p-0.5">
          <button
            type="button"
            onClick={() => setViewMode("table")}
            className={`inline-flex items-center gap-1 rounded-md px-2.5 py-1 text-xs font-medium transition ${
              viewMode === "table"
                ? "bg-sky-500 text-slate-950"
                : "text-slate-400 hover:text-white"
            }`}
          >
            <List className="h-3.5 w-3.5" />
            列表
          </button>
          <button
            type="button"
            onClick={() => setViewMode("cards")}
            className={`inline-flex items-center gap-1 rounded-md px-2.5 py-1 text-xs font-medium transition ${
              viewMode === "cards"
                ? "bg-sky-500 text-slate-950"
                : "text-slate-400 hover:text-white"
            }`}
          >
            <LayoutGrid className="h-3.5 w-3.5" />
            卡片
          </button>
        </div>
      </div>

      {/* Empty State */}
      {filteredApps.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-slate-800 bg-[#0f1629] py-16 text-center text-xs text-slate-400">
          没有匹配的应用，请切换项目筛选或清空搜索关键词。
        </div>
      ) : viewMode === "table" ? (
        /* Clean Scannable Table View (Ideal for 500+ Apps) */
        <div className="overflow-x-auto rounded-2xl border border-slate-800 bg-[#0f1629]">
          <table className="w-full min-w-[760px] text-left text-xs">
            <thead>
              <tr className="border-b border-slate-800 text-[11px] font-medium uppercase tracking-wider text-slate-400">
                <th className="px-5 py-3.5">应用</th>
                <th className="px-4 py-3.5">项目与负责人</th>
                <th className="px-4 py-3.5">开发环境 (Dev)</th>
                <th className="px-4 py-3.5">生产环境 (Prod)</th>
                <th className="px-5 py-3.5 text-right">操作</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/80">
              {filteredApps.map((app) => {
                const devEnv = app.environments.find((e) => e.code === "dev");
                const prodEnv = app.environments.find((e) => e.code === "prod");
                const latestRun = runs.find((r) => r.app_code === app.code);

                return (
                  <tr
                    key={app.code}
                    className="transition hover:bg-slate-900/50"
                  >
                    <td className="px-5 py-4">
                      <div className="flex items-center gap-2">
                        <Link
                          href={`/apps/${app.code}`}
                          className="text-sm font-semibold text-white hover:text-sky-300"
                        >
                          {app.name}
                        </Link>
                        {app.tier === "P0" && (
                          <span className="rounded bg-rose-500/15 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-rose-300">
                            P0
                          </span>
                        )}
                      </div>
                      <div className="mt-0.5 flex items-center gap-2 font-mono text-[11px] text-slate-500">
                        <span>{app.code}</span>
                        <span>·</span>
                        <span>{app.dockerfile?.stack || "dockerfile"}</span>
                        {latestRun && (
                          <>
                            <span>·</span>
                            <Link
                              href={`/runs/${latestRun.id}`}
                              className="text-sky-400 hover:underline"
                            >
                              Run #{latestRun.run_number} ({latestRun.status})
                            </Link>
                          </>
                        )}
                      </div>
                    </td>

                    <td className="px-4 py-4">
                      <div className="font-medium text-slate-200">
                        {app.project_name || app.project_code}
                      </div>
                      <div className="mt-0.5 text-[11px] text-slate-400">
                        {(app.owners || []).join("、") || "-"}
                      </div>
                    </td>

                    <td className="px-4 py-4">
                      {devEnv ? (
                        <div>
                          <div
                            className="font-mono text-xs text-emerald-300"
                            title={devEnv.current_image}
                          >
                            {shortImageTag(devEnv.current_image)}
                          </div>
                          <div className="mt-0.5 text-[11px] text-slate-500">
                            {STRATEGY_META[devEnv.strategy]?.short} · {devEnv.replicas} 副本
                          </div>
                        </div>
                      ) : (
                        <span className="text-slate-500">-</span>
                      )}
                    </td>

                    <td className="px-4 py-4">
                      {prodEnv ? (
                        <div>
                          <div
                            className="font-mono text-xs text-emerald-300"
                            title={prodEnv.current_image}
                          >
                            {shortImageTag(prodEnv.current_image)}
                          </div>
                          <div className="mt-0.5 text-[11px] text-slate-500">
                            {STRATEGY_META[prodEnv.strategy]?.short}
                            {prodEnv.strategy === "blue_green" ? ` (${prodEnv.active_color})` : ""} ·{" "}
                            {prodEnv.replicas} 副本
                          </div>
                        </div>
                      ) : (
                        <span className="text-slate-500">-</span>
                      )}
                    </td>

                    <td className="px-5 py-4 text-right">
                      <div className="inline-flex items-center gap-2">
                        <button
                          onClick={() => setTriggerApp(app)}
                          className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs font-medium text-slate-300 hover:border-sky-500 hover:text-sky-300"
                        >
                          <Play className="h-3 w-3" />
                          运行
                        </button>
                        <Link
                          href={`/apps/${app.code}`}
                          className="inline-flex items-center gap-1 rounded-lg bg-sky-500/15 px-3 py-1.5 text-xs font-medium text-sky-300 hover:bg-sky-500 hover:text-slate-950"
                        >
                          进入工作台
                          <ArrowRight className="h-3 w-3" />
                        </Link>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      ) : (
        /* Simplified Clean Card View */
        <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
          {filteredApps.map((app) => {
            const devEnv = app.environments.find((e) => e.code === "dev");
            const prodEnv = app.environments.find((e) => e.code === "prod");
            return (
              <div
                key={app.code}
                className="flex flex-col justify-between rounded-2xl border border-slate-800 bg-[#0f1629] p-5 transition hover:border-sky-500/50"
              >
                <div>
                  <div className="flex items-start justify-between gap-2">
                    <div>
                      <div className="flex items-center gap-2">
                        <Link
                          href={`/apps/${app.code}`}
                          className="text-base font-semibold text-white hover:text-sky-300"
                        >
                          {app.name}
                        </Link>
                        {app.tier === "P0" && (
                          <span className="rounded bg-rose-500/15 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-rose-300">
                            P0
                          </span>
                        )}
                      </div>
                      <div className="mt-0.5 font-mono text-xs text-slate-400">
                        {app.code} · {app.project_name || app.project_code}
                      </div>
                    </div>
                  </div>

                  <div className="mt-4 space-y-2 rounded-xl border border-slate-800/80 bg-slate-900/50 p-3 text-xs">
                    <div className="flex items-center justify-between">
                      <span className="text-slate-400">Dev</span>
                      <span className="font-mono text-emerald-300">
                        {shortImageTag(devEnv?.current_image || "-")}
                      </span>
                    </div>
                    <div className="flex items-center justify-between">
                      <span className="text-slate-400">Prod</span>
                      <span className="font-mono text-emerald-300">
                        {shortImageTag(prodEnv?.current_image || "-")}
                      </span>
                    </div>
                  </div>
                </div>

                <div className="mt-4 flex items-center justify-between border-t border-slate-800/80 pt-3 text-xs">
                  <span className="text-slate-500">
                    {(app.owners || []).join("、") || "-"}
                  </span>
                  <div className="flex items-center gap-2">
                    <button
                      onClick={() => setTriggerApp(app)}
                      className="text-slate-400 hover:text-sky-300"
                    >
                      运行
                    </button>
                    <Link
                      href={`/apps/${app.code}`}
                      className="font-medium text-sky-400 hover:underline"
                    >
                      工作台 →
                    </Link>
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      )}

      <CreateAppModal
        open={showCreate}
        onClose={() => setShowCreate(false)}
        onCreated={(created) => {
          router.push(`/apps/${created.code}`);
        }}
      />

      {triggerApp && (
        <TriggerRunModal
          open={Boolean(triggerApp)}
          app={triggerApp}
          onClose={() => setTriggerApp(null)}
          onDeployed={loadData}
        />
      )}
    </div>
  );
}
