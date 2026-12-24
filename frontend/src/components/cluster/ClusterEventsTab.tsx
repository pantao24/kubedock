import { formatAge } from "./format";
import {
  ClusterEventInfo,
  ClusterNamespaceInfo,
} from "@/lib/types";
import { Activity, AlertTriangle, CheckCircle2, Search, X } from "lucide-react";
import React from "react";

const RESOURCE_KINDS = [
  "Pod",
  "Deployment",
  "Node",
  "ReplicaSet",
  "Service",
  "Ingress",
  "StatefulSet",
  "DaemonSet",
  "Job",
  "PersistentVolumeClaim",
  "HorizontalPodAutoscaler",
];

interface Props {
  selectedNs: string;
  setSelectedNs: React.Dispatch<React.SetStateAction<string>>;
  namespaces: ClusterNamespaceInfo[];
  eventTypeFilter: "all" | "Warning" | "Normal";
  setEventTypeFilter: React.Dispatch<React.SetStateAction<"all" | "Warning" | "Normal">>;
  eventKindFilter: string;
  setEventKindFilter: React.Dispatch<React.SetStateAction<string>>;
  eventQuery: string;
  setEventQuery: React.Dispatch<React.SetStateAction<string>>;
  eventCounts: { warning: number; normal: number; total: number };
  loading?: boolean;
  filteredEvents: ClusterEventInfo[];
}

export default function ClusterEventsTab({
  selectedNs,
  setSelectedNs,
  namespaces,
  eventTypeFilter,
  setEventTypeFilter,
  eventKindFilter,
  setEventKindFilter,
  eventQuery,
  setEventQuery,
  eventCounts,
  loading = false,
  filteredEvents,
}: Props) {
  const hasActiveFilters =
    selectedNs !== "all" ||
    eventTypeFilter !== "all" ||
    eventKindFilter !== "all" ||
    eventQuery.trim() !== "";

  return (
    <div className="space-y-4">
      {/* Top Aggregate Count Capsules */}
      <div className="flex flex-wrap items-center gap-2.5">
        <button
          type="button"
          onClick={() => setEventTypeFilter("all")}
          className={`inline-flex items-center gap-2 rounded-full border px-3.5 py-1.5 text-xs font-medium transition ${
            eventTypeFilter === "all"
              ? "border-sky-500/50 bg-sky-500/15 text-sky-300"
              : "border-slate-800 bg-[#0f1629] text-slate-300 hover:border-slate-700"
          }`}
        >
          <Activity className="h-3.5 w-3.5" aria-hidden="true" />
          <span>全部事件</span>
          <span className="font-mono font-semibold">{eventCounts.total}</span>
        </button>

        <button
          type="button"
          onClick={() =>
            setEventTypeFilter((prev) => (prev === "Warning" ? "all" : "Warning"))
          }
          className={`inline-flex items-center gap-2 rounded-full border px-3.5 py-1.5 text-xs font-medium transition ${
            eventTypeFilter === "Warning"
              ? "border-amber-500/60 bg-amber-500/20 text-amber-300"
              : "border-amber-500/30 bg-amber-500/10 text-amber-300 hover:bg-amber-500/15"
          }`}
        >
          <AlertTriangle className="h-3.5 w-3.5" aria-hidden="true" />
          <span>Warning 告警</span>
          <span className="font-mono font-semibold">{eventCounts.warning}</span>
        </button>

        <button
          type="button"
          onClick={() =>
            setEventTypeFilter((prev) => (prev === "Normal" ? "all" : "Normal"))
          }
          className={`inline-flex items-center gap-2 rounded-full border px-3.5 py-1.5 text-xs font-medium transition ${
            eventTypeFilter === "Normal"
              ? "border-emerald-500/55 bg-emerald-500/20 text-emerald-300"
              : "border-emerald-500/25 bg-emerald-500/10 text-emerald-300 hover:bg-emerald-500/15"
          }`}
        >
          <CheckCircle2 className="h-3.5 w-3.5" aria-hidden="true" />
          <span>Normal 事件</span>
          <span className="font-mono font-semibold">{eventCounts.normal}</span>
        </button>

        <span className="ml-auto font-mono text-[11px] text-slate-400">
          {loading ? "正在筛选事件..." : `当前展示 ${filteredEvents.length} 条`}
        </span>
      </div>

      {/* Multi-Dimensional Filter Bar */}
      <div className="kd-surface flex flex-wrap items-center gap-2.5 rounded-xl p-3">
        <div className="inline-flex rounded-lg border border-slate-800 bg-slate-900/70 p-0.5 text-xs">
          {(["all", "Warning", "Normal"] as const).map((level) => (
            <button
              key={level}
              type="button"
              onClick={() => setEventTypeFilter(level)}
              className={`rounded-md px-2.5 py-1 text-[11px] font-medium transition ${
                eventTypeFilter === level
                  ? "bg-sky-500 text-white"
                  : "text-slate-400 hover:text-white"
              }`}
            >
              {level === "all" ? "全部级别" : level}
            </button>
          ))}
        </div>

        <select
          aria-label="按命名空间过滤事件"
          value={selectedNs}
          onChange={(e) => setSelectedNs(e.target.value)}
          className="rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-white"
        >
          <option value="all">全部命名空间</option>
          {namespaces.map((ns) => (
            <option key={ns.name} value={ns.name}>
              {ns.name}
            </option>
          ))}
        </select>

        <select
          aria-label="按资源类型过滤事件"
          value={eventKindFilter}
          onChange={(e) => setEventKindFilter(e.target.value)}
          className="rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-white"
        >
          <option value="all">全部资源类型</option>
          {RESOURCE_KINDS.map((kind) => (
            <option key={kind} value={kind}>
              {kind}
            </option>
          ))}
        </select>

        <div className="relative min-w-[200px] flex-1">
          <Search
            className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-500"
            aria-hidden="true"
          />
          <input
            type="search"
            value={eventQuery}
            onChange={(e) => setEventQuery(e.target.value)}
            placeholder="搜索 Reason、资源名或事件消息关键词..."
            className="w-full rounded-lg border border-slate-700 bg-slate-900 py-1.5 pr-3 pl-8 text-xs text-white placeholder:text-slate-500"
          />
        </div>

        {hasActiveFilters && (
          <button
            type="button"
            onClick={() => {
              setSelectedNs("all");
              setEventTypeFilter("all");
              setEventKindFilter("all");
              setEventQuery("");
            }}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1.5 text-xs text-slate-300 hover:border-sky-500/50 hover:text-white"
          >
            <X className="h-3 w-3" />
            重置筛选
          </button>
        )}
      </div>

      {/* Events List */}
      <div className="divide-y divide-slate-800/80 overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
        {filteredEvents.length === 0 ? (
          <div className="px-4 py-10 text-center text-xs text-slate-500">
            {loading ? "正在查询集群事件..." : "暂无匹配的集群事件"}
          </div>
        ) : (
          filteredEvents.map((ev, idx) => (
            <div
              key={`${ev.namespace}-${ev.object_name}-${ev.reason}-${idx}`}
              className="px-4 py-3 text-xs transition hover:bg-slate-900/40"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-2">
                  <span
                    className={`rounded-full px-2 py-0.5 text-[10px] font-medium ${
                      ev.type === "Warning"
                        ? "bg-amber-500/15 text-amber-300"
                        : "bg-emerald-500/10 text-emerald-300"
                    }`}
                  >
                    {ev.type}
                  </span>
                  <span className="font-mono font-medium text-white">{ev.reason}</span>
                  <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
                    {ev.namespace || "cluster"}
                  </span>
                  <span className="font-mono text-slate-300">
                    {ev.object_kind}/{ev.object_name}
                  </span>
                </div>
                <div className="font-mono text-[11px] text-slate-500">
                  ×{ev.count} · {formatAge(ev.last_timestamp)} 前
                </div>
              </div>
              <div className="mt-1.5 font-mono text-[11px] text-slate-300">
                {ev.message}
              </div>
              {ev.diagnosis && (
                <div className="mt-1 text-[11px] text-sky-300">
                  中文解读：{ev.diagnosis}
                </div>
              )}
            </div>
          ))
        )}
      </div>
    </div>
  );
}
