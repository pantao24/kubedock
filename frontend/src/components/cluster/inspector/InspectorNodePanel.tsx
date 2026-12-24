import { formatBytes, formatCores, pct } from "../format";
import { ClusterNodeInfo } from "@/lib/types";

interface Props {
  target: { kind: "Node"; data: ClusterNodeInfo; };
}

export default function InspectorNodePanel({ target }: Props) {
  return (
    <div className="space-y-4">
      <div className="grid grid-cols-2 gap-3 rounded-xl border border-slate-800 bg-slate-900/50 p-4">
        <div>
          <div className="text-[10px] text-slate-500">状态</div>
          <div className="mt-1 font-medium text-emerald-400">
            {target.data.status} {target.data.unschedulable ? "· 已禁止调度" : "· 可调度"}
          </div>
        </div>
        <div>
          <div className="text-[10px] text-slate-500">内网 IP / 架构</div>
          <div className="mt-1 font-mono text-white">
            {target.data.internal_ip || "—"} · {target.data.architecture}
          </div>
        </div>
        <div>
          <div className="text-[10px] text-slate-500">Kubelet 版本</div>
          <div className="mt-1 font-mono text-slate-200">{target.data.kubelet_version}</div>
        </div>
        <div>
          <div className="text-[10px] text-slate-500">操作系统 / 运行时</div>
          <div className="mt-1 text-slate-200">
            {target.data.os_image || "—"} · {target.data.container_runtime}
          </div>
        </div>
      </div>

      <div className="space-y-3 rounded-xl border border-slate-800 bg-slate-900/50 p-4">
        <div className="font-semibold text-white">节点资源分配水位</div>
        <div>
          <div className="mb-1 flex justify-between font-mono text-[11px]">
            <span className="text-slate-400">CPU Request</span>
            <span className="text-white">
              {formatCores(target.data.cpu_requested_millis)} / {formatCores(target.data.cpu_allocatable_millis)} ({pct(target.data.cpu_requested_millis, target.data.cpu_allocatable_millis)}%)
            </span>
          </div>
          <div className="h-2 w-full overflow-hidden rounded-full bg-slate-800">
            <div
              className="h-full rounded-full bg-[#2563eb]"
              style={{ width: `${pct(target.data.cpu_requested_millis, target.data.cpu_allocatable_millis)}%` }}
            />
          </div>
        </div>
        <div>
          <div className="mb-1 flex justify-between font-mono text-[11px]">
            <span className="text-slate-400">Memory Request</span>
            <span className="text-white">
              {formatBytes(target.data.memory_requested_bytes)} / {formatBytes(target.data.memory_allocatable_bytes)} ({pct(target.data.memory_requested_bytes, target.data.memory_allocatable_bytes)}%)
            </span>
          </div>
          <div className="h-2 w-full overflow-hidden rounded-full bg-slate-800">
            <div
              className="h-full rounded-full bg-[#0ea5e9]"
              style={{ width: `${pct(target.data.memory_requested_bytes, target.data.memory_allocatable_bytes)}%` }}
            />
          </div>
        </div>
        <div>
          <div className="mb-1 flex justify-between font-mono text-[11px]">
            <span className="text-slate-400">Pods 容量</span>
            <span className="text-white">
              {target.data.pod_count} / {target.data.pod_capacity || "—"}
            </span>
          </div>
          <div className="h-2 w-full overflow-hidden rounded-full bg-slate-800">
            <div
              className="h-full rounded-full bg-emerald-500"
              style={{ width: `${pct(target.data.pod_count, target.data.pod_capacity || 110)}%` }}
            />
          </div>
        </div>
      </div>

      {target.data.labels && Object.keys(target.data.labels).length > 0 && (
        <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4">
          <div className="mb-2 font-semibold text-white">节点 Labels</div>
          <div className="flex flex-wrap gap-1.5">
            {Object.entries(target.data.labels).map(([k, v]) => (
              <span
                key={k}
                className="rounded border border-slate-800 bg-slate-950 px-2 py-0.5 font-mono text-[10px] text-slate-300"
              >
                {k}={v || "true"}
              </span>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
