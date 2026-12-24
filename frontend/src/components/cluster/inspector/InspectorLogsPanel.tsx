import { ClusterPodInfo } from "@/lib/types";
import {
  Clock,
  Download,
  History,
  PauseCircle,
  PlayCircle,
  Radio,
  RefreshCw,
  Search,
  Trash2
} from "lucide-react";
import React from "react";

interface Props {
  logStreamState: "idle" | "streaming" | "eof" | "error";
  followLogs: boolean;
  previousLogs: boolean;
  target: { kind: "Pod"; data: ClusterPodInfo; };
  container: string;
  setContainer: React.Dispatch<React.SetStateAction<string>>;
  tail: number;
  setTail: React.Dispatch<React.SetStateAction<number>>;
  setPreviousLogs: React.Dispatch<React.SetStateAction<boolean>>;
  setFollowLogs: React.Dispatch<React.SetStateAction<boolean>>;
  setShowTimestamps: React.Dispatch<React.SetStateAction<boolean>>;
  showTimestamps: boolean;
  setLogReconnectKey: React.Dispatch<React.SetStateAction<number>>;
  setLogLines: React.Dispatch<React.SetStateAction<string[]>>;
  handleDownloadLogs: () => void;
  filteredLogLines: string[];
  logFilter: string;
  setLogFilter: React.Dispatch<React.SetStateAction<string>>;
  autoScrollLogs: boolean;
  setAutoScrollLogs: React.Dispatch<React.SetStateAction<boolean>>;
  logLines: string[];
  logError: string;
  logViewportRef: React.RefObject<HTMLDivElement | null>;
}

export default function InspectorLogsPanel({
  logStreamState,
  followLogs,
  previousLogs,
  target,
  container,
  setContainer,
  tail,
  setTail,
  setPreviousLogs,
  setFollowLogs,
  setShowTimestamps,
  showTimestamps,
  setLogReconnectKey,
  setLogLines,
  handleDownloadLogs,
  filteredLogLines,
  logFilter,
  setLogFilter,
  autoScrollLogs,
  setAutoScrollLogs,
  logLines,
  logError,
  logViewportRef,
}: Props) {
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
            onClick={() => setShowTimestamps((v) => !v)}
            className={`inline-flex items-center gap-1 rounded-lg border px-2 py-1 text-[11px] transition ${
              showTimestamps
                ? "border-sky-500/40 bg-sky-500/15 text-sky-300"
                : "border-slate-700 bg-slate-900 text-slate-300 hover:text-white"
            }`}
          >
            <Clock className="h-3 w-3" />
            时间戳
          </button>
          <button
            type="button"
            onClick={() => setPreviousLogs((v) => !v)}
            className={`inline-flex items-center gap-1 rounded-lg border px-2 py-1 text-[11px] transition ${
              previousLogs
                ? "border-amber-500/40 bg-amber-500/15 text-amber-300"
                : "border-slate-700 bg-slate-900 text-slate-300 hover:text-white"
            }`}
            title="查看容器上一次崩溃退出前的日志"
          >
            <History className="h-3 w-3" />
            崩溃前
          </button>
          <button aria-label="重新拉取"
            type="button"
            onClick={() => setLogReconnectKey((k) => k + 1)}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2 py-1 text-[11px] text-slate-300 hover:bg-slate-800"
            title="重新拉取"
          >
            <RefreshCw className="h-3 w-3" />
          </button>
          <button aria-label="清空当前视图"
            type="button"
            onClick={() => setLogLines([])}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2 py-1 text-[11px] text-slate-300 hover:bg-slate-800"
            title="清空当前视图"
          >
            <Trash2 className="h-3 w-3" />
          </button>
          <button
            type="button"
            onClick={handleDownloadLogs}
            disabled={filteredLogLines.length === 0}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2 py-1 text-[11px] text-slate-300 hover:bg-slate-800 disabled:opacity-40"
            title="下载 .log 文件"
          >
            <Download className="h-3 w-3" />
            下载
          </button>
        </div>
      </div>

      {/* Row 2: Search & auto-scroll */}
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-[180px] flex-1">
          <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-slate-500" />
          <input
            value={logFilter}
            onChange={(e) => setLogFilter(e.target.value)}
            placeholder="过滤并高亮日志关键词（如 ERROR / panic / 500）..."
            className="w-full rounded-lg border border-slate-700 bg-slate-900 py-1.5 pl-8 pr-3 text-xs text-white"
          />
        </div>
        <label className="inline-flex cursor-pointer items-center gap-1.5 text-[11px] text-slate-300">
          <input
            type="checkbox"
            checked={autoScrollLogs}
            onChange={(e) => setAutoScrollLogs(e.target.checked)}
            className="rounded border-slate-700"
          />
          自动滚底
        </label>
        <span className="font-mono text-[11px] text-slate-500">
          {filteredLogLines.length} / {logLines.length} 行
        </span>
      </div>

      {logError && (
        <div className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-200">
          {logError}
        </div>
      )}

      {/* Streaming Log Viewport */}
      <div
        ref={logViewportRef}
        className="min-h-[380px] flex-1 overflow-auto rounded-xl border border-slate-800 bg-[#070b14] p-3.5 font-mono text-[11px] leading-5 text-emerald-200"
      >
        {filteredLogLines.length === 0 ? (
          <div className="text-slate-500">
            {logStreamState === "streaming"
              ? "已建立 SSE 实时日志流，等待容器输出..."
              : logFilter
              ? "(当前过滤词无匹配日志行)"
              : "(该容器暂无日志输出)"}
          </div>
        ) : (
          filteredLogLines.map((line, idx) => {
            const q = logFilter.trim();
            if (!q) {
              return (
                <div key={idx} className="whitespace-pre-wrap break-all hover:bg-slate-800/40">
                  <span className="mr-3 inline-block w-8 select-none text-right text-[10px] text-slate-600">
                    {idx + 1}
                  </span>
                  {line}
                </div>
              );
            }
            const lower = line.toLowerCase();
            const pos = lower.indexOf(q.toLowerCase());
            return (
              <div key={idx} className="whitespace-pre-wrap break-all hover:bg-slate-800/40">
                <span className="mr-3 inline-block w-8 select-none text-right text-[10px] text-slate-600">
                  {idx + 1}
                </span>
                {pos >= 0 ? (
                  <>
                    {line.slice(0, pos)}
                    <mark className="rounded bg-amber-400/30 px-0.5 text-amber-200">
                      {line.slice(pos, pos + q.length)}
                    </mark>
                    {line.slice(pos + q.length)}
                  </>
                ) : (
                  line
                )}
              </div>
            );
          })
        )}
      </div>
    </div>
  );
}
