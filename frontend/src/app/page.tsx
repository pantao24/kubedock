"use client";

import Link from "next/link";
import { Heading, LoadState, panel, useWorkspaceData } from "@/components/WorkspaceData";
import { useGovernance } from "@/components/UserContext";
import type { AppSummary, ClusterConfig, ReleaseRecord } from "@/lib/types";

type Service = Pick<AppSummary, "code" | "name"> & { latest_run_status?: string };
type Cluster = Pick<ClusterConfig, "id" | "name" | "status"> & {
  cpu_usage_percent?: number; memory_usage_percent?: number; cpu_request_pct?: number; memory_request_pct?: number;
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
  pending_tickets?: { ticket_id: string; title: string; status: string }[];
  clusters?: Cluster[];
  clusters_health?: Cluster[];
  active_runs?: { id: number; app_code: string; status: string }[];
  governance_alerts?: { freeze: Summary["freeze"]; orphan_count: number; active_swimlane_count: number };
}

export default function Page() {
  const summary = useWorkspaceData<Summary>("dashboard/summary");
  return <div className="space-y-5">
    <Heading title="运维工作台" />
    {summary.missing ? <LegacyDashboard /> : <>
      <LoadState error={summary.error} loaded={!!summary.data} />
      {summary.data && <SummaryDashboard summary={summary.data} />}
    </>}
  </div>;
}

function ownsApp(app: AppSummary, username?: string, name?: string) {
  return [app.primary_owner, app.backup_owner, ...(app.owners || [])].some(owner =>
    !!owner && (owner === username || owner === name));
}

function SummaryDashboard({ summary }: { summary: Summary }) {
  const { currentUser } = useGovernance();
  const inventory = useWorkspaceData<{ apps: AppSummary[] }>("apps");
  const count = summary.my_app_count ?? inventory.data?.apps?.filter(app =>
    ownsApp(app, currentUser?.username, currentUser?.display_name)).length;
  return <Dashboard summary={{ ...summary, my_app_count: count }} />;
}

function LegacyDashboard() {
  const { currentUser, pendingApprovalCount, freeze } = useGovernance();
  const apps = useWorkspaceData<{ apps: AppSummary[] }>("apps");
  const releases = useWorkspaceData<{ releases: ReleaseRecord[] }>("releases");
  const clusters = useWorkspaceData<{ clusters: Cluster[] }>("clusters");
  const mine = apps.data?.apps?.filter(app => ownsApp(app, currentUser?.username, currentUser?.display_name));
  return <>
    <p className="text-sm text-slate-400">当前服务版本使用应用、发布和集群接口提供工作台数据。</p>
    <LoadState loaded={!!apps.data && !!releases.data && !!clusters.data} error={apps.error || releases.error || clusters.error} />
    <Dashboard summary={{
      my_apps: mine, my_app_count: mine?.length, pending_ticket_count: pendingApprovalCount,
      freeze: freeze || undefined, clusters: clusters.data?.clusters, recent_releases: releases.data?.releases,
      orphan_count: apps.data?.apps?.filter(app => app.orphan_warning).length,
    }} />
  </>;
}

function Dashboard({ summary }: { summary: Summary }) {
  const clusters = summary.clusters_health || summary.clusters;
  const freeze = summary.governance_alerts?.freeze || summary.freeze;
  const orphanCount = summary.governance_alerts?.orphan_count ?? summary.orphan_count;
  const activeReleases = summary.recent_releases?.filter(release => ["running", "pending", "progressing", "deploying", "canary", "waiting_promote"].includes(release.status));
  const cards = [
    ["我的应用", summary.my_app_count, "/apps"],
    ["待我审批", summary.pending_ticket_count ?? summary.pending_tickets?.length, "/itsm/tickets"],
    ["活跃发布与灰度", summary.active_release_count ?? activeReleases?.length, "/releases"],
    ["健康集群", summary.healthy_cluster_count ?? clusters?.filter(cluster => cluster.status === "connected").length, "/clusters"],
  ] as const;
  return <>
    {freeze?.enabled && <Link className="block rounded-xl bg-rose-500/15 px-4 py-3 text-sm text-rose-300"
      href="/itsm/freeze">生产封网生效中 · {freeze.reason}</Link>}
    {!!orphanCount && <Link className="block rounded-xl bg-amber-500/15 px-4 py-3 text-sm text-amber-300"
      href="/cmdb/orphans">{orphanCount} 个无主资产待认领 →</Link>}
    <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
      {cards.map(([label, count, href]) => <Link className={panel + " transition hover:border-sky-500/50"} key={href} href={href}>
        <p className="text-sm text-slate-400">{label}</p><p className="mt-2 text-3xl font-semibold tabular-nums">{count ?? "—"}</p>
      </Link>)}
    </div>
    {!!summary.governance_alerts?.active_swimlane_count && <Link href="/swimlanes" className="text-sm text-sky-300">
      {summary.governance_alerts.active_swimlane_count} 条活跃特性泳道 →
    </Link>}
    <div className="grid gap-4 xl:grid-cols-[3fr_2fr]">
      <div className="space-y-4">
        <Section title="我的核心服务" empty={!summary.my_apps?.length}>
          {summary.my_apps?.slice(0, 8).map(app => <div key={app.code} className="flex flex-wrap justify-between gap-2 border-t border-slate-800 py-3 text-sm">
            <Link className="text-sky-300" href={`/apps/${encodeURIComponent(app.code)}`}>{app.name} · {app.code}</Link>
            <span className="text-slate-400">{app.latest_run_status || "暂无运行状态"}</span>
            {activeReleases?.filter(release => release.app_code === app.code).slice(0, 1).map(release =>
              <Link key={release.id} className="text-sky-300" href={`/releases/${release.id}`}>{release.strategy === "canary" ? "查看灰度" : "查看发布"} →</Link>)}
            {summary.active_runs?.filter(run => run.app_code === app.code).slice(0, 1).map(run =>
              <Link key={run.id} href={`/runs/${run.id}`} className="text-sky-300">运行 #{run.id} →</Link>)}
          </div>)}
        </Section>
        <Section title="最近发布记录" empty={!summary.recent_releases?.length}>
          {summary.recent_releases?.slice(0, 7).map(release => <Link key={release.id} className="block border-t border-slate-800 py-3 text-sm text-sky-300"
            href={`/releases/${release.id}`}>#{release.id} · {release.app_code} · {release.status}</Link>)}
        </Section>
      </div>
      <div className="space-y-4">
        <Section title="待办工单" empty={!summary.pending_tickets?.length}>
          {summary.pending_tickets?.slice(0, 6).map(ticket => <Link key={ticket.ticket_id} className="block border-t border-slate-800 py-3 text-sm text-sky-300"
            href={`/itsm/tickets#ticket-${encodeURIComponent(ticket.ticket_id)}`}>{ticket.title || ticket.ticket_id} · {ticket.status}</Link>)}
          <Link className="text-sm text-sky-300" href="/itsm/tickets">打开统一工单池 →</Link>
        </Section>
        <Section title="集群负载" empty={!clusters?.length}>
          {clusters?.slice(0, 6).map(cluster => <Link key={cluster.id} href={`/clusters/${cluster.id}`}
            className="block border-t border-slate-800 py-3 text-sm">
            <span className="text-sky-300">{cluster.name}</span>
            <span className="ml-3 text-slate-400">{cluster.cpu_usage_percent != null && cluster.memory_usage_percent != null
              ? `CPU ${cluster.cpu_usage_percent}% · 内存 ${cluster.memory_usage_percent}%`
              : cluster.cpu_request_pct != null && cluster.memory_request_pct != null
                ? `资源请求 / 可分配容量 · CPU ${cluster.cpu_request_pct}% · 内存 ${cluster.memory_request_pct}%`
                : "实时 Usage 暂不可用，进入集群查看指标与配额"}</span>
          </Link>)}
        </Section>
      </div>
    </div>
  </>;
}

function Section({ title, empty, children }: { title: string; empty: boolean; children: React.ReactNode }) {
  return <section className={panel}><h2 className="mb-3 font-semibold text-white">{title}</h2>
    {empty && <p className="mb-3 text-sm text-slate-400">暂无可展示数据</p>}{children}
  </section>;
}
