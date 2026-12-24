import type { ConfigSubTab } from "./tabs";
import { formatAge } from "./format";
import type { InspectedTarget } from "@/components/ClusterInspectorDrawer";
import {
  ClusterNamespaceInfo,
  ClusterNetworkConfig
} from "@/lib/types";
import {
  KeyRound,
  Lock,
  Plus,
  Search
} from "lucide-react";
import React from "react";

interface Props {
  networkCfg: ClusterNetworkConfig | null;
  setConfigSubTab: React.Dispatch<React.SetStateAction<ConfigSubTab>>;
  configSubTab: ConfigSubTab;
  canEditConfig: boolean;
  canCreateSecret: boolean;
  setShowCreateCM: React.Dispatch<React.SetStateAction<boolean>>;
  setShowCreateSecret: React.Dispatch<React.SetStateAction<boolean>>;
  selectedNs: string;
  setSelectedNs: React.Dispatch<React.SetStateAction<string>>;
  namespaces: ClusterNamespaceInfo[];
  searchQuery: string;
  setSearchQuery: React.Dispatch<React.SetStateAction<string>>;
  filteredConfigMaps: import("@/lib/types").ClusterConfigMapInfo[];
  setInspected: React.Dispatch<React.SetStateAction<{ target: InspectedTarget; tab: "overview" | "events" | "logs" | "terminal" | "yaml"; } | null>>;
  filteredSecrets: import("@/lib/types").ClusterSecretInfo[];
}

export default function ClusterConfigTab({
  networkCfg,
  setConfigSubTab,
  configSubTab,
  canEditConfig,
  canCreateSecret,
  setShowCreateCM,
  setShowCreateSecret,
  selectedNs,
  setSelectedNs,
  namespaces,
  searchQuery,
  setSearchQuery,
  filteredConfigMaps,
  setInspected,
  filteredSecrets,
}: Props) {
  return (
    <div className="space-y-4">
      {/* Sub-type Switcher */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-1.5">
          {(
            [
              { id: "all", label: "全部配置资源" },
              { id: "configmaps", label: `ConfigMaps (${networkCfg?.configmaps.length || 0})` },
              { id: "secrets", label: `Secrets (${networkCfg?.secrets.length || 0})` },
            ] as const
          ).map((st) => (
            <button
              key={st.id}
              type="button"
              onClick={() => setConfigSubTab(st.id)}
              className={`rounded-lg border px-2.5 py-1 text-[11px] font-medium transition ${
                configSubTab === st.id
                  ? "border-sky-500/50 bg-sky-500/15 text-sky-300"
                  : "border-slate-800 bg-[#0f1629] text-slate-400 hover:text-white"
              }`}
            >
              {st.label}
            </button>
          ))}
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <span className="inline-flex items-center gap-1.5 text-[11px] text-slate-400">
            <Lock className="h-3.5 w-3.5 text-emerald-400" />
            Secret 默认安全脱敏，永不回显密文
          </span>
          {(canEditConfig || canCreateSecret) && (
            <div className="flex flex-wrap items-center gap-2">
              {canEditConfig && <button
                type="button"
                onClick={() => setShowCreateCM(true)}
                className="inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-3 py-1.5 text-xs font-medium text-white hover:bg-sky-400"
              >
                <Plus className="h-3.5 w-3.5" />
                新建 ConfigMap
              </button>}
              {canCreateSecret && <button
                type="button"
                onClick={() => setShowCreateSecret(true)}
                className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-500 px-3 py-1.5 text-xs font-medium text-white hover:bg-emerald-400"
              >
                <KeyRound className="h-3.5 w-3.5" />
                新建 Secret
              </button>}
            </div>
          )}
        </div>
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
            placeholder="按 ConfigMap / Secret 名称、类型或 Key 名筛选..."
            className="w-full rounded-lg border border-slate-700 bg-slate-900 py-1.5 pl-8 pr-3 text-xs text-white"
          />
        </div>
      </div>

      {/* ConfigMaps Full-Width Table */}
      {(configSubTab === "all" || configSubTab === "configmaps") && (
        <div className="overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
          <div className="flex items-center justify-between border-b border-slate-800 px-4 py-3">
            <h2 className="text-sm font-semibold text-white">
              ConfigMaps ({filteredConfigMaps.length})
            </h2>
            <span className="text-[11px] text-slate-400">点击任意行在右侧抽屉查看并复制配置键值</span>
          </div>
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-slate-800 bg-slate-900/60 text-[11px] text-slate-400">
                <tr>
                  <th className="px-4 py-2.5 font-medium">命名空间 / 名称</th>
                  <th className="px-4 py-2.5 font-medium">配置项数</th>
                  <th className="px-4 py-2.5 font-medium">Keys 预览</th>
                  <th className="px-4 py-2.5 text-right font-medium">运行时长</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/80">
                {filteredConfigMaps.length === 0 ? (
                  <tr>
                    <td colSpan={4} className="px-4 py-8 text-center text-slate-500">
                      当前筛选条件下暂无 ConfigMap
                    </td>
                  </tr>
                ) : (
                  filteredConfigMaps.map((cm) => (
                    <tr
                      key={`${cm.namespace}/${cm.name}`}
                      onClick={() =>
                        setInspected({ target: { kind: "ConfigMap", data: cm }, tab: "overview" })
                      }
                      className="cursor-pointer hover:bg-slate-800/30"
                    >
                      <td className="px-4 py-3">
                        <div className="flex items-center gap-2">
                          <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
                            {cm.namespace}
                          </span>
                          <span className="font-mono font-medium text-white">{cm.name}</span>
                        </div>
                      </td>
                      <td className="whitespace-nowrap px-4 py-3 font-mono text-slate-200">
                        {cm.data_keys.length} 项
                      </td>
                      <td className="px-4 py-3">
                        <div className="flex flex-wrap gap-1">
                          {cm.data_keys.slice(0, 4).map((k) => (
                            <span
                              key={k}
                              className="rounded border border-slate-800 bg-slate-950 px-1.5 py-0.5 font-mono text-[10px] text-slate-300"
                            >
                              {k}
                            </span>
                          ))}
                          {cm.data_keys.length > 4 && (
                            <span className="text-[10px] text-slate-500">
                              +{cm.data_keys.length - 4}
                            </span>
                          )}
                        </div>
                      </td>
                      <td className="whitespace-nowrap px-4 py-3 text-right font-mono text-slate-400">
                        {formatAge(cm.created_at)}
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {/* Secrets Full-Width Table */}
      {(configSubTab === "all" || configSubTab === "secrets") && (
        <div className="overflow-hidden rounded-xl border border-slate-800 bg-[#0f1629]">
          <div className="flex items-center justify-between border-b border-slate-800 px-4 py-3">
            <div className="flex items-center gap-2">
              <KeyRound className="h-4 w-4 text-emerald-400" />
              <h2 className="text-sm font-semibold text-white">
                Secrets ({filteredSecrets.length})
              </h2>
            </div>
            <span className="text-[11px] text-slate-400">仅展示键名与类型，点击查看详情</span>
          </div>
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-slate-800 bg-slate-900/60 text-[11px] text-slate-400">
                <tr>
                  <th className="px-4 py-2.5 font-medium">命名空间 / 名称</th>
                  <th className="px-4 py-2.5 font-medium">Secret 类型</th>
                  <th className="px-4 py-2.5 font-medium">脱敏键名</th>
                  <th className="px-4 py-2.5 text-right font-medium">运行时长</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/80">
                {filteredSecrets.length === 0 ? (
                  <tr>
                    <td colSpan={4} className="px-4 py-8 text-center text-slate-500">
                      当前筛选条件下暂无 Secret
                    </td>
                  </tr>
                ) : (
                  filteredSecrets.map((sec) => (
                    <tr
                      key={`${sec.namespace}/${sec.name}`}
                      onClick={() =>
                        setInspected({ target: { kind: "Secret", data: sec }, tab: "overview" })
                      }
                      className="cursor-pointer hover:bg-slate-800/30"
                    >
                      <td className="px-4 py-3">
                        <div className="flex items-center gap-2">
                          <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
                            {sec.namespace}
                          </span>
                          <span className="font-mono font-medium text-white">{sec.name}</span>
                        </div>
                      </td>
                      <td className="whitespace-nowrap px-4 py-3 font-mono text-[11px] text-slate-300">
                        {sec.type}
                      </td>
                      <td className="px-4 py-3">
                        <div className="flex flex-wrap gap-1">
                          {sec.data_keys.slice(0, 4).map((k) => (
                            <span
                              key={k}
                              className="rounded border border-emerald-500/20 bg-emerald-500/10 px-1.5 py-0.5 font-mono text-[10px] text-emerald-300"
                            >
                              {k}: ••••
                            </span>
                          ))}
                          {sec.data_keys.length > 4 && (
                            <span className="text-[10px] text-slate-500">
                              +{sec.data_keys.length - 4}
                            </span>
                          )}
                        </div>
                      </td>
                      <td className="whitespace-nowrap px-4 py-3 text-right font-mono text-slate-400">
                        {formatAge(sec.created_at)}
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
