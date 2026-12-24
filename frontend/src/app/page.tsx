"use client";

import Link from "next/link";
import {
  Activity,
  AlertTriangle,
  ArrowUpRight,
  Boxes,
  CheckCircle2,
  ChevronRight,
  GitFork,
  Inbox,
  Lock,
  Rocket,
  Server,
} from "lucide-react";
import { Heading, LoadState, useWorkspaceData } from "@/components/WorkspaceData";
import { useGovernance } from "@/components/UserContext";
import StatusBadge from "@/components/ui/StatusBadge";
import { STRATEGY_META, type AppSummary, type ClusterConfig, type ReleaseRecord } from "@/lib/types";

type Service = Pick<AppSummary, "code" | "name"> & { latest_run_status?: string };
type Cluster = Pick<ClusterConfig, "id" | "name" | "status"> & {
  cpu_usage_percent?: number;
  memory_usage_percent?: number;
  cpu_request_pct?: number;
  memory_request_pct?: number;
};

interface Summary {
  my_app_count?: number;
  pending_ticket_count?: number;
  active_release_count?: number;
  healthy_cluster_count?: number;
  orphan_count?: number;
  freeze?: { enabled: boolean; reason: string };
  my_apps?: Service[];
  recent_releases?: ReleaseRecord[];
  pending_tickets?: {
    ticket_id: string;
    workflow_instance_id?: number;
    title: string;
    status: string;
  }[];
  clusters?: Cluster[];
  clusters_health?: Cluster[];
  active_runs?: { id: number; app_code: string; status: string }[];
  governance_alerts?: { freeze: Summary["freeze"]; orphan_count: number; active_swimlane_count: number };
}

export default function Page() {
  const summary = useWorkspaceData<Summary>("dashboard/summary");
  return (
    <div className="space-y-6">
      <Heading
        title="运维工作台"
        subtitle="实时掌握核心服务交付状态、待办审批工单与 Kubernetes 集群资源水位。"
      >
        <div className="flex flex-wrap items-center gap-2">
          <Link
            href="/apps"
            className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-slate-800 bg-slate-900/60 px-3 text-xs font-medium text-slate-300 transition hover:border-slate-700 hover:text-white"
          >
            <Boxes className="h-3.5 w-3.5" aria-hidden="true" />
            应用总览
          </Link>
          <Link
            href="/clusters"
            className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-slate-800 bg-slate-900/60 px-3 text-xs font-medium text-slate-300 transition hover:border-slate-700 hover:text-white"
          >
            <Server className="h-3.5 w-3.5" aria-hidden="true" />
            集群控制台
          </Link>
        </div>
      </Heading>

      {summary.missing ? (
        <LegacyDashboard />
      ) : summary.error ? (
        <LoadState error={summary.error} loaded={false} />
      ) : !summary.data ? (
        <DashboardSkeleton />
      ) : (
        <SummaryDashboard summary={summary.data} />
      )}
    </div>
  );
}

function DashboardSkeleton() {
  return (
    <div className="space-y-5" role="status" aria-label="正在加载工作台数据">
      <div className="grid grid-cols-2 gap-3.5 lg:grid-cols-4">
        {[0, 1, 2, 3].map((idx) => (
          <div key={idx} className="kd-surface animate-pulse space-y-3 rounded-xl p-4">
            <div className="kd-skeleton h-3 w-20" />
            <div className="kd-skeleton h-7 w-14" />
            <div className="kd-skeleton h-2.5 w-24" />
          </div>
        ))}
      </div>
      <div className="grid gap-5 xl:grid-cols-[3fr_2fr]">
        <div className="kd-surface animate-pulse space-y-3 rounded-xl p-5">
          <div className="kd-skeleton h-4 w-32" />
          {[0, 1, 2, 3].map((i) => (
            <div key={i} className="kd-skeleton h-10 w-full" />
          ))}
        </div>
        <div className="kd-surface animate-pulse space-y-3 rounded-xl p-5">
          <div className="kd-skeleton h-4 w-28" />
          {[0, 1, 2].map((i) => (
            <div key={i} className="kd-skeleton h-12 w-full" />
          ))}
        </div>
      </div>
    </div>
  );
}

function ownsApp(app: AppSummary, username?: string, name?: string) {
  return [app.primary_owner, app.backup_owner, ...(app.owners || [])].some(
    (owner) => !!owner && (owner === username || owner === name),
  );
}

function SummaryDashboard({ summary }: { summary: Summary }) {
  const { currentUser } = useGovernance();
  const inventory = useWorkspaceData<{ apps: AppSummary[] }>("apps");
  const count =
    summary.my_app_count ??
    inventory.data?.apps?.filter((app) => ownsApp(app, currentUser?.username, currentUser?.display_name)).length;
  return <Dashboard summary={{ ...summary, my_app_count: count }} />;
}

function LegacyDashboard() {
  const { currentUser, pendingApprovalCount, freeze } = useGovernance();
  const apps = useWorkspaceData<{ apps: AppSummary[] }>("apps");
  const releases = useWorkspaceData<{ releases: ReleaseRecord[] }>("releases");
  const clusters = useWorkspaceData<{ clusters: Cluster[] }>("clusters");
  const mine = apps.data?.apps?.filter((app) => ownsApp(app, currentUser?.username, currentUser?.display_name));
  const error = apps.error || releases.error || clusters.error;
  const loaded = !!apps.data && !!releases.data && !!clusters.data;
  if (error) return <LoadState error={error} loaded={false} />;
  if (!loaded) return <DashboardSkeleton />;
  return (
    <Dashboard
      summary={{
        my_apps: mine,
        my_app_count: mine?.length,
        pending_ticket_count: pendingApprovalCount,
        freeze: freeze || undefined,
        clusters: clusters.data?.clusters,
        recent_releases: releases.data?.releases,
        orphan_count: apps.data?.apps?.filter((app) => app.orphan_warning).length,
      }}
    />
  );
}

function Dashboard({ summary }: { summary: Summary }) {
  const clusters = summary.clusters_health || summary.clusters || [];
  const freeze = summary.governance_alerts?.freeze || summary.freeze;
  const orphanCount = summary.governance_alerts?.orphan_count ?? summary.orphan_count ?? 0;
  const activeSwimlanes = summary.governance_alerts?.active_swimlane_count ?? 0;
  const activeReleases = summary.recent_releases?.filter((release) =>
    [
      "running",
      "pending",
      "progressing",
      "deploying",
      "canary",
      "waiting_promote",
      "deploying_preview",
      "waiting_cutover",
      "cutover_done",
    ].includes(release.status),
  );
  const pendingCount = summary.pending_ticket_count ?? summary.pending_tickets?.length ?? 0;
  const healthyClusterCount =
    summary.healthy_cluster_count ?? clusters.filter((cluster) => cluster.status === "connected").length;
  const activeReleaseCount = summary.active_release_count ?? activeReleases?.length ?? 0;

  const kpis = [
    {
      label: "我的核心服务",
      value: summary.my_app_count ?? summary.my_apps?.length ?? "—",
      caption: "当前账号主责 / 备份",
      href: "/apps",
      dot: "bg-blue-500",
      icon: Boxes,
    },
    {
      label: "待我审批工单",
      value: pendingCount,
      caption: pendingCount > 0 ? "需及时处理审批放行" : "审批队列已清空",
      href: "/itsm/tickets",
      dot: pendingCount > 0 ? "bg-amber-500" : "bg-emerald-500",
      icon: Inbox,
    },
    {
      label: "活跃发布与灰度",
      value: activeReleaseCount,
      caption: `${summary.recent_releases?.length ?? 0} 条近期发布快照`,
      href: "/releases",
      dot: activeReleaseCount > 0 ? "bg-indigo-500" : "bg-slate-500",
      icon: Rocket,
    },
    {
      label: "健康纳管集群",
      value: `${healthyClusterCount}/${clusters.length || 0}`,
      caption: clusters.length > 0 ? "Kubernetes API 连通态" : "尚未接入集群",
      href: "/clusters",
      dot: healthyClusterCount > 0 ? "bg-emerald-500" : "bg-amber-500",
      icon: Server,
    },
  ];

  return (
    <div className="space-y-5">
      {/* Governance Callout Strip */}
      {(freeze?.enabled || orphanCount > 0 || activeSwimlanes > 0) && (
        <div className="flex flex-wrap gap-2.5">
          {freeze?.enabled && (
            <Link
              href="/itsm/freeze"
              className="flex flex-1 min-w-[260px] items-center justify-between gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-300 transition hover:border-rose-500/50"
            >
              <span className="inline-flex items-center gap-2 font-medium">
                <Lock className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                生产封网生效中：{freeze.reason}
              </span>
              <ChevronRight className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
            </Link>
          )}
          {orphanCount > 0 && (
            <Link
              href="/cmdb/orphans"
              className="flex flex-1 min-w-[240px] items-center justify-between gap-3 rounded-xl border border-amber-500/30 bg-amber-500/10 px-4 py-2.5 text-xs text-amber-300 transition hover:border-amber-500/50"
            >
              <span className="inline-flex items-center gap-2 font-medium">
                <AlertTriangle className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                <span className="font-mono font-semibold">{orphanCount}</span> 个无主资产待认领
              </span>
              <ChevronRight className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
            </Link>
          )}
          {activeSwimlanes > 0 && (
            <Link
              href="/swimlanes"
              className="flex items-center justify-between gap-3 rounded-xl border border-sky-500/30 bg-sky-500/10 px-4 py-2.5 text-xs text-sky-300 transition hover:border-sky-500/50"
            >
              <span className="inline-flex items-center gap-2 font-medium">
                <GitFork className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                <span className="font-mono font-semibold">{activeSwimlanes}</span> 条活跃特性泳道
              </span>
              <ChevronRight className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
            </Link>
          )}
        </div>
      )}

      {/* Top KPI Bento Strip */}
      <section aria-label="关键运行指标" className="grid grid-cols-2 gap-3.5 lg:grid-cols-4">
        {kpis.map(({ label, value, caption, href, dot, icon: Icon }) => (
          <Link
            key={href}
            href={href}
            className="kd-surface-interactive group flex flex-col justify-between rounded-xl p-4"
          >
            <div className="flex items-center justify-between gap-2">
              <span className="inline-flex items-center gap-2 text-xs font-medium text-slate-400">
                <span className={`h-1.5 w-1.5 rounded-full ${dot}`} aria-hidden="true" />
                {label}
              </span>
              <Icon className="h-4 w-4 text-slate-500 transition-colors group-hover:text-sky-400" aria-hidden="true" />
            </div>
            <div className="mt-3 flex items-baseline justify-between gap-2">
              <span className="kd-num font-mono text-2xl font-semibold tracking-tight text-white">
                {value}
              </span>
              <ArrowUpRight className="h-3.5 w-3.5 text-slate-500 opacity-0 transition group-hover:opacity-100 group-hover:text-sky-400" aria-hidden="true" />
            </div>
            <p className="mt-1.5 truncate text-[11px] text-slate-500">{caption}</p>
          </Link>
        ))}
      </section>

      {/* Golden-Ratio 2-Column Operations Bento */}
      <div className="grid gap-5 xl:grid-cols-[3fr_2fr]">
        {/* Left Column: Core Services + Recent Releases */}
        <div className="space-y-5">
          <BentoCard
            title="我的核心服务"
            eyebrow="Services"
            count={summary.my_apps?.length}
            actionHref="/apps"
            actionLabel="全部应用"
          >
            {!summary.my_apps?.length ? (
              <EmptyState
                icon={Boxes}
                text="当前账号尚未关联主责或备份服务"
                ctaLabel="前往应用总览"
                ctaHref="/apps"
              />
            ) : (
              <div className="divide-y divide-slate-800/80">
                {summary.my_apps.slice(0, 8).map((app) => {
                  const activeRel = activeReleases?.find((r) => r.app_code === app.code);
                  const activeRun = summary.active_runs?.find((r) => r.app_code === app.code);
                  return (
                    <div
                      key={app.code}
                      className="flex flex-wrap items-center justify-between gap-3 py-3 text-xs transition-colors first:pt-1 last:pb-1"
                    >
                      <div className="flex min-w-0 items-center gap-2.5">
                        <Link
                          href={`/apps/${encodeURIComponent(app.code)}`}
                          className="truncate text-[13px] font-medium text-white transition hover:text-sky-400"
                        >
                          {app.name}
                        </Link>
                        <span className="shrink-0 rounded-md border border-slate-800 bg-slate-900/70 px-1.5 py-0.5 font-mono text-[11px] text-slate-400">
                          {app.code}
                        </span>
                      </div>
                      <div className="flex flex-wrap items-center gap-2">
                        {app.latest_run_status ? (
                          <StatusBadge status={app.latest_run_status} />
                        ) : (
                          <span className="text-[11px] text-slate-500">暂无运行</span>
                        )}
                        {activeRel && (
                          <Link
                            href={`/releases/${activeRel.id}`}
                            className="rounded-md border border-sky-500/30 bg-sky-500/10 px-2 py-0.5 font-medium text-sky-300 transition hover:bg-sky-500/20"
                          >
                            {activeRel.strategy === "canary" ? "查看灰度" : "查看发布"}
                          </Link>
                        )}
                        {activeRun && (
                          <Link
                            href={`/runs/${activeRun.id}`}
                            className="rounded-md border border-slate-700 bg-slate-900 px-2 py-0.5 font-mono text-[11px] text-slate-300 transition hover:border-slate-600 hover:text-white"
                          >
                            Run #{activeRun.id}
                          </Link>
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </BentoCard>

          <BentoCard
            title="最近发布与灰度"
            eyebrow="Releases"
            count={summary.recent_releases?.length}
            actionHref="/releases"
            actionLabel="发布历史"
          >
            {!summary.recent_releases?.length ? (
              <EmptyState
                icon={Rocket}
                text="暂无近期发布记录，触发流水线或直接部署镜像后将实时追踪。"
                ctaLabel="前往应用总览"
                ctaHref="/apps"
              />
            ) : (
              <div className="divide-y divide-slate-800/80">
                {summary.recent_releases.slice(0, 7).map((release) => (
                  <Link
                    key={release.id}
                    href={`/releases/${release.id}`}
                    className="group flex flex-wrap items-center justify-between gap-3 py-3 text-xs transition-colors first:pt-1 last:pb-1"
                  >
                    <div className="flex min-w-0 items-center gap-2.5">
                      <span className="font-mono text-xs font-semibold text-slate-400">#{release.id}</span>
                      <span className="truncate font-mono text-[13px] font-medium text-white transition group-hover:text-sky-400">
                        {release.app_code}
                      </span>
                      {release.environment && (
                        <span className="rounded-md border border-slate-800 bg-slate-900/70 px-1.5 py-0.5 font-mono text-[10px] uppercase text-slate-400">
                          {release.environment}
                        </span>
                      )}
                      {release.strategy && (
                        <span className="hidden rounded-md bg-indigo-500/10 px-1.5 py-0.5 text-[10px] text-indigo-300 sm:inline-block">
                          {STRATEGY_META[release.strategy]?.short || release.strategy}
                        </span>
                      )}
                    </div>
                    <div className="flex items-center gap-2">
                      <StatusBadge
                        status={release.canary_state === "waiting_promote" ? "waiting_promote" : release.status}
                        weight={release.canary_weight}
                      />
                      <ChevronRight className="h-3.5 w-3.5 text-slate-500 transition group-hover:translate-x-0.5 group-hover:text-slate-300" aria-hidden="true" />
                    </div>
                  </Link>
                ))}
              </div>
            )}
          </BentoCard>
        </div>

        {/* Right Column: Pending Tickets + Cluster Health Waterline */}
        <div className="space-y-5">
          <BentoCard
            title="待办审批工单"
            eyebrow="ITSM Queue"
            count={summary.pending_tickets?.length}
            actionHref="/itsm/tickets"
            actionLabel="统一工单池"
          >
            {!summary.pending_tickets?.length ? (
              <EmptyState
                icon={CheckCircle2}
                text="当前无待审批工单，所有变更请求均已处理完毕。"
                ctaLabel="查看全部工单"
                ctaHref="/itsm/tickets"
              />
            ) : (
              <div className="divide-y divide-slate-800/80">
                {summary.pending_tickets.slice(0, 6).map((ticket) => (
                  <Link
                    key={ticket.ticket_id}
                    href={
                      ticket.workflow_instance_id
                        ? `/itsm/tickets/${ticket.workflow_instance_id}`
                        : `/itsm/tickets#ticket-${encodeURIComponent(ticket.ticket_id)}`
                    }
                    className="group flex items-center justify-between gap-3 py-3 text-xs first:pt-1 last:pb-1"
                  >
                    <div className="min-w-0 flex-1">
                      <p className="truncate text-[13px] font-medium text-white transition group-hover:text-sky-400">
                        {ticket.title || ticket.ticket_id}
                      </p>
                      <p className="mt-0.5 font-mono text-[11px] text-slate-500">#{ticket.ticket_id}</p>
                    </div>
                    <div className="flex shrink-0 items-center gap-2">
                      <StatusBadge status={ticket.status} />
                      <ChevronRight className="h-3.5 w-3.5 text-slate-500 transition group-hover:translate-x-0.5" aria-hidden="true" />
                    </div>
                  </Link>
                ))}
              </div>
            )}
          </BentoCard>

          <BentoCard
            title="集群健康水位"
            eyebrow="Infrastructure"
            count={clusters.length}
            actionHref="/clusters"
            actionLabel="集群管理"
          >
            {!clusters.length ? (
              <EmptyState
                icon={Server}
                text="尚未接入 Kubernetes 集群，接入后可实时查看节点与资源水位。"
                ctaLabel="接入 K8s 集群"
                ctaHref="/clusters"
              />
            ) : (
              <div className="divide-y divide-slate-800/80">
                {clusters.slice(0, 6).map((cluster) => {
                  const connected = cluster.status === "connected";
                  const hasLive = cluster.cpu_usage_percent != null && cluster.memory_usage_percent != null;
                  const hasReq = cluster.cpu_request_pct != null && cluster.memory_request_pct != null;
                  const cpuPct = hasLive ? cluster.cpu_usage_percent! : hasReq ? cluster.cpu_request_pct! : null;
                  const memPct = hasLive ? cluster.memory_usage_percent! : hasReq ? cluster.memory_request_pct! : null;

                  return (
                    <Link
                      key={cluster.id}
                      href={`/clusters/${cluster.id}`}
                      className="group block py-3.5 first:pt-1 last:pb-1"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex min-w-0 items-center gap-2">
                          <span
                            className={`h-2 w-2 shrink-0 rounded-full ${
                              connected ? "bg-emerald-500" : "bg-amber-500"
                            }`}
                          />
                          <span className="truncate font-mono text-[13px] font-medium text-white transition group-hover:text-sky-400">
                            {cluster.name}
                          </span>
                        </div>
                        <span className="shrink-0 text-[11px] text-slate-500">
                          {hasLive ? "实时 Usage" : hasReq ? "配额 Request" : connected ? "已连通" : "待验证"}
                        </span>
                      </div>

                      {cpuPct !== null && memPct !== null ? (
                        <div className="mt-2.5 grid grid-cols-2 gap-3">
                          <WaterlineBar label="CPU" value={cpuPct} color="bg-[#2563EB]" />
                          <WaterlineBar label="内存" value={memPct} color="bg-[#0EA5E9]" />
                        </div>
                      ) : (
                        <p className="mt-1.5 flex items-center gap-1.5 text-[11px] text-slate-500">
                          <Activity className="h-3 w-3" aria-hidden="true" />
                          进入集群控制台查看节点容量与配额明细
                        </p>
                      )}
                    </Link>
                  );
                })}
              </div>
            )}
          </BentoCard>
        </div>
      </div>
    </div>
  );
}

function WaterlineBar({ label, value, color }: { label: string; value: number; color: string }) {
  const clamped = Math.max(0, Math.min(100, Math.round(value)));
  const barColor = clamped >= 85 ? "bg-rose-500" : clamped >= 70 ? "bg-amber-500" : color;
  return (
    <div>
      <div className="flex items-center justify-between text-[11px]">
        <span className="text-slate-400">{label}</span>
        <span className="kd-num font-mono font-medium text-slate-200">{clamped}%</span>
      </div>
      <div className="mt-1 h-1.5 w-full overflow-hidden rounded-full bg-slate-800">
        <div className={`h-full rounded-full transition-all ${barColor}`} style={{ width: `${clamped}%` }} />
      </div>
    </div>
  );
}

function BentoCard({
  title,
  eyebrow,
  count,
  actionHref,
  actionLabel,
  children,
}: {
  title: string;
  eyebrow: string;
  count?: number;
  actionHref: string;
  actionLabel: string;
  children: React.ReactNode;
}) {
  return (
    <section className="kd-surface rounded-xl p-5">
      <div className="mb-3.5 flex items-center justify-between gap-3">
        <div>
          <span className="kd-section-eyebrow block">{eyebrow}</span>
          <div className="mt-0.5 flex items-center gap-2">
            <h2 className="text-sm font-semibold tracking-tight text-white">{title}</h2>
            {count !== undefined && (
              <span className="kd-num rounded-full border border-slate-800 bg-slate-900/70 px-2 py-0.25 font-mono text-[11px] text-slate-400">
                {count}
              </span>
            )}
          </div>
        </div>
        <Link
          href={actionHref}
          className="inline-flex items-center gap-1 text-xs font-medium text-slate-400 transition hover:text-sky-400"
        >
          <span>{actionLabel}</span>
          <ChevronRight className="h-3.5 w-3.5" aria-hidden="true" />
        </Link>
      </div>
      {children}
    </section>
  );
}

function EmptyState({
  icon: Icon,
  text,
  ctaLabel,
  ctaHref,
}: {
  icon: React.ComponentType<{ className?: string }>;
  text: string;
  ctaLabel: string;
  ctaHref: string;
}) {
  return (
    <div className="flex flex-col items-center justify-center rounded-lg border border-dashed border-slate-800 px-4 py-8 text-center">
      <div className="flex h-9 w-9 items-center justify-center rounded-lg bg-slate-800/80 text-slate-400">
        <Icon className="h-4 w-4" aria-hidden="true" />
      </div>
      <p className="mt-2.5 max-w-xs text-xs text-slate-400">{text}</p>
      <Link
        href={ctaHref}
        className="mt-3 inline-flex h-7 items-center rounded-lg border border-slate-700 bg-slate-900/60 px-3 text-xs font-medium text-slate-200 transition hover:border-slate-600 hover:text-white"
      >
        {ctaLabel}
      </Link>
    </div>
  );
}
