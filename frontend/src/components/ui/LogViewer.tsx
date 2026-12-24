"use client";

import { useEffect, useMemo, useRef, useState } from "react";

type LogLine = string | { message: string; timestamp?: string; level?: string };

export default function LogViewer({
  lines, filename, empty = "暂无日志输出",
}: { lines: LogLine[]; filename: string; empty?: string }) {
  const viewport = useRef<HTMLDivElement>(null);
  const [query, setQuery] = useState("");
  const [follow, setFollow] = useState(true);
  const [timestamps, setTimestamps] = useState(false);
  const [copyResult, setCopyResult] = useState("");
  const keyword = query.trim();
  const matcher = useMemo(() => keyword
    ? new RegExp(`(${keyword.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")})`, "gi")
    : null, [keyword]);
  const visible = useMemo(() => lines.map((line, index) => {
    const formatted = typeof line === "string" ? {
      message: line.replace(/^(\d{4}-\d{2}-\d{2}T\S+) /, ""),
      timestamp: line.match(/^(\d{4}-\d{2}-\d{2}T\S+) /)?.[1],
      level: undefined,
    } : line;
    return {
      index,
      text: timestamps && formatted.timestamp ? `${formatted.timestamp} ${formatted.message}` : formatted.message,
      level: formatted.level,
    };
  }).filter(({ text }) => text.toLowerCase().includes(keyword.toLowerCase())), [lines, timestamps, keyword]);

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
  const buttonClass = "rounded-lg border border-slate-700 px-2 py-1 text-xs text-slate-300 hover:bg-slate-800 disabled:opacity-40";

  return (
    <div className="min-w-0 space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <input aria-label="搜索日志" value={query} onChange={(e) => setQuery(e.target.value)}
          placeholder="过滤并高亮日志关键词" className="min-w-36 flex-1 rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-white" />
        <label className="flex items-center gap-1 text-xs text-slate-300">
          <input type="checkbox" checked={follow} onChange={(e) => setFollow(e.target.checked)} /> 自动滚底
        </label>
        <label className="flex items-center gap-1 text-xs text-slate-300">
          <input type="checkbox" checked={timestamps} onChange={(e) => setTimestamps(e.target.checked)} /> 时间戳
        </label>
        <button type="button" className={buttonClass} disabled={!visible.length} onClick={async () => {
          try {
            await navigator.clipboard.writeText(content());
            setCopyResult("已复制");
          } catch {
            setCopyResult("无法复制");
          }
        }}>复制</button>
        <button type="button" className={buttonClass} disabled={!visible.length} onClick={download}>下载</button>
        <span className="text-xs text-slate-400">{visible.length} / {lines.length} 行</span>
        {copyResult && <span role="status" className="text-xs text-slate-300">{copyResult}</span>}
      </div>
      <div ref={viewport} tabIndex={0} aria-label="日志内容"
        className="h-80 overflow-auto rounded-xl border border-slate-800 bg-[#070b14] p-3 font-mono text-xs leading-5">
        {visible.length === 0 ? <p className="text-slate-400">{keyword ? "没有匹配的日志" : empty}</p> :
          visible.map(({ text, index, level }) => (
            <div key={index} className={`whitespace-pre-wrap break-all ${level === "error" ? "text-rose-300" : level === "warn" ? "text-amber-300" : "text-slate-200"}`}>
              <span className="mr-3 inline-block w-8 select-none text-right text-slate-500">{index + 1}</span>
              {matcher ? text.split(matcher).map((part, i) => i % 2
                ? <mark key={i} className="bg-amber-300 text-slate-950">{part}</mark>
                : part) : text}
            </div>
          ))}
      </div>
    </div>
  );
}
