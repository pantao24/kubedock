"use client";

import { apiFetch } from "@/lib/api";

import React, { useEffect, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import {
  AlertCircle,
  AlertTriangle,
  ArrowRight,
  Boxes,
  Inbox,
  LayoutGrid,
  List,
  Play,
  PlayCircle,
  Plus,
  Rocket,
  Search,
} from "lucide-react";
import {
  API_BASE,
  AppSummary,
  PipelineRun,
  Project,
  ReleaseRecord,
  STRATEGY_META,
  Team,
} from "@/lib/types";
import CreateAppModal from "@/components/CreateAppModal";
import TriggerRunModal from "@/components/TriggerRunModal";
import StatusBadge from "@/components/ui/StatusBadge";
import { useGovernance } from "@/components/UserContext";

function shortImageTag(fullImage: string): string {
  if (!fullImage) return "-";
  const idx = fullImage.lastIndexOf(":");
  if (idx > 0) return fullImage.slice(idx + 1);
  return fullImage;
}

export default function AppsOverviewPage() {
  const router = useRouter();
  const { currentUser, pendingApprovalCount, hasPermission } = useGovernance();
  const canCreateApp = hasPermission("app:create");

  const [apps, setApps] = useState<AppSummary[]>([]);
  const [projects, setProjects] = useState<Project[]>([]);
  const [teams, setTeams] = useState<Team[]>([]);
  const [runs, setRuns] = useState<PipelineRun[]>([]);
  const [releases, setReleases] = useState<ReleaseRecord[]>([]);
  const [loading, setLoading] = useState(true);

  const [projectFilter, setProjectFilter] = useState<string>("all");
  const [deptFilter, setDeptFilter] = useState<string>("all");
  const [teamFilter, setTeamFilter] = useState<string>("all");
  const [includeCollab, setIncludeCollab] = useState<boolean>(false);
  const [onlyMine, setOnlyMine] = useState<boolean>(false);
  const [search, setSearch] = useState("");
  const [viewMode, setViewMode] = useState<"table" | "cards">("table");

  const [showCreate, setShowCreate] = useState(false);
  const [triggerApp, setTriggerApp] = useState<AppSummary | null>(null);
  const [error, setError] = useState("");

  const loadData = async () => {
    try {
      const [appsRes, projRes, teamsRes, runsRes, relRes] = await Promise.all([
        apiFetch(`${API_BASE}/apps`).then((r) => r.json()),
        apiFetch(`${API_BASE}/projects`).then((r) => r.json()),
        apiFetch(`${API_BASE}/teams`).then((r) => r.json()).catch(() => ({ teams: [] })),
        apiFetch(`${API_BASE}/runs`).then((r) => r.json()),
        apiFetch(`${API_BASE}/releases`).then((r) => r.json()),
      ]);
      setApps(appsRes.apps || []);
      setProjects(projRes.projects || []);
      setTeams(teamsRes.teams || []);
      setRuns(runsRes.runs || []);
      setReleases(relRes.releases || []);
      setError("");
    } catch {
      setError("无法连接 Go 后端 (:8080)，请确认后端服务正在运行。");
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadData();
  }, []);

  const orphanCount = apps.filter((a) => Boolean(a.orphan_warning)).length;

  const departments = Array.from(new Set(teams.map((t) => t.department).filter(Boolean)));
  const visibleTeams = deptFilter === "all" ? teams : teams.filter((t) => t.department === deptFilter);
  const teamDeptMap = new Map(teams.map((t) => [t.id, t.department]));

  const matchesOrgScope = (a: AppSummary) => {
    if (deptFilter !== "all") {
      const primaryInDept = a.department === deptFilter;
      const collabInDept =
        includeCollab && (a.collab_team_ids || []).some((cid) => teamDeptMap.get(cid) === deptFilter);
      if (!primaryInDept && !collabInDept) return false;
    }
    if (teamFilter !== "all") {
      const isPrimary = a.primary_team_id === teamFilter;
      const isCollab = includeCollab && (a.collab_team_ids || []).includes(teamFilter);
      if (!isPrimary && !isCollab) return false;
    }
    return true;
  };

  const appsInOrgScope = apps.filter(matchesOrgScope);
  const projectCountsInScope = new Map<string, number>();
  for (const a of appsInOrgScope) {
    projectCountsInScope.set(a.project_code, (projectCountsInScope.get(a.project_code) || 0) + 1);
  }
  const visibleProjects =
    deptFilter === "all" && teamFilter === "all"
      ? projects
      : projects.filter((p) => (projectCountsInScope.get(p.code) || 0) > 0);

  const filteredApps = appsInOrgScope.filter((a) => {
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
        (a.primary_team_name || "").toLowerCase().includes(q) ||
        (a.department || "").toLowerCase().includes(q) ||
        (a.collab_team_names || []).some((c) => c.toLowerCase().includes(q)) ||
        (a.owners || []).some((o) => o.toLowerCase().includes(q))
      );
    }
    return true;
  });

  const controlSelect =
    "h-8 rounded-lg border border-slate-700 bg-slate-900 px-2.5 text-xs text-white outline-none transition focus:border-sky-500 focus:ring-2 focus:ring-sky-500/20";

  return (
    <div className="space-y-5">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-white">应用总览</h1>
          <p className="mt-1 text-xs text-slate-400">
            按组织、项目与负责人统一管理全部微服务，一键触发 CI/CD 流水线或进入独立交付工作台。
          </p>
        </div>
        {canCreateApp && (
          <button
            type="button"
            onClick={() => setShowCreate(true)}
            className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-sky-500 px-3.5 text-xs font-medium text-white transition active:scale-[0.985] hover:bg-sky-400"
          >
            <Plus className="h-3.5 w-3.5" aria-hidden="true" />
            新建应用
          </button>
        )}
      </div>

      {error && (
        <div role="alert" className="flex items-center gap-2 rounded-xl border border-rose-500/30 bg-rose-500/10 px-4 py-3 text-xs text-rose-300">
          <AlertCircle className="h-4 w-4 shrink-0" aria-hidden="true" />
          <span>{error}</span>
        </div>
      )}

      {orphanCount > 0 && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-300">
          <span className="inline-flex items-center gap-2 font-medium">
            <AlertTriangle className="h-4 w-4 shrink-0 text-rose-400" aria-hidden="true" />
            检测到 <span className="font-mono font-semibold">{orphanCount}</span> 个孤儿服务（原主责人已离职/转组），生产发布已自动拦截。
          </span>
          <Link
            href="/cmdb/orphans"
            className="inline-flex h-7 items-center rounded-lg bg-rose-600 px-3 text-[11px] font-semibold text-white transition hover:bg-rose-500"
          >
            前往认领 →
          </Link>
        </div>
      )}

      {/* Compact Metrics Strip */}
      <div className="grid grid-cols-2 gap-3.5 sm:grid-cols-4">
        <div className="kd-surface rounded-xl p-4">
          <div className="flex items-center justify-between text-xs font-medium text-slate-400">
            <span className="inline-flex items-center gap-1.5">
              <span className="h-1.5 w-1.5 rounded-full bg-blue-500" />
              纳管应用 / 项目
            </span>
            <Boxes className="h-3.5 w-3.5 text-slate-500" aria-hidden="true" />
          </div>
          <div className="kd-num mt-2.5 flex items-baseline gap-1.5 font-mono">
            <span className="text-2xl font-semibold text-white">{apps.length}</span>
            <span className="text-xs text-slate-500">/ {projects.length} 项目</span>
          </div>
        </div>

        <Link href="/itsm/tickets" className="kd-surface-interactive group rounded-xl p-4">
          <div className="flex items-center justify-between text-xs font-medium text-slate-400">
            <span className="inline-flex items-center gap-1.5">
              <span className={`h-1.5 w-1.5 rounded-full ${pendingApprovalCount > 0 ? "bg-amber-500" : "bg-emerald-500"}`} />
              待审批发布单
            </span>
            <Inbox className="h-3.5 w-3.5 text-slate-500 group-hover:text-amber-400" aria-hidden="true" />
          </div>
          <div className={`kd-num mt-2.5 font-mono text-2xl font-semibold ${pendingApprovalCount > 0 ? "text-amber-300" : "text-white"}`}>
            {pendingApprovalCount}
          </div>
        </Link>

        <Link href="/runs" className="kd-surface-interactive group rounded-xl p-4">
          <div className="flex items-center justify-between text-xs font-medium text-slate-400">
            <span className="inline-flex items-center gap-1.5">
              <span className="h-1.5 w-1.5 rounded-full bg-indigo-500" />
              CI/CD 运行记录
            </span>
            <PlayCircle className="h-3.5 w-3.5 text-slate-500 group-hover:text-sky-400" aria-hidden="true" />
          </div>
          <div className="kd-num mt-2.5 font-mono text-2xl font-semibold text-white">{runs.length}</div>
        </Link>

        <Link href="/releases" className="kd-surface-interactive group rounded-xl p-4">
          <div className="flex items-center justify-between text-xs font-medium text-slate-400">
            <span className="inline-flex items-center gap-1.5">
              <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" />
              历史发布快照
            </span>
            <Rocket className="h-3.5 w-3.5 text-slate-500 group-hover:text-emerald-400" aria-hidden="true" />
          </div>
          <div className="kd-num mt-2.5 font-mono text-2xl font-semibold text-white">{releases.length}</div>
        </Link>
      </div>

      {/* Unified Filter Toolbar */}
      <div className="kd-surface flex flex-wrap items-center justify-between gap-3 rounded-xl px-4 py-3">
        <div className="flex flex-wrap items-center gap-2">
          {departments.length > 1 && teams.length > 1 && (
            <>
              <select
                aria-label="按部门筛选"
                value={deptFilter}
                onChange={(e) => {
                  const nextDept = e.target.value;
                  setDeptFilter(nextDept);
                  setProjectFilter("all");
                  if (
                    nextDept !== "all" &&
                    teamFilter !== "all" &&
                    teamDeptMap.get(teamFilter) !== nextDept
                  ) {
                    setTeamFilter("all");
                  }
                }}
                className={controlSelect}
              >
                <option value="all">全部部门（{departments.length}）</option>
                {departments.map((d) => (
                  <option key={d} value={d}>
                    {d}
                  </option>
                ))}
              </select>

              <select
                aria-label="按小组筛选"
                value={teamFilter}
                onChange={(e) => {
                  setTeamFilter(e.target.value);
                  setProjectFilter("all");
                }}
                className={controlSelect}
              >
                <option value="all">
                  {deptFilter === "all" ? "全部小组" : `${deptFilter} · 全部小组`}
                </option>
                {visibleTeams.map((t) => (
                  <option key={t.id} value={t.id}>
                    {deptFilter === "all" ? `[${t.department}] ${t.name}` : t.name}
                  </option>
                ))}
              </select>
            </>
          )}

          <select
            aria-label="按项目筛选"
            value={projectFilter}
            onChange={(e) => setProjectFilter(e.target.value)}
            className={controlSelect}
          >
            <option value="all">全部项目（{appsInOrgScope.length}）</option>
            {visibleProjects.map((p) => (
              <option key={p.code} value={p.code}>
                {p.name}（{projectCountsInScope.get(p.code) ?? p.app_count}）
              </option>
            ))}
          </select>

          <div className="relative w-52">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" aria-hidden="true" />
            <input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="搜应用、部门或负责人…"
              className="h-8 w-full rounded-lg border border-slate-700 bg-slate-900 pr-3 pl-8 text-xs text-white placeholder:text-slate-500 outline-none transition focus:border-sky-500 focus:ring-2 focus:ring-sky-500/20"
            />
          </div>

          {departments.length > 1 && teams.length > 1 && (deptFilter !== "all" || teamFilter !== "all") && (
            <label
              className="inline-flex items-center gap-1.5 px-1 text-xs text-indigo-300"
              title="勾选后同时显示该部门/小组作为「协责组」参与共维的服务"
            >
              <input
                type="checkbox"
                checked={includeCollab}
                onChange={(e) => setIncludeCollab(e.target.checked)}
                className="h-3.5 w-3.5 accent-indigo-500"
              />
              含协责服务
            </label>
          )}

          <label className="inline-flex items-center gap-1.5 px-1 text-xs text-slate-300">
            <input
              type="checkbox"
              checked={onlyMine}
              onChange={(e) => setOnlyMine(e.target.checked)}
              className="h-3.5 w-3.5 accent-blue-600"
            />
            只看我负责的
          </label>
        </div>

        {/* View Mode Switcher */}
        <div className="inline-flex items-center gap-0.5 rounded-lg border border-slate-800 bg-slate-900/70 p-0.5">
          <button
            type="button"
            onClick={() => setViewMode("table")}
            className={`inline-flex h-7 items-center gap-1.5 rounded-md px-2.5 text-xs font-medium transition ${
              viewMode === "table"
                ? "bg-slate-800 text-white shadow-2xs"
                : "text-slate-400 hover:text-white"
            }`}
          >
            <List className="h-3.5 w-3.5" aria-hidden="true" />
            列表
          </button>
          <button
            type="button"
            onClick={() => setViewMode("cards")}
            className={`inline-flex h-7 items-center gap-1.5 rounded-md px-2.5 text-xs font-medium transition ${
              viewMode === "cards"
                ? "bg-slate-800 text-white shadow-2xs"
                : "text-slate-400 hover:text-white"
            }`}
          >
            <LayoutGrid className="h-3.5 w-3.5" aria-hidden="true" />
            卡片
          </button>
        </div>
      </div>

      {/* Loading Skeleton */}
      {loading ? (
        <div className="kd-surface animate-pulse space-y-3 rounded-xl p-5">
          {[0, 1, 2, 3, 4].map((i) => (
            <div key={i} className="kd-skeleton h-11 w-full" />
          ))}
        </div>
      ) : filteredApps.length === 0 ? (
        /* Refined Empty State */
        <div className="kd-surface flex flex-col items-center justify-center rounded-xl border-dashed py-14 text-center">
          <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-slate-800/80 text-slate-400">
            <Boxes className="h-5 w-5" aria-hidden="true" />
          </div>
          <p className="mt-3 text-sm font-medium text-white">没有匹配的应用</p>
          <p className="mt-1 text-xs text-slate-400">切换组织/项目筛选条件，或清空搜索关键词后重试。</p>
          {(search || projectFilter !== "all" || deptFilter !== "all" || teamFilter !== "all" || onlyMine) && (
            <button
              type="button"
              onClick={() => {
                setSearch("");
                setProjectFilter("all");
                setDeptFilter("all");
                setTeamFilter("all");
                setOnlyMine(false);
              }}
              className="mt-4 inline-flex h-8 items-center rounded-lg border border-slate-700 bg-slate-900 px-3.5 text-xs font-medium text-slate-200 transition hover:bg-slate-800 hover:text-white"
            >
              重置全部筛选
            </button>
          )}
        </div>
      ) : viewMode === "table" ? (
        /* High-Scannability Precision Table */
        <div className="kd-surface overflow-x-auto rounded-xl">
          <table className="w-full min-w-[780px] text-left text-xs">
            <thead>
              <tr className="border-b border-slate-800 bg-slate-900/50 text-[11px] font-medium tracking-wider text-slate-400 uppercase">
                <th className="px-5 py-3">应用与运行态</th>
                <th className="px-4 py-3">组织归属 / 负责人</th>
                <th className="px-4 py-3">开发环境 (Dev)</th>
                <th className="px-4 py-3">生产环境 (Prod)</th>
                <th className="px-5 py-3 text-right">操作</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/80">
              {filteredApps.map((app) => {
                const devEnv = app.environments.find((e) => e.code === "dev");
                const prodEnv = app.environments.find((e) => e.code === "prod");
                const latestRun = runs.find((r) => r.app_code === app.code);

                return (
                  <tr key={app.code} className="transition-colors hover:bg-slate-900/50">
                    <td className="px-5 py-3.5 align-middle">
                      <div className="flex flex-wrap items-center gap-2">
                        <Link
                          href={`/apps/${app.code}`}
                          className="text-[13px] font-semibold text-white transition hover:text-sky-400"
                        >
                          {app.name}
                        </Link>
                        {app.tier === "P0" && (
                          <span className="rounded border border-rose-500/25 bg-rose-500/10 px-1.5 py-0.25 font-mono text-[10px] font-semibold text-rose-300">
                            P0
                          </span>
                        )}
                        {app.orphan_warning && (
                          <span
                            className="inline-flex items-center gap-1 rounded border border-rose-500/30 bg-rose-500/15 px-1.5 py-0.25 text-[10px] font-semibold text-rose-300"
                            title={app.orphan_warning}
                          >
                            <AlertTriangle className="h-3 w-3" aria-hidden="true" />
                            待认领
                          </span>
                        )}
                      </div>
                      <div className="mt-1 flex flex-wrap items-center gap-2 font-mono text-[11px] text-slate-500">
                        <span>{app.code}</span>
                        <span>·</span>
                        <span>{app.dockerfile?.stack || "dockerfile"}</span>
                        {latestRun && (
                          <>
                            <span>·</span>
                            <Link
                              href={`/runs/${latestRun.id}`}
                              className="inline-flex items-center gap-1 text-sky-400 hover:underline"
                            >
                              Run #{latestRun.run_number}
                            </Link>
                            <StatusBadge status={latestRun.status} />
                          </>
                        )}
                      </div>
                    </td>

                    <td className="px-4 py-3.5 align-middle">
                      <div className="flex flex-wrap items-center gap-1.5">
                        {app.department && (
                          <span className="text-[11px] text-slate-400">{app.department} /</span>
                        )}
                        <span className="font-medium text-slate-200">
                          {app.primary_team_name || app.project_name || app.project_code}
                        </span>
                        {(app.collab_team_names?.length || 0) > 0 && (
                          <span
                            className="rounded border border-indigo-500/20 bg-indigo-500/10 px-1.5 py-0.25 text-[10px] text-indigo-300"
                            title={`协责组：${app.collab_team_names?.join("、")}`}
                          >
                            协责 {app.collab_team_names?.[0]}
                            {(app.collab_team_names?.length || 0) > 1
                              ? ` +${(app.collab_team_names?.length || 0) - 1}`
                              : ""}
                          </span>
                        )}
                      </div>
                      <div className="mt-1 text-[11px] text-slate-400">
                        主：{app.primary_owner || app.owners?.[0] || "—"}
                        {app.backup_owner ? ` · 备：${app.backup_owner}` : ""}
                      </div>
                    </td>

                    <td className="px-4 py-3.5 align-middle">
                      {devEnv ? (
                        <div>
                          <span
                            className="inline-flex items-center gap-1.5 rounded-md border border-emerald-500/20 bg-emerald-500/10 px-2 py-0.5 font-mono text-[11px] font-medium text-emerald-300"
                            title={devEnv.current_image}
                          >
                            <span className="h-1.5 w-1.5 rounded-full bg-emerald-400" />
                            {shortImageTag(devEnv.current_image)}
                          </span>
                          <div className="mt-1 font-mono text-[11px] text-slate-500">
                            {STRATEGY_META[devEnv.strategy]?.short} · {devEnv.replicas} 副本
                          </div>
                        </div>
                      ) : (
                        <span className="text-slate-500">—</span>
                      )}
                    </td>

                    <td className="px-4 py-3.5 align-middle">
                      {prodEnv ? (
                        <div>
                          <span
                            className="inline-flex items-center gap-1.5 rounded-md border border-emerald-500/20 bg-emerald-500/10 px-2 py-0.5 font-mono text-[11px] font-medium text-emerald-300"
                            title={prodEnv.current_image}
                          >
                            <span className="h-1.5 w-1.5 rounded-full bg-emerald-400" />
                            {shortImageTag(prodEnv.current_image)}
                          </span>
                          <div className="mt-1 font-mono text-[11px] text-slate-500">
                            {STRATEGY_META[prodEnv.strategy]?.short}
                            {prodEnv.strategy === "blue_green" ? ` (${prodEnv.active_color})` : ""} ·{" "}
                            {prodEnv.replicas} 副本
                          </div>
                        </div>
                      ) : (
                        <span className="text-slate-500">—</span>
                      )}
                    </td>

                    <td className="px-5 py-3.5 text-right align-middle whitespace-nowrap">
                      <div className="inline-flex items-center gap-1.5">
                        <button
                          type="button"
                          onClick={() => setTriggerApp(app)}
                          className="inline-flex h-7 items-center gap-1 rounded-lg border border-slate-700 bg-slate-900/60 px-2.5 text-xs font-medium text-slate-300 transition hover:border-slate-600 hover:bg-slate-800 hover:text-white"
                        >
                          <Play className="h-3 w-3" aria-hidden="true" />
                          运行
                        </button>
                        <Link
                          href={`/apps/${app.code}`}
                          className="inline-flex h-7 items-center gap-1 rounded-lg border border-sky-500/30 bg-sky-500/10 px-2.5 text-xs font-medium text-sky-300 transition hover:bg-sky-500 hover:text-white"
                        >
                          工作台
                          <ArrowRight className="h-3 w-3" aria-hidden="true" />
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
        /* Refined Bento Card Grid */
        <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
          {filteredApps.map((app) => {
            const devEnv = app.environments.find((e) => e.code === "dev");
            const prodEnv = app.environments.find((e) => e.code === "prod");
            return (
              <div
                key={app.code}
                className="kd-surface-interactive flex flex-col justify-between rounded-xl p-5"
              >
                <div>
                  <div className="flex flex-wrap items-center gap-2">
                    <Link
                      href={`/apps/${app.code}`}
                      className="text-[15px] font-semibold tracking-tight text-white transition hover:text-sky-400"
                    >
                      {app.name}
                    </Link>
                    {app.tier === "P0" && (
                      <span className="rounded border border-rose-500/25 bg-rose-500/10 px-1.5 py-0.25 font-mono text-[10px] font-semibold text-rose-300">
                        P0
                      </span>
                    )}
                    {app.orphan_warning && (
                      <span
                        className="inline-flex items-center gap-1 rounded bg-rose-500/15 px-1.5 py-0.25 text-[10px] font-semibold text-rose-300"
                        title={app.orphan_warning}
                      >
                        <AlertTriangle className="h-3 w-3" aria-hidden="true" />
                        待认领
                      </span>
                    )}
                  </div>
                  <div className="mt-1 flex flex-wrap items-center gap-1.5 text-xs text-slate-400">
                    <span className="font-mono text-[11px]">{app.code}</span>
                    <span>·</span>
                    <span>{app.primary_team_name || app.project_name}</span>
                    {(app.collab_team_names?.length || 0) > 0 && (
                      <span className="rounded bg-indigo-500/10 px-1.5 py-0.25 text-[10px] text-indigo-300">
                        +{app.collab_team_names?.length} 协责
                      </span>
                    )}
                  </div>

                  <div className="mt-4 space-y-2 rounded-lg border border-slate-800 bg-slate-900/50 p-3 text-xs">
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-[11px] font-medium text-slate-400">Dev</span>
                      <span className="truncate font-mono text-[11px] font-medium text-emerald-300">
                        {shortImageTag(devEnv?.current_image || "—")}
                      </span>
                    </div>
                    <div className="flex items-center justify-between gap-2 border-t border-slate-800/80 pt-2">
                      <span className="text-[11px] font-medium text-slate-400">Prod</span>
                      <span className="truncate font-mono text-[11px] font-medium text-emerald-300">
                        {shortImageTag(prodEnv?.current_image || "—")}
                      </span>
                    </div>
                  </div>
                </div>

                <div className="mt-4 flex items-center justify-between border-t border-slate-800/80 pt-3 text-xs">
                  <span className="truncate text-[11px] text-slate-400">
                    主：{app.primary_owner || app.owners?.[0] || "—"}
                    {app.backup_owner ? ` · 备：${app.backup_owner}` : ""}
                  </span>
                  <div className="flex shrink-0 items-center gap-2">
                    <button
                      type="button"
                      onClick={() => setTriggerApp(app)}
                      className="text-slate-400 transition hover:text-white"
                    >
                      运行
                    </button>
                    <Link
                      href={`/apps/${app.code}`}
                      className="font-medium text-sky-400 transition hover:underline"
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
        open={showCreate && canCreateApp}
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
