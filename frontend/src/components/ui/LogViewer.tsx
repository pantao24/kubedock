"use client";

import { Check, Copy, Download, Search, Terminal } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";

type LogLine = string | { message: string; timestamp?: string; level?: string };

export default function LogViewer({
  lines,
  filename,
  empty = "暂无日志输出",
}: {
  lines: LogLine[];
  filename: string;
  empty?: string;
}) {
  const viewport = useRef<HTMLDivElement>(null);
  const [query, setQuery] = useState("");
  const [follow, setFollow] = useState(true);
  const [timestamps, setTimestamps] = useState(false);
  const [copyResult, setCopyResult] = useState<"" | "ok" | "err">("");
  const keyword = query.trim();
  const matcher = useMemo(
    () => (keyword ? new RegExp(`(${keyword.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")})`, "gi") : null),
    [keyword],
  );
  const visible = useMemo(
    () =>
      lines
        .map((line, index) => {
          const formatted =
            typeof line === "string"
              ? {
                  message: line.replace(/^(\d{4}-\d{2}-\d{2}T\S+) /, ""),
                  timestamp: line.match(/^(\d{4}-\d{2}-\d{2}T\S+) /)?.[1],
                  level: undefined,
                }
              : line;
          return {
            index,
            text:
              timestamps && formatted.timestamp
                ? `${formatted.timestamp} ${formatted.message}`
                : formatted.message,
            level: formatted.level,
          };
        })
        .filter(({ text }) => text.toLowerCase().includes(keyword.toLowerCase())),
    [lines, timestamps, keyword],
  );

  useEffect(() => {
    const container = viewport.current;
    if (follow && container) container.scrollTop = container.scrollHeight;
  }, [follow, visible]);

  const content = () => visible.map(({ text }) => text).join("\n");
  const download = () => {
    const url = URL.createObjectURL(new Blob([content()], { type: "text/plain;charset=utf-8" }));
    const link = document.createElement("a");
    link.href = url;
    link.download = filename;
    link.click();
    setTimeout(() => URL.revokeObjectURL(url), 0);
  };

  return (
    <div className="kd-code-surface min-w-0 overflow-hidden rounded-xl border">
      {/* Refined Dark Console Toolbar */}
      <div
        className="flex flex-wrap items-center justify-between gap-2 border-b border-white/10 px-3 py-2"
        style={{ backgroundColor: "var(--kd-code-header)" }}
      >
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2">
          <span className="hidden items-center gap-1.5 font-mono text-[11px] text-slate-400 sm:inline-flex">
            <Terminal className="h-3.5 w-3.5 text-sky-400" aria-hidden="true" />
            <span className="max-w-[160px] truncate">{filename}</span>
          </span>
          <div className="relative min-w-[160px] flex-1 sm:max-w-xs">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" aria-hidden="true" />
            <input
              aria-label="搜索日志"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="过滤关键词…"
              className="h-7 w-full rounded-md border border-white/10 bg-black/30 pr-2.5 pl-8 font-mono text-[11px] text-slate-100 placeholder:text-slate-500 focus:border-sky-500 focus:outline-none"
            />
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <label className="inline-flex items-center gap-1.5 rounded-md border border-white/10 bg-white/5 px-2 py-1 text-[11px] text-slate-300">
            <input
              type="checkbox"
              checked={follow}
              onChange={(e) => setFollow(e.target.checked)}
              className="h-3 w-3 accent-blue-500"
            />
            自动滚底
          </label>
          <label className="inline-flex items-center gap-1.5 rounded-md border border-white/10 bg-white/5 px-2 py-1 text-[11px] text-slate-300">
            <input
              type="checkbox"
              checked={timestamps}
              onChange={(e) => setTimestamps(e.target.checked)}
              className="h-3 w-3 accent-blue-500"
            />
            时间戳
          </label>
          <button
            type="button"
            disabled={!visible.length}
            onClick={async () => {
              try {
                await navigator.clipboard.writeText(content());
                setCopyResult("ok");
                setTimeout(() => setCopyResult(""), 1800);
              } catch {
                setCopyResult("err");
              }
            }}
            className="inline-flex h-7 items-center gap-1 rounded-md border border-white/10 bg-white/5 px-2 text-[11px] text-slate-200 transition hover:bg-white/10 disabled:opacity-40"
          >
            {copyResult === "ok" ? (
              <Check className="h-3 w-3 text-emerald-400" aria-hidden="true" />
            ) : (
              <Copy className="h-3 w-3" aria-hidden="true" />
            )}
            <span>{copyResult === "ok" ? "已复制" : copyResult === "err" ? "失败" : "复制"}</span>
          </button>
          <button
            type="button"
            disabled={!visible.length}
            onClick={download}
            className="inline-flex h-7 items-center gap-1 rounded-md border border-white/10 bg-white/5 px-2 text-[11px] text-slate-200 transition hover:bg-white/10 disabled:opacity-40"
          >
            <Download className="h-3 w-3" aria-hidden="true" />
            <span>下载</span>
          </button>
          <span className="kd-num font-mono text-[11px] text-slate-400">
            {visible.length}/{lines.length} 行
          </span>
        </div>
      </div>

      {/* Log Output Body */}
      <div
        ref={viewport}
        tabIndex={0}
        aria-label="日志内容"
        className="h-80 overflow-auto p-3 font-mono text-[12px] leading-[1.6]"
      >
        {visible.length === 0 ? (
          <div className="flex h-full items-center justify-center text-xs text-slate-500">
            {keyword ? "没有匹配的日志行" : empty}
          </div>
        ) : (
          visible.map(({ text, index, level }) => (
            <div
              key={index}
              className={`group flex rounded px-1 whitespace-pre-wrap break-all hover:bg-white/[0.03] ${
                level === "error"
                  ? "text-rose-300"
                  : level === "warn"
                  ? "text-amber-300"
                  : "text-slate-200"
              }`}
            >
              <span className="mr-3 inline-block w-9 shrink-0 select-none text-right text-slate-600 group-hover:text-slate-400">
                {index + 1}
              </span>
              <span className="min-w-0 flex-1">
                {matcher
                  ? text.split(matcher).map((part, i) =>
                      i % 2 ? (
                        <mark key={i} className="rounded-xs bg-amber-400/90 px-0.5 text-slate-950">
                          {part}
                        </mark>
                      ) : (
                        part
                      ),
                    )
                  : text}
              </span>
            </div>
          ))
        )}
      </div>
    </div>
  );
}
