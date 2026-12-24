import { formatAge } from "./format";
import type { InspectedTarget } from "@/components/ClusterInspectorDrawer";
import { ClusterNamespaceInfo } from "@/lib/types";
import {
  Plus,
  Search
} from "lucide-react";
import React from "react";

interface Props {
  selectedNs: string;
  setSelectedNs: React.Dispatch<React.SetStateAction<string>>;
  namespaces: ClusterNamespaceInfo[];
  searchQuery: string;
  setSearchQuery: React.Dispatch<React.SetStateAction<string>>;
  canCreatePVC: boolean;
  setShowCreatePVC: React.Dispatch<React.SetStateAction<boolean>>;
  filteredPVCs: import("@/lib/types").ClusterPVCInfo[];
  setInspected: React.Dispatch<React.SetStateAction<{ target: InspectedTarget; tab: "overview" | "events" | "logs" | "terminal" | "yaml"; } | null>>;
}

export default function ClusterStorageTab({
  selectedNs,
  setSelectedNs,
  namespaces,
  searchQuery,
  setSearchQuery,
  canCreatePVC,
  setShowCreatePVC,
  filteredPVCs,
  setInspected,
}: Props) {
  return (
    <div className="space-y-4">
      {/* Unified Filter Bar */}
      <div className="flex flex-wrap items-center gap-2.5 rounded-xl border border-slate-800 bg-[#0f1629] p-3">
        <select
          value={selectedNs}
          onChange={(e) => setSelectedNs(e.target.value)}
          className="rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-white"
        >
          <option value="all">全部命名空间 ({namespaces.length})</option>
          {namespaces.map((ns) => (
            <option key={ns.name} value={ns.name}>
              {ns.name}
            </option>
          ))}
        </select>
        <div className="relative min-w-[220px] flex-1">
          <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-slate-500" />
          <input
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="按 PVC 名称、StorageClass 或状态筛选..."
            className="w-full rounded-lg border border-slate-700 bg-slate-900 py-1.5 pl-8 pr-3 text-xs text-white"
          />
        </div>
        {canCreatePVC && (
          <button
            type="button"
            onClick={() => setShowCreatePVC(true)}
            className="inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-sky-400"
          >
            <Plus className="h-3.5 w-3.5" />
            新建存储卷 (PVC)
          </button>
        )}
      </div>

      {/* PVCs Full-Width Table */}
      <div className="overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
        <div className="flex items-center justify-between border-b border-slate-800 px-4 py-3">
          <h2 className="text-sm font-semibold text-white">
            PersistentVolumeClaims ({filteredPVCs.length})
          </h2>
          <span className="text-[11px] text-slate-400">点击任意行打开右侧存储详情与关联事件</span>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs">
            <thead className="border-b border-slate-800 bg-slate-900/60 text-[11px] text-slate-400">
              <tr>
                <th className="px-4 py-2.5 font-medium">命名空间 / PVC 名称</th>
                <th className="px-4 py-2.5 font-medium">状态</th>
                <th className="px-4 py-2.5 font-medium">容量</th>
                <th className="px-4 py-2.5 font-medium">StorageClass</th>
                <th className="px-4 py-2.5 font-medium">访问模式</th>
                <th className="px-4 py-2.5 font-medium">绑定卷 (PV)</th>
                <th className="px-4 py-2.5 text-right font-medium">运行时长</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/80">
              {filteredPVCs.length === 0 ? (
                <tr>
                  <td colSpan={7} className="px-4 py-10 text-center text-slate-500">
                    当前筛选条件下暂无持久化存储卷（PVC）
                  </td>
                </tr>
              ) : (
                filteredPVCs.map((pvc) => (
                  <tr
                    key={`${pvc.namespace}/${pvc.name}`}
                    onClick={() =>
                      setInspected({
                        target: { kind: "PersistentVolumeClaim", data: pvc },
                        tab: "overview",
                      })
                    }
                    className="cursor-pointer hover:bg-slate-800/30"
                  >
                    <td className="px-4 py-3">
                      <div className="flex items-center gap-2">
                        <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
                          {pvc.namespace}
                        </span>
                        <span className="font-mono font-medium text-white">{pvc.name}</span>
                      </div>
                    </td>
                    <td className="whitespace-nowrap px-4 py-3">
                      <span
                        className={`rounded-full px-2 py-0.5 text-[10px] ${
                          pvc.status === "Bound"
                            ? "bg-emerald-500/15 text-emerald-300"
                            : "bg-amber-500/15 text-amber-300"
                        }`}
                      >
                        {pvc.status}
                      </span>
                    </td>
                    <td className="whitespace-nowrap px-4 py-3 font-mono font-medium text-white">
                      {pvc.capacity || "—"}
                    </td>
                    <td className="whitespace-nowrap px-4 py-3 font-mono text-slate-300">
                      {pvc.storage_class || "default"}
                    </td>
                    <td className="whitespace-nowrap px-4 py-3 font-mono text-[11px] text-slate-400">
                      {pvc.access_modes.join(", ") || "—"}
                    </td>
                    <td className="max-w-[180px] truncate px-4 py-3 font-mono text-[11px] text-slate-400">
                      {pvc.volume_name || "待分配"}
                    </td>
                    <td className="whitespace-nowrap px-4 py-3 text-right font-mono text-slate-400">
                      {formatAge(pvc.created_at)}
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
