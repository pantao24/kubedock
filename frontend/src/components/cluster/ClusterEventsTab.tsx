import { formatAge } from "./format";
import {
  ClusterEventInfo,
  ClusterNamespaceInfo
} from "@/lib/types";
import React from "react";

interface Props {
  selectedNs: string;
  setSelectedNs: React.Dispatch<React.SetStateAction<string>>;
  namespaces: ClusterNamespaceInfo[];
  onlyWarnings: boolean;
  setOnlyWarnings: React.Dispatch<React.SetStateAction<boolean>>;
  filteredEvents: ClusterEventInfo[];
}

export default function ClusterEventsTab({
  selectedNs,
  setSelectedNs,
  namespaces,
  onlyWarnings,
  setOnlyWarnings,
  filteredEvents,
}: Props) {
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-3 rounded-xl border border-slate-800 bg-[#0f1629] p-3">
        <select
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
        <label className="inline-flex cursor-pointer items-center gap-1.5 text-xs text-slate-300">
          <input
            type="checkbox"
            checked={onlyWarnings}
            onChange={(e) => setOnlyWarnings(e.target.checked)}
            className="rounded border-slate-700"
          />
          仅看告警事件 (Warning)
        </label>
        <span className="ml-auto text-xs text-slate-500">
          共 {filteredEvents.length} 条最新事件
        </span>
      </div>

      <div className="divide-y divide-slate-800/80 overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
        {filteredEvents.length === 0 ? (
          <div className="px-4 py-10 text-center text-xs text-slate-500">
            暂无匹配的集群事件
          </div>
        ) : (
          filteredEvents.map((ev, idx) => (
            <div key={`${ev.namespace}-${ev.object_name}-${ev.reason}-${idx}`} className="px-4 py-3 text-xs">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-2">
                  <span
                    className={`rounded-full px-2 py-0.5 text-[10px] font-medium ${
                      ev.type === "Warning"
                        ? "bg-amber-500/15 text-amber-300"
                        : "bg-slate-800 text-slate-300"
                    }`}
                  >
                    {ev.type}
                  </span>
                  <span className="font-mono font-medium text-white">{ev.reason}</span>
                  <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
                    {ev.namespace}
                  </span>
                  <span className="font-mono text-slate-300">
                    {ev.object_kind}/{ev.object_name}
                  </span>
                </div>
                <div className="font-mono text-[11px] text-slate-500">
                  ×{ev.count} · {formatAge(ev.last_timestamp)} 前
                </div>
              </div>
              <div className="mt-1.5 font-mono text-[11px] text-slate-300">{ev.message}</div>
              {ev.diagnosis && (
                <div className="mt-1 text-[11px] text-sky-300">中文解读：{ev.diagnosis}</div>
              )}
            </div>
          ))
        )}
      </div>
    </div>
  );
}
