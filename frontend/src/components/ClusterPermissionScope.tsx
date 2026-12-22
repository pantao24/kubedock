"use client";

import { ShieldCheck } from "lucide-react";
import { capabilities, namespaceCapabilities } from "@/lib/clusterPermissions";
import type { ClusterPermissionSummary } from "@/lib/types";

export default function ClusterPermissionScope({ perms }: { perms: ClusterPermissionSummary }) {
  if (perms.is_cluster_admin) return null;
  const entries = Object.keys(perms.namespaces)
    .sort()
    .map((ns) => namespaceCapabilities(perms, ns))
    .filter((cap) => cap.env_tier !== "system" && capabilities.some(([key]) => cap[key]));
  return (
    <section className="rounded-xl border border-sky-500/30 bg-sky-500/10 px-4 py-3 text-xs">
      <h2 className="flex flex-wrap items-center gap-2 font-semibold text-sky-300">
        <ShieldCheck size={16} />
        {perms.role_name} · 已授权 {entries.length} 个命名空间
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
              <span className="text-[11px] text-slate-300">
                {capabilities
                  .filter(([key]) => cap[key])
                  .map(([, label]) => label)
                  .join(" · ")}
              </span>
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
