import { formatAge, formatBytes, formatCores } from "../format";
import { ClusterPodInfo } from "@/lib/types";
import {
  AlertTriangle,
  ScrollText,
  Terminal
} from "lucide-react";
import React from "react";

interface Props {
  target: { kind: "Pod"; data: ClusterPodInfo; };
  canLogs: boolean;
  canExec: boolean;
  setContainer: React.Dispatch<React.SetStateAction<string>>;
  setActiveTab: React.Dispatch<React.SetStateAction<"overview" | "events" | "logs" | "terminal" | "yaml">>;
}

export default function InspectorPodPanel({ target, canLogs, canExec, setContainer, setActiveTab }: Props) {
  return (
    <div className="space-y-4">
      {(!target.data.ready || target.data.phase !== "Running") && target.data.diagnosis && (
        <div className="rounded-xl border border-amber-500/40 bg-amber-500/10 p-4">
          <div className="flex items-start gap-2 text-amber-200">
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-400" aria-hidden="true" />
            <div>
              <div className="font-semibold">中文故障诊断：{target.data.diagnosis}</div>
              {target.data.suggestion && (
                <p className="mt-1 leading-5 text-amber-200/85">{target.data.suggestion}</p>
              )}
            </div>
          </div>
        </div>
      )}

      <div className="grid grid-cols-2 gap-3 rounded-xl border border-slate-800 bg-slate-900/50 p-4">
        <div>
          <div className="text-[10px] text-slate-500">运行阶段 / 就绪</div>
          <div className="mt-1 font-mono font-medium text-white">
            {target.data.reason || target.data.phase} ({target.data.ready_count})
          </div>
        </div>
        <div>
          <div className="text-[10px] text-slate-500">重启次数</div>
          <div className="mt-1 font-mono text-white">{target.data.restarts} 次</div>
        </div>
        <div>
          <div className="text-[10px] text-slate-500">调度节点</div>
          <div className="mt-1 font-mono text-slate-200">{target.data.node_name || "未调度"}</div>
        </div>
        <div>
          <div className="text-[10px] text-slate-500">Pod IP / 时长</div>
          <div className="mt-1 font-mono text-slate-200">
            {target.data.pod_ip || "—"} · {formatAge(target.data.created_at)}
          </div>
        </div>
        <div>
          <div className="text-[10px] text-slate-500">CPU Request / Limit</div>
          <div className="mt-1 font-mono text-slate-200">
            {formatCores(target.data.cpu_request_millis)} / {formatCores(target.data.cpu_limit_millis || 0)}
          </div>
        </div>
        <div>
          <div className="text-[10px] text-slate-500">内存 Request / Limit</div>
          <div className="mt-1 font-mono text-slate-200">
            {formatBytes(target.data.memory_request_bytes)} / {formatBytes(target.data.memory_limit_bytes || 0)}
          </div>
        </div>
      </div>

      <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4">
        <div className="mb-2 font-semibold text-white">容器列表与快捷操作</div>
        <div className="space-y-2">
          {target.data.containers.map((c, idx) => (
            <div
              key={c}
              className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-950 p-2.5 font-mono text-[11px]"
            >
              <div className="min-w-0 flex-1">
                <div className="font-semibold text-white">{c}</div>
                <div className="mt-0.5 break-all text-sky-300">{target.data.images[idx] || "—"}</div>
              </div>
              {(canLogs || canExec) && (
                <div className="flex shrink-0 items-center gap-1.5 font-sans">
                  {canLogs && <button
                    type="button"
                    onClick={() => {
                      setContainer(c);
                      setActiveTab("logs");
                    }}
                    className="inline-flex items-center gap-1 rounded border border-slate-700 bg-slate-900 px-2 py-1 text-[11px] text-slate-200 hover:border-sky-500/50 hover:text-sky-300"
                  >
                    <ScrollText className="h-3 w-3" />
                    实时日志
                  </button>}
                  {canExec && (
                    <button
                      type="button"
                      onClick={() => {
                        setContainer(c);
                        setActiveTab("terminal");
                      }}
                      className="inline-flex items-center gap-1 rounded border border-emerald-500/40 bg-emerald-500/10 px-2 py-1 text-[11px] text-emerald-300 hover:bg-emerald-500/20"
                    >
                      <Terminal className="h-3 w-3" />
                      进入终端
                    </button>
                  )}
                </div>
              )}
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}
