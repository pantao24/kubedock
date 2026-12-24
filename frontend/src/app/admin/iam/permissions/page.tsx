"use client";

import { useState } from "react";
import { BookKey, Shield } from "lucide-react";
import { groupPermissions } from "@/lib/workspace";
import { Heading, LoadState, useWorkspaceData } from "@/components/WorkspaceData";

interface Permission {
  code: string;
  name?: string;
  executor_kind?: string;
  action?: string;
  label?: string;
  group?: string;
  group_label?: string;
  resource_domain?: string;
  resource_type?: string;
  risk_level?: string;
  executor?: string;
  has_executor?: boolean;
}

interface Domain {
  domain: string;
  name: string;
  resources: { resource: string; actions: Permission[] }[];
}

function riskBadge(level?: string) {
  const v = (level || "").toLowerCase();
  if (v.includes("high") || v.includes("critical") || v.includes("高")) {
    return { label: level || "高危", cls: "border-rose-500/25 bg-rose-500/10 text-rose-300" };
  }
  if (v.includes("medium") || v.includes("med") || v.includes("中")) {
    return { label: level || "中危", cls: "border-amber-500/25 bg-amber-500/10 text-amber-300" };
  }
  if (v.includes("low") || v.includes("低")) {
    return { label: level || "低危", cls: "border-emerald-500/25 bg-emerald-500/10 text-emerald-300" };
  }
  return { label: level || "标准", cls: "border-slate-700 bg-slate-800/80 text-slate-300" };
}

export default function Page() {
  const { data, error, missing } = useWorkspaceData<{
    permissions?: Permission[];
    catalog?: Permission[];
    domains?: Domain[];
  }>("iam/permission-catalog", "rbac/catalog");
  const [selection, setSelection] = useState("");
  const allEntries =
    data?.domains?.flatMap((domain) =>
      domain.resources.flatMap((resource) =>
        resource.actions.map((action) => ({
          ...action,
          resource_domain: domain.name || domain.domain,
          resource_type: resource.resource,
        })),
      ),
    ) ||
    data?.permissions ||
    data?.catalog ||
    [];
  const groups = groupPermissions(allEntries);
  const active = groups.has(selection) ? selection : groups.keys().next().value;

  return (
    <div className="space-y-5">
      <Heading
        title="权限字典"
        subtitle="所有原子权限动作由系统代码权威声明，此处只读展示；角色矩阵与审批策略可直接引用。"
      >
        {allEntries.length > 0 && (
          <span className="inline-flex items-center gap-1.5 rounded-full border border-slate-800 bg-slate-900/70 px-3 py-1 font-mono text-xs text-slate-300">
            <BookKey className="h-3.5 w-3.5 text-sky-400" aria-hidden="true" />
            共 {allEntries.length} 项权限动作
          </span>
        )}
      </Heading>

      <LoadState error={error} missing={missing} loaded={!!data} />
      {data && !groups.size && (
        <div className="kd-surface rounded-xl py-12 text-center text-xs text-slate-400">暂无权限条目</div>
      )}

      {active && (
        <div className="grid items-start gap-5 md:grid-cols-[240px_minmax(0,1fr)]">
          {/* Sticky Domain Navigation */}
          <nav
            className="kd-surface sticky top-16 flex flex-col gap-1 rounded-xl p-2.5"
            aria-label="资源域与类型"
          >
            <span className="kd-section-eyebrow px-2.5 py-1.5">资源域目录</span>
            {[...groups.entries()].map(([group, entries]) => {
              const selected = active === group;
              return (
                <button
                  key={group}
                  type="button"
                  aria-pressed={selected}
                  onClick={() => setSelection(group)}
                  className={`flex h-8 items-center justify-between gap-2 rounded-lg px-2.5 text-left text-xs font-medium transition ${
                    selected
                      ? "kd-nav-active text-white"
                      : "text-slate-400 hover:bg-slate-800/60 hover:text-slate-100"
                  }`}
                >
                  <span className="truncate">{group}</span>
                  <span className="kd-num shrink-0 rounded-md bg-slate-800/80 px-1.5 py-0.25 font-mono text-[10px] text-slate-400">
                    {entries.length}
                  </span>
                </button>
              );
            })}
          </nav>

          {/* Right Permission Table */}
          <section className="kd-surface overflow-hidden rounded-xl">
            <div className="flex items-center justify-between border-b border-slate-800 px-5 py-3.5">
              <div className="flex items-center gap-2">
                <Shield className="h-4 w-4 text-sky-400" aria-hidden="true" />
                <h2 className="text-sm font-semibold tracking-tight text-white">{active}</h2>
              </div>
              <span className="kd-num font-mono text-xs text-slate-400">
                {groups.get(active)?.length ?? 0} 项
              </span>
            </div>
            <div className="overflow-x-auto">
              <table className="w-full text-left text-xs">
                <thead className="border-b border-slate-800 bg-slate-900/50 text-[11px] font-medium tracking-wider text-slate-400 uppercase">
                  <tr>
                    <th className="px-5 py-3">操作名称</th>
                    <th className="px-4 py-3">权限编码</th>
                    <th className="px-4 py-3">风险等级</th>
                    <th className="px-5 py-3">审批执行器</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-800/80">
                  {groups.get(active)?.map((entry) => {
                    const risk = riskBadge(entry.risk_level);
                    const execLabel =
                      entry.executor_kind ||
                      entry.executor ||
                      (entry.has_executor === undefined ? "—" : entry.has_executor ? "已绑定" : "无");
                    return (
                      <tr key={entry.code} className="transition-colors hover:bg-slate-900/50">
                        <td className="px-5 py-3 font-medium text-white">
                          {entry.name || entry.label || entry.action}
                        </td>
                        <td className="px-4 py-3">
                          <code className="rounded-md border border-slate-800 bg-slate-900/70 px-2 py-0.5 font-mono text-[11px] text-sky-300">
                            {entry.code}
                          </code>
                        </td>
                        <td className="px-4 py-3">
                          <span className={`inline-flex rounded-full border px-2 py-0.5 text-[11px] font-medium ${risk.cls}`}>
                            {risk.label}
                          </span>
                        </td>
                        <td className="px-5 py-3 font-mono text-[11px] text-slate-400">{execLabel}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          </section>
        </div>
      )}
    </div>
  );
}
