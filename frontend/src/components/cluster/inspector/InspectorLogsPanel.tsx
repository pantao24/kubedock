import { API_BASE, ClusterPodInfo } from "@/lib/types";
import { downloadPodLogFile } from "@/lib/api";
import { useToast } from "@/components/ui/ToastProvider";
import {
  Download,
  History,
  PauseCircle,
  PlayCircle,
  Radio,
  RefreshCw,
  Trash2
} from "lucide-react";
import React, { useState } from "react";
import LogViewer from "@/components/ui/LogViewer";

interface Props {
  clusterId: string;
  logStreamState: "idle" | "streaming" | "eof" | "error";
  followLogs: boolean;
  previousLogs: boolean;
  noPreviousLog: boolean;
  target: { kind: "Pod"; data: ClusterPodInfo; };
  container: string;
  setContainer: React.Dispatch<React.SetStateAction<string>>;
  tail: number;
  setTail: React.Dispatch<React.SetStateAction<number>>;
  setPreviousLogs: React.Dispatch<React.SetStateAction<boolean>>;
  setFollowLogs: React.Dispatch<React.SetStateAction<boolean>>;
  setLogReconnectKey: React.Dispatch<React.SetStateAction<number>>;
  setLogLines: React.Dispatch<React.SetStateAction<string[]>>;
  logLines: string[];
  logError: string;
}

export default function InspectorLogsPanel({
  clusterId,
  logStreamState,
  followLogs,
  previousLogs,
  noPreviousLog,
  target,
  container,
  setContainer,
  tail,
  setTail,
  setPreviousLogs,
  setFollowLogs,
  setLogReconnectKey,
  setLogLines,
  logLines,
  logError,
}: Props) {
  const toast = useToast();
  const [downloading, setDownloading] = useState(false);

  const handleDownloadFullLog = async () => {
    setDownloading(true);
    try {
      const q = new URLSearchParams({
        download: "true",
        previous: previousLogs ? "true" : "false",
        timestamps: "true",
      });
      if (container) q.set("container", container);
      const url = `${API_BASE}/clusters/${clusterId}/pods/${encodeURIComponent(
        target.data.namespace,
      )}/${encodeURIComponent(target.data.name)}/logs?${q.toString()}`;
      await downloadPodLogFile(
        url,
        `${target.data.name}-${container || "all"}${previousLogs ? "-previous" : ""}.log`,
      );
      toast("success", `已开始下载 ${target.data.name} 完整日志`);
    } catch (err) {
      toast("error", err instanceof Error ? err.message : "下载完整日志失败");
    } finally {
      setDownloading(false);
    }
  };
  return (
    <div className="flex h-full flex-col gap-3">
      {/* Row 1: Stream controls */}
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-800 bg-slate-900/60 p-2.5">
        <div className="flex flex-wrap items-center gap-2">
          {logStreamState === "streaming" && followLogs && !previousLogs ? (
            <span className="inline-flex items-center gap-1.5 rounded-full bg-emerald-500/15 px-2.5 py-0.5 text-[11px] font-medium text-emerald-300">
              <Radio className="h-3 w-3 animate-pulse" />
              实时跟踪中
            </span>
          ) : logStreamState === "error" ? (
            <span className="inline-flex items-center gap-1 rounded-full bg-rose-500/15 px-2.5 py-0.5 text-[11px] font-medium text-rose-300">
              日志读取失败
            </span>
          ) : (
            <span className="inline-flex items-center gap-1 rounded-full bg-slate-800 px-2.5 py-0.5 text-[11px] text-slate-300">
              {previousLogs ? "上一次崩溃日志" : "快照 / 流已结束"}
            </span>
          )}

          {target.data.containers.length > 1 && (
            <select
              value={container}
              onChange={(e) => setContainer(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-[11px] text-white"
            >
              {target.data.containers.map((c) => (
                <option key={c} value={c}>
                  容器: {c}
                </option>
              ))}
            </select>
          )}

          <select
            value={tail}
            onChange={(e) => setTail(Number(e.target.value))}
            className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-[11px] text-white"
          >
            <option value={100}>最近 100 行</option>
            <option value={200}>最近 200 行</option>
            <option value={500}>最近 500 行</option>
            <option value={1000}>最近 1000 行</option>
          </select>
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            onClick={() => {
              setPreviousLogs(false);
              setFollowLogs((v) => !v);
            }}
            className={`inline-flex items-center gap-1 rounded-lg border px-2 py-1 text-[11px] transition ${
              followLogs && !previousLogs
                ? "border-emerald-500/40 bg-emerald-500/15 text-emerald-300"
                : "border-slate-700 bg-slate-900 text-slate-300 hover:text-white"
            }`}
          >
            {followLogs && !previousLogs ? (
              <PauseCircle className="h-3 w-3" />
            ) : (
              <PlayCircle className="h-3 w-3" />
            )}
            {followLogs && !previousLogs ? "实时跟踪" : "已暂停"}
          </button>

          <button
            type="button"
            onClick={() => setPreviousLogs((v) => !v)}
            className={`inline-flex items-center gap-1 rounded-lg border px-2.5 py-1 text-[11px] font-medium transition ${
              previousLogs
                ? "border-amber-500/45 bg-amber-500/15 text-amber-300"
                : "border-slate-700 bg-slate-900 text-slate-300 hover:text-white"
            }`}
            title="查看容器上一次崩溃退出前的日志 (previous=true)"
          >
            <History className="h-3 w-3" />
            上次崩溃日志 (Previous)
          </button>
          <button
            type="button"
            disabled={downloading || noPreviousLog}
            onClick={() => void handleDownloadFullLog()}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1 text-[11px] font-medium text-slate-200 transition hover:border-sky-500/50 hover:text-white disabled:opacity-50"
            title="下载完整日志文件 (download=true)"
          >
            <Download className="h-3 w-3" />
            {downloading ? "下载中..." : "下载完整日志"}
          </button>
          <button
            type="button"
            onClick={() => setLogReconnectKey((k) => k + 1)}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2 py-1 text-[11px] text-slate-300 hover:bg-slate-800"
            title="重新拉取"
          >
            <RefreshCw className="h-3 w-3" />
          </button>
          <button
            type="button"
            onClick={() => setLogLines([])}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2 py-1 text-[11px] text-slate-300 hover:bg-slate-800"
            title="清空当前视图"
          >
            <Trash2 className="h-3 w-3" />
          </button>
        </div>
      </div>

      {noPreviousLog ? (
        <div className="flex items-center gap-2 rounded-xl border border-amber-500/30 bg-amber-500/10 px-3.5 py-3 text-xs text-amber-200">
          <History className="h-4 w-4 shrink-0 text-amber-400" />
          <span>{logError || "该容器尚未发生崩溃重启，暂无上一次终止容器的日志。"}</span>
        </div>
      ) : (
        logError && (
          <div className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-200">
            {logError}
          </div>
        )
      )}

      <LogViewer key={`${target.data.namespace}/${target.data.name}/${container}`}
        lines={logLines} filename={`${target.data.namespace}-${target.data.name}-${container || "pod"}.log`}
        empty={logStreamState === "streaming" ? "已连接日志流，等待容器输出…" : "容器暂无日志输出"} />
    </div>
  );
}
