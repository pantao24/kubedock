"use client";

import { useState } from "react";
import { groupPermissions } from "@/lib/workspace";
import { Heading, LoadState, panel, secondaryClass, useWorkspaceData } from "@/components/WorkspaceData";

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
  domain: string; name: string; resources: { resource: string; actions: Permission[] }[];
}

export default function Page() {
  const { data, error, missing } = useWorkspaceData<{ permissions?: Permission[]; catalog?: Permission[]; domains?: Domain[] }>("iam/permission-catalog", "rbac/catalog");
  const [selection, setSelection] = useState("");
  const groups = groupPermissions(data?.domains?.flatMap(domain => domain.resources.flatMap(resource =>
    resource.actions.map(action => ({ ...action, resource_domain: domain.name || domain.domain, resource_type: resource.resource }))))
    || data?.permissions || data?.catalog || []);
  const active = groups.has(selection) ? selection : groups.keys().next().value;
  return <div className="space-y-5">
    <Heading title="权限字典" />
    <p className="text-sm text-slate-400">权限由系统代码权威声明。此处只读，角色配置可引用这些权限。</p>
    <LoadState error={error} missing={missing} loaded={!!data} />
    {data && !groups.size && <p>暂无权限条目</p>}
    {active && <div className="grid gap-4 md:grid-cols-[220px_minmax(0,1fr)]">
      <nav className={panel + " flex flex-col gap-2"} aria-label="资源域与类型">
        {[...groups.keys()].map(group => <button key={group} className={secondaryClass}
          aria-pressed={active === group} onClick={() => setSelection(group)}>{group}</button>)}
      </nav>
      <section className={panel + " overflow-x-auto"}>
        <h2 className="mb-4 font-semibold text-white">{active}</h2>
        <table className="w-full text-left text-sm">
          <thead className="text-slate-400"><tr><th>操作</th><th>编码</th><th>风险等级</th><th>自动审批执行器</th></tr></thead>
          <tbody className="divide-y divide-slate-800">
            {groups.get(active)?.map(entry => <tr key={entry.code}>
              <td className="py-3">{entry.name || entry.label || entry.action}</td><td><code>{entry.code}</code></td>
              <td>{entry.risk_level || "未声明"}</td><td>{entry.executor_kind || entry.executor || (entry.has_executor === undefined ? "未声明" : entry.has_executor ? "已绑定" : "无")}</td>
            </tr>)}
          </tbody>
        </table>
      </section>
    </div>}
  </div>;
}
