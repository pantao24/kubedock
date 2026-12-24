import type { NetworkSubTab } from "./tabs";
import { formatAge } from "./format";
import type { InspectedTarget } from "@/components/ClusterInspectorDrawer";
import {
  ClusterNamespaceInfo,
  ClusterNetworkConfig
} from "@/lib/types";
import { Search } from "lucide-react";
import React from "react";

interface Props {
  networkCfg: ClusterNetworkConfig | null;
  setNetworkSubTab: React.Dispatch<React.SetStateAction<NetworkSubTab>>;
  networkSubTab: NetworkSubTab;
  selectedNs: string;
  setSelectedNs: React.Dispatch<React.SetStateAction<string>>;
  namespaces: ClusterNamespaceInfo[];
  searchQuery: string;
  setSearchQuery: React.Dispatch<React.SetStateAction<string>>;
  filteredServices: import("@/lib/types").ClusterServiceInfo[];
  setInspected: React.Dispatch<React.SetStateAction<{ target: InspectedTarget; tab: "overview" | "events" | "logs" | "terminal" | "yaml"; } | null>>;
  filteredIngresses: import("@/lib/types").ClusterIngressInfo[];
}

export default function ClusterNetworkTab({
  networkCfg,
  setNetworkSubTab,
  networkSubTab,
  selectedNs,
  setSelectedNs,
  namespaces,
  searchQuery,
  setSearchQuery,
  filteredServices,
  setInspected,
  filteredIngresses,
}: Props) {
  return (
    <div className="space-y-4">
      {/* Sub-type Switcher */}
      <div className="flex flex-wrap items-center gap-1.5">
        {(
          [
            { id: "all", label: "全部网络资源" },
            { id: "services", label: `Services (${networkCfg?.services.length || 0})` },
            { id: "ingresses", label: `Ingresses (${networkCfg?.ingresses.length || 0})` },
          ] as const
        ).map((st) => (
          <button
            key={st.id}
            type="button"
            onClick={() => setNetworkSubTab(st.id)}
            className={`rounded-lg border px-2.5 py-1 text-[11px] font-medium transition ${
              networkSubTab === st.id
                ? "border-sky-500/50 bg-sky-500/15 text-sky-300"
                : "border-slate-800 bg-[#0f1629] text-slate-400 hover:text-white"
            }`}
          >
            {st.label}
          </button>
        ))}
      </div>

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
            placeholder="按 Service / Ingress 名称、ClusterIP 或域名筛选..."
            className="w-full rounded-lg border border-slate-700 bg-slate-900 py-1.5 pl-8 pr-3 text-xs text-white"
          />
        </div>
      </div>

      {/* Services Full-Width Table */}
      {(networkSubTab === "all" || networkSubTab === "services") && (
        <div className="overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
          <div className="flex items-center justify-between border-b border-slate-800 px-4 py-3">
            <h2 className="text-sm font-semibold text-white">
              Services ({filteredServices.length})
            </h2>
            <span className="text-[11px] text-slate-400">点击任意行打开右侧详情与选择器</span>
          </div>
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-slate-800 bg-slate-900/60 text-[11px] text-slate-400">
                <tr>
                  <th className="px-4 py-2.5 font-medium">命名空间 / 名称</th>
                  <th className="px-4 py-2.5 font-medium">类型</th>
                  <th className="px-4 py-2.5 font-medium">Cluster IP</th>
                  <th className="px-4 py-2.5 font-medium">端口映射</th>
                  <th className="px-4 py-2.5 text-right font-medium">运行时长</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/80">
                {filteredServices.length === 0 ? (
                  <tr>
                    <td colSpan={5} className="px-4 py-8 text-center text-slate-500">
                      当前筛选条件下暂无 Service
                    </td>
                  </tr>
                ) : (
                  filteredServices.map((s) => (
                    <tr
                      key={`${s.namespace}/${s.name}`}
                      onClick={() =>
                        setInspected({ target: { kind: "Service", data: s }, tab: "overview" })
                      }
                      className="cursor-pointer hover:bg-slate-800/30"
                    >
                      <td className="px-4 py-3">
                        <div className="flex items-center gap-2">
                          <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
                            {s.namespace}
                          </span>
                          <span className="font-mono font-medium text-white">{s.name}</span>
                        </div>
                      </td>
                      <td className="whitespace-nowrap px-4 py-3">
                        <span className="rounded bg-sky-500/15 px-2 py-0.5 font-mono text-[10px] text-sky-300">
                          {s.type}
                        </span>
                      </td>
                      <td className="whitespace-nowrap px-4 py-3 font-mono text-slate-300">
                        {s.cluster_ip || "None"}
                      </td>
                      <td className="px-4 py-3 font-mono text-[11px] text-slate-300">
                        {s.ports.join(", ") || "—"}
                      </td>
                      <td className="whitespace-nowrap px-4 py-3 text-right font-mono text-slate-400">
                        {formatAge(s.created_at)}
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {/* Ingresses Full-Width Table */}
      {(networkSubTab === "all" || networkSubTab === "ingresses") && (
        <div className="overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
          <div className="flex items-center justify-between border-b border-slate-800 px-4 py-3">
            <h2 className="text-sm font-semibold text-white">
              Ingresses ({filteredIngresses.length})
            </h2>
            <span className="text-[11px] text-slate-400">点击任意行查看转发规则与关联事件</span>
          </div>
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-slate-800 bg-slate-900/60 text-[11px] text-slate-400">
                <tr>
                  <th className="px-4 py-2.5 font-medium">命名空间 / 名称</th>
                  <th className="px-4 py-2.5 font-medium">Class</th>
                  <th className="px-4 py-2.5 font-medium">域名与路径转发</th>
                  <th className="px-4 py-2.5 font-medium">TLS</th>
                  <th className="px-4 py-2.5 text-right font-medium">运行时长</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/80">
                {filteredIngresses.length === 0 ? (
                  <tr>
                    <td colSpan={5} className="px-4 py-8 text-center text-slate-500">
                      当前筛选条件下暂无 Ingress 路由
                    </td>
                  </tr>
                ) : (
                  filteredIngresses.map((ing) => (
                    <tr
                      key={`${ing.namespace}/${ing.name}`}
                      onClick={() =>
                        setInspected({ target: { kind: "Ingress", data: ing }, tab: "overview" })
                      }
                      className="cursor-pointer hover:bg-slate-800/30"
                    >
                      <td className="px-4 py-3">
                        <div className="flex items-center gap-2">
                          <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
                            {ing.namespace}
                          </span>
                          <span className="font-mono font-medium text-white">{ing.name}</span>
                        </div>
                      </td>
                      <td className="whitespace-nowrap px-4 py-3 font-mono text-slate-400">
                        {ing.class_name || "default"}
                      </td>
                      <td className="px-4 py-3 font-mono text-[11px] text-sky-300">
                        {(ing.paths.length ? ing.paths : ing.hosts).join(" · ") || "—"}
                      </td>
                      <td className="whitespace-nowrap px-4 py-3">
                        <span
                          className={`rounded-full px-2 py-0.5 text-[10px] ${
                            ing.tls
                              ? "bg-emerald-500/15 text-emerald-300"
                              : "bg-slate-800 text-slate-400"
                          }`}
                        >
                          {ing.tls ? "HTTPS/TLS" : "HTTP"}
                        </span>
                      </td>
                      <td className="whitespace-nowrap px-4 py-3 text-right font-mono text-slate-400">
                        {formatAge(ing.created_at)}
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
}
