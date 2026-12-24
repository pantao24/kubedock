import { formatAge } from "../format";
import {
  ClusterConfigMapInfo,
  ClusterDeploymentInfo,
  ClusterEventInfo,
  ClusterIngressInfo,
  ClusterNodeInfo,
  ClusterPVCInfo,
  ClusterPodInfo,
  ClusterSecretInfo,
  ClusterServiceInfo
} from "@/lib/types";
import { RefreshCw } from "lucide-react";

interface Props {
  target: { kind: "Node"; data: ClusterNodeInfo; } | { kind: "Deployment"; data: ClusterDeploymentInfo; } | { kind: "Pod"; data: ClusterPodInfo; } | { kind: "Service"; data: ClusterServiceInfo; } | { kind: "Ingress"; data: ClusterIngressInfo; } | { kind: "ConfigMap"; data: ClusterConfigMapInfo; } | { kind: "Secret"; data: ClusterSecretInfo; } | { kind: "PersistentVolumeClaim"; data: ClusterPVCInfo; };
  loadEvents: () => Promise<void>;
  eventsLoading: boolean;
  events: ClusterEventInfo[];
}

export default function InspectorEventsPanel({ target, loadEvents, eventsLoading, events }: Props) {
  return (
    <div className="space-y-3">
      <div className="flex items-center justify-between">
        <span className="text-slate-400">
          仅展示与 {target.kind}/{target.data.name} 关联的实时事件
        </span>
        <button
          type="button"
          onClick={loadEvents}
          className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1 text-[11px] text-slate-300 hover:bg-slate-800"
        >
          <RefreshCw className={`h-3 w-3 ${eventsLoading ? "animate-spin" : ""}`} />
          刷新
        </button>
      </div>
      {eventsLoading ? (
        <div className="py-10 text-center text-slate-500">正在加载关联事件...</div>
      ) : events.length === 0 ? (
        <div className="rounded-xl border border-dashed border-slate-800 py-10 text-center text-slate-500">
          该资源近期暂无 Kubernetes 事件
        </div>
      ) : (
        <div className="space-y-2">
          {events.map((ev, i) => (
            <div
              key={`${ev.reason}-${i}`}
              className="rounded-xl border border-slate-800 bg-slate-900/50 p-3"
            >
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <span
                    className={`rounded-full px-2 py-0.5 text-[10px] font-medium ${
                      ev.type === "Warning"
                        ? "bg-amber-500/15 text-amber-300"
                        : "bg-slate-800 text-slate-300"
                    }`}
                  >
                    {ev.type}
                  </span>
                  <span className="font-mono font-semibold text-white">{ev.reason}</span>
                </div>
                <span className="font-mono text-[10px] text-slate-500">
                  ×{ev.count} · {formatAge(ev.last_timestamp)} 前
                </span>
              </div>
              <div className="mt-1.5 font-mono text-[11px] text-slate-300">{ev.message}</div>
              {ev.diagnosis && (
                <div className="mt-1 text-[11px] text-sky-300">中文解读：{ev.diagnosis}</div>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
