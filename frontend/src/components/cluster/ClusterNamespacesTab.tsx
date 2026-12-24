import type { TabId, WorkloadSubTab } from "./tabs";
import { formatAge } from "./format";
import { ClusterNamespaceInfo } from "@/lib/types";
import {
  Plus,
  Search
} from "lucide-react";
import React from "react";

interface Props {
  searchQuery: string;
  setSearchQuery: React.Dispatch<React.SetStateAction<string>>;
  createNamespace: boolean;
  setShowCreateNS: React.Dispatch<React.SetStateAction<boolean>>;
  namespaces: ClusterNamespaceInfo[];
  setSelectedNs: React.Dispatch<React.SetStateAction<string>>;
  setWorkloadSubTab: React.Dispatch<React.SetStateAction<WorkloadSubTab>>;
  setTab: React.Dispatch<React.SetStateAction<TabId>>;
}

export default function ClusterNamespacesTab({
  searchQuery,
  setSearchQuery,
  createNamespace,
  setShowCreateNS,
  namespaces,
  setSelectedNs,
  setWorkloadSubTab,
  setTab,
}: Props) {
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2.5 rounded-xl border border-slate-800 bg-[#0f1629] p-3">
        <div className="relative min-w-[240px] flex-1">
          <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-slate-500" />
          <input
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="按命名空间名称筛选..."
            className="w-full rounded-lg border border-slate-700 bg-slate-900 py-1.5 pl-8 pr-3 text-xs text-white"
          />
        </div>
        {createNamespace && (
          <button
            type="button"
            onClick={() => setShowCreateNS(true)}
            className="inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-sky-400"
          >
            <Plus className="h-3.5 w-3.5" />
            新建命名空间
          </button>
        )}
      </div>

      <div className="overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
        <table className="w-full text-left text-xs">
          <thead className="border-b border-slate-800 bg-slate-900/60 text-[11px] text-slate-400">
            <tr>
              <th className="px-4 py-2.5 font-medium">命名空间</th>
              <th className="px-4 py-2.5 font-medium">类型</th>
              <th className="px-4 py-2.5 font-medium">状态</th>
              <th className="px-4 py-2.5 font-medium">Deployments</th>
              <th className="px-4 py-2.5 font-medium">Pods</th>
              <th className="px-4 py-2.5 font-medium">运行时长</th>
              <th className="px-4 py-2.5 text-right font-medium">快捷查看</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-800/80">
            {namespaces
              .filter((ns) => {
                const q = searchQuery.trim().toLowerCase();
                return !q || ns.name.toLowerCase().includes(q);
              })
              .map((ns) => (
              <tr key={ns.name} className="hover:bg-slate-800/30">
                <td className="px-4 py-3 font-mono font-medium text-white">{ns.name}</td>
                <td className="px-4 py-3">
                  <span
                    className={`rounded px-2 py-0.5 text-[10px] ${
                      ns.is_system
                        ? "bg-slate-800 text-slate-400"
                        : "bg-sky-500/15 text-sky-300"
                    }`}
                  >
                    {ns.is_system ? "系统内置" : "业务空间"}
                  </span>
                </td>
                <td className="px-4 py-3">
                  <span className="rounded-full bg-emerald-500/15 px-2 py-0.5 text-[11px] text-emerald-300">
                    {ns.status}
                  </span>
                </td>
                <td className="px-4 py-3 font-mono text-slate-200">{ns.deployment_count}</td>
                <td className="px-4 py-3 font-mono text-slate-200">{ns.pod_count}</td>
                <td className="px-4 py-3 font-mono text-slate-400">{formatAge(ns.created_at)}</td>
                <td className="px-4 py-3 text-right">
                  <button
                    type="button"
                    onClick={() => {
                      setSelectedNs(ns.name);
                      setWorkloadSubTab("all");
                      setTab("workloads");
                    }}
                    className="text-xs text-sky-400 hover:underline"
                  >
                    查看工作负载 →
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}
