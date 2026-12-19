"use client";

import React, { useEffect, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import {
  AlertCircle,
  ArrowRight,
  FolderKanban,
  GitBranch,
  Layers,
  Package,
  Play,
  Plus,
  Rocket,
  Search,
  Server,
  ShieldCheck,
  User,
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
import { useGovernance } from "@/components/UserContext";

export default function AppsOverviewPage() {
  const router = useRouter();
  const { currentUser, actorHeaders, pendingApprovalCount, refreshGovernance } = useGovernance();
  const [apps, setApps] = useState<AppSummary[]>([]);
  const [projects, setProjects] = useState<Project[]>([]);
  const [runs, setRuns] = useState<PipelineRun[]>([]);
  const [releases, setReleases] = useState<ReleaseRecord[]>([]);
  const [projectFilter, setProjectFilter] = useState<string>("all");
  const [onlyMine, setOnlyMine] = useState<boolean>(false);
  const [search, setSearch] = useState("");
  const [triggering, setTriggering] = useState<string>("");
  const [showCreate, setShowCreate] = useState(false);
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

  const handleQuickRun = async (app: AppSummary) => {
    setTriggering(app.code);
    setError("");
    try {
      const prod = app.environments.find((e) => e.code === "prod");
      const res = await fetch(`${API_BASE}/apps/${app.code}/runs`, {
        method: "POST",
        headers: { "Content-Type": "application/json", ...actorHeaders() },
        body: JSON.stringify({
          branch: app.default_branch || "main",
          strategy: prod?.strategy || "blue_green",
        }),
      });
      const data = await res.json();
      if (!res.ok) {
        setError(data.error || "触发流水线失败");
        await refreshGovernance();
        return;
      }
      if (data.id) {
        await refreshGovernance();
        router.push(`/runs/${data.id}`);
      }
    } finally {
      setTriggering("");
    }
  };

  const filteredApps = apps.filter((a) => {
    if (projectFilter !== "all" && a.project_code !== projectFilter) return false;
    if (onlyMine && currentUser) {
      const isOwner = (a.owners || []).includes(currentUser.display_name);
      if (!isOwner) return false;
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

  const totalEnvs = apps.reduce((sum, a) => sum + (a.environments?.length || 0), 0);

  return (
    <div className="space-y-6">
      {/* Page Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-white">应用总览</h1>
          <p className="mt-1 text-xs text-slate-400">
            按「业务线项目 → 服务等级与负责人 → 环境」分层治理，支持 500+ 微服务快速筛选与受控发布。
          </p>
        </div>
        <button
          onClick={() => setShowCreate(true)}
          className="inline-flex items-center gap-2 rounded-xl bg-sky-500 px-4 py-2.5 text-xs font-semibold text-slate-950 shadow-lg shadow-sky-500/15 transition hover:bg-sky-400"
        >
          <Plus className="h-4 w-4" />
          新建 K8s 应用
        </button>
      </div>

      {error && (
        <div className="flex items-center gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-4 py-3 text-xs text-rose-200">
          <AlertCircle className="h-4 w-4 shrink-0" />
          {error}
        </div>
      )}

      {/* Top KPI Cards */}
      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-4">
          <div className="flex items-center justify-between text-xs text-slate-400">
            <span>业务线项目 / 应用</span>
            <Layers className="h-4 w-4 text-sky-400" />
          </div>
          <div className="mt-2 text-2xl font-bold text-white">
            {projects.length} <span className="text-sm font-normal text-slate-400">项目 ·</span>{" "}
            {apps.length} <span className="text-sm font-normal text-slate-400">应用</span>
          </div>
          <div className="mt-1 text-[11px] text-slate-500">
            <Link href="/governance/projects" className="text-sky-400 hover:underline">
              管理项目空间与负责人 →
            </Link>
          </div>
        </div>
        <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-4">
          <div className="flex items-center justify-between text-xs text-slate-400">
            <span>待处理生产审批</span>
            <ShieldCheck className="h-4 w-4 text-amber-400" />
          </div>
          <div className="mt-2 text-2xl font-bold text-white">{pendingApprovalCount}</div>
          <div className="mt-1 text-[11px] text-slate-500">
            <Link href="/approvals" className="text-amber-300 hover:underline">
              前往审批中心处理 →
            </Link>
          </div>
        </div>
        <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-4">
          <div className="flex items-center justify-between text-xs text-slate-400">
            <span>在线 K8s 环境</span>
            <Server className="h-4 w-4 text-emerald-400" />
          </div>
          <div className="mt-2 text-2xl font-bold text-white">{totalEnvs}</div>
          <div className="mt-1 text-[11px] text-emerald-400">全部环境受 RBAC 与并发锁保护</div>
        </div>
        <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-4">
          <div className="flex items-center justify-between text-xs text-slate-400">
            <span>历史发布快照</span>
            <Rocket className="h-4 w-4 text-indigo-400" />
          </div>
          <div className="mt-2 text-2xl font-bold text-white">{releases.length}</div>
          <div className="mt-1 text-[11px] text-slate-500">
            <Link href="/releases" className="text-sky-400 hover:underline">
              查看发布单与一键回滚 →
            </Link>
          </div>
        </div>
      </div>

      {/* Project Pills + Search + Only Mine */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-slate-800 bg-[#0f1629] p-3.5">
        <div className="flex flex-wrap items-center gap-1.5">
          <button
            onClick={() => setProjectFilter("all")}
            className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-medium transition ${
              projectFilter === "all"
                ? "bg-sky-500 text-slate-950"
                : "bg-slate-900 text-slate-300 hover:text-white"
            }`}
          >
            <FolderKanban className="h-3.5 w-3.5" />
            全部项目 ({apps.length})
          </button>
          {projects.map((p) => (
            <button
              key={p.code}
              onClick={() => setProjectFilter(p.code)}
              className={`rounded-lg px-3 py-1.5 text-xs font-medium transition ${
                projectFilter === p.code
                  ? "bg-sky-500 text-slate-950"
                  : "bg-slate-900 text-slate-300 hover:text-white"
              }`}
            >
              {p.name} ({p.app_count})
            </button>
          ))}
        </div>

        <div className="flex flex-wrap items-center gap-3">
          <label className="inline-flex cursor-pointer items-center gap-1.5 text-xs text-slate-300">
            <input
              type="checkbox"
              checked={onlyMine}
              onChange={(e) => setOnlyMine(e.target.checked)}
              className="h-3.5 w-3.5 accent-sky-500"
            />
            只看我负责的（{currentUser?.display_name || "张伟"}）
          </label>
          <div className="relative w-56">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" />
            <input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="搜应用名、标识或负责人..."
              className="w-full rounded-lg border border-slate-700 bg-slate-900 py-1.5 pl-8 pr-3 text-xs text-white placeholder:text-slate-500 focus:border-sky-500 focus:outline-none"
            />
          </div>
        </div>
      </div>

      {/* App Cards Grid */}
      {filteredApps.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-slate-800 bg-[#0f1629] py-14 text-center text-xs text-slate-400">
          当前筛选条件下没有匹配的应用，试试切换到「全部项目」或取消勾选「只看我负责的」。
        </div>
      ) : (
        <div className="grid gap-5 lg:grid-cols-2">
          {filteredApps.map((app) => {
            const latestRun = runs.find((r) => r.app_code === app.code);
            return (
              <div
                key={app.code}
                className="group flex flex-col justify-between rounded-2xl border border-slate-800 bg-[#0f1629] p-5 shadow-xl transition hover:border-sky-500/50"
              >
                <div>
                  <div className="flex items-start justify-between gap-3">
                    <div>
                      <div className="flex flex-wrap items-center gap-2">
                        <Link
                          href={`/apps/${app.code}`}
                          className="text-lg font-semibold text-white transition group-hover:text-sky-300"
                        >
                          {app.name}
                        </Link>
                        <span className="rounded-md bg-slate-800 px-2 py-0.5 font-mono text-xs text-sky-300">
                          {app.code}
                        </span>
                        <span
                          className={`rounded-md px-1.5 py-0.5 font-mono text-[11px] font-semibold ${
                            app.tier === "P0"
                              ? "border border-rose-500/30 bg-rose-500/15 text-rose-300"
                              : "border border-slate-700 bg-slate-800 text-slate-300"
                          }`}
                        >
                          {app.tier || "P1"}
                        </span>
                      </div>
                      <div className="mt-1.5 flex flex-wrap items-center gap-3 text-xs text-slate-400">
                        <span className="inline-flex items-center gap-1 text-indigo-300">
                          <FolderKanban className="h-3.5 w-3.5" /> {app.project_name || app.project_code}
                        </span>
                        <span className="inline-flex items-center gap-1">
                          <User className="h-3.5 w-3.5" /> 负责人：{(app.owners || []).join("、") || "未指定"}
                        </span>
                        <span className="inline-flex items-center gap-1">
                          <GitBranch className="h-3.5 w-3.5" /> {app.default_branch}
                        </span>
                      </div>
                      <div className="mt-1.5 flex flex-wrap items-center gap-2 text-[11px] text-slate-400">
                        <span className="inline-flex items-center gap-1">
                          <Package className="h-3 w-3" /> {app.registry_type}
                        </span>
                        <span className="rounded bg-emerald-500/10 px-1.5 py-0.5 text-emerald-300">
                          {app.dockerfile?.mode === "template"
                            ? `模板: ${app.dockerfile.stack}`
                            : "仓库 Dockerfile"}
                        </span>
                        <span className="rounded bg-amber-500/10 px-1.5 py-0.5 text-amber-300">
                          生产审批：{app.approval_policy?.mode === "all" ? "会签 (AND)" : "或签 (OR)"}
                          {app.approval_policy?.forbid_self_approve ? " · 禁自审" : ""}
                        </span>
                      </div>
                    </div>
                    {latestRun && (
                      <Link
                        href={`/runs/${latestRun.id}`}
                        className="shrink-0 rounded-full border border-slate-700 bg-slate-900 px-2.5 py-1 font-mono text-[11px] text-slate-300 hover:border-sky-500 hover:text-sky-300"
                      >
                        Run #{latestRun.run_number} · {latestRun.status}
                      </Link>
                    )}
                  </div>

                  {/* Environments strip */}
                  <div className="mt-4 grid gap-2.5 sm:grid-cols-2">
                    {app.environments.map((env) => (
                      <div
                        key={env.code}
                        className="rounded-xl border border-slate-800/90 bg-slate-900/60 p-3"
                      >
                        <div className="flex items-center justify-between text-xs">
                          <span className="font-medium text-white">{env.name}</span>
                          <span className="rounded-full border border-indigo-500/30 bg-indigo-500/10 px-2 py-0.5 text-[10px] text-indigo-300">
                            {STRATEGY_META[env.strategy]?.short}
                            {env.strategy === "blue_green" ? ` · ${env.active_color}` : ""}
                          </span>
                        </div>
                        <div className="mt-1.5 truncate font-mono text-[11px] text-emerald-300">
                          {env.current_image}
                        </div>
                        <div className="mt-1 text-[11px] text-slate-500">
                          {env.namespace} · {env.replicas} 副本
                        </div>
                      </div>
                    ))}
                  </div>
                </div>

                {/* Card Footer Actions */}
                <div className="mt-5 flex items-center justify-between border-t border-slate-800/80 pt-4">
                  <button
                    onClick={() => handleQuickRun(app)}
                    disabled={triggering === app.code}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-sky-500/15 px-3 py-1.5 text-xs font-medium text-sky-300 transition hover:bg-sky-500 hover:text-slate-950 disabled:opacity-50"
                  >
                    <Play className="h-3.5 w-3.5" />
                    {triggering === app.code ? "正在启动..." : "一键触发 CI/CD"}
                  </button>
                  <Link
                    href={`/apps/${app.code}`}
                    className="inline-flex items-center gap-1 text-xs font-medium text-slate-300 transition hover:text-sky-300"
                  >
                    进入应用工作台
                    <ArrowRight className="h-3.5 w-3.5" />
                  </Link>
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
    </div>
  );
}
