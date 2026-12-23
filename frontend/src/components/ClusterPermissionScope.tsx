"use client";

import { ShieldCheck } from "lucide-react";
import { capabilities, getActionDecision } from "@/lib/clusterPermissions";
import type { ClusterPermissionSummary } from "@/lib/types";

export default function ClusterPermissionScope({ perms }: { perms: ClusterPermissionSummary }) {
  const decision = (ns: string, action: string) => getActionDecision(perms, ns, action).decision;
  const entries = Object.keys(perms.namespaces)
    .sort()
    .map((ns) => perms.namespaces[ns])
    .filter(
      (cap) =>
        cap.env_tier !== "system" && capabilities.some(([key]) => decision(cap.namespace, key) !== "deny"),
    );
  return (
    <section className="rounded-xl border border-sky-500/30 bg-sky-500/10 px-4 py-3 text-xs">
      <h2 className="flex flex-wrap items-center gap-2 font-semibold text-sky-300">
        <ShieldCheck size={16} />
        {perms.role_name} ·{" "}
        {perms.all_namespaces
          ? "全部命名空间，以下列出已返回的业务空间规则"
          : `已授权 ${entries.length} 个命名空间`}
      </h2>
      {entries.length === 0 ? (
        <p className="mt-2 leading-5 text-slate-300">
          当前集群暂无已授权的命名空间。你可以查看集群健康状态，或联系平台管理员加入相关团队、申请命名空间授权。
        </p>
      ) : (
        <div className="mt-2 grid max-h-40 gap-1.5 overflow-y-auto lg:grid-cols-2">
          {entries.map((cap) => (
            <div
              key={cap.namespace}
              className="flex flex-wrap items-center gap-2 rounded-lg bg-slate-900/50 px-3 py-2"
            >
              <code className="break-all font-semibold text-white">{cap.namespace}</code>
              {cap.env_tier === "prod" ? (
                <span className="rounded bg-amber-500/10 px-1.5 py-0.5 text-[11px] text-amber-300">生产</span>
              ) : (
                <span className="rounded bg-emerald-500/10 px-1.5 py-0.5 text-[11px] text-emerald-300">
                  非生产
                </span>
              )}
              <span className="text-[11px] leading-5 text-slate-300">
                {capabilities
                  .filter(([key]) => decision(cap.namespace, key) === "allow")
                  .map(([, label]) => label)
                  .join(" · ")}
              </span>
              {capabilities
                .filter(([key]) => decision(cap.namespace, key) === "approve")
                .map(([key, label]) => (
                  <span
                    key={key}
                    className="rounded-md border border-amber-500/30 bg-amber-500/10 px-2 py-1 text-[11px] text-amber-300"
                    title={cap.actions[key].policy_name || cap.actions[key].reason}
                  >
                    {label}（需审批）
                  </span>
                ))}
              {cap.expires_at && (
                <time className="text-[11px] text-amber-300" dateTime={cap.expires_at}>
                  临时授权最早于 {new Date(cap.expires_at).toLocaleString("zh-CN", { hour12: false })} 到期
                </time>
              )}
            </div>
          ))}
        </div>
      )}
    </section>
  );
}
