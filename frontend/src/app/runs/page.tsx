"use client";

import { apiFetch } from "@/lib/api";

import React, { useEffect, useState } from "react";
import Link from "next/link";
import { ExternalLink, PlayCircle } from "lucide-react";
import { API_BASE, PipelineRun, STRATEGY_META } from "@/lib/types";
import ExecutionModeBadge from "@/components/ExecutionModeBadge";
import StatusBadge, { getStatus } from "@/components/ui/StatusBadge";
export default function RunsListPage() {
  const [runs, setRuns] = useState<PipelineRun[]>([]);

  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState(false);
  const [app, setApp] = useState("");
  const [status, setStatus] = useState("");
  const apps = [...new Set(runs.map((run) => run.app_code))].sort();
  const statuses = [...new Set(runs.map((run) => run.status))];
  const filtered = runs.filter((run) => (!app || run.app_code === app) && (!status || run.status === status));

  useEffect(() => {
    apiFetch(`${API_BASE}/runs`)
      .then((r) => { if (!r.ok) throw new Error(); return r.json(); })
      .then((d) => setRuns(d.runs || []))
      .catch(() => setLoadError(true))
      .finally(() => setLoading(false));
  }, []);

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-white">流水线运行记录</h1>
          <p className="mt-1 text-xs text-slate-400">
            汇总全平台全部应用的 CI/CD 执行历史。点击任意记录进入独立 DAG 大屏查看日志或进行生产审批。
          </p>
        </div>
        <Link
          href="/apps"
          className="inline-flex items-center gap-1.5 rounded-xl bg-sky-500 px-4 py-2 text-xs font-semibold text-white hover:bg-sky-400"
        >
          <PlayCircle className="h-4 w-4" />
          去应用总览触发运行
        </Link>
      </div>

      {runs.length > 0 && (
        <div className="flex flex-wrap gap-2">
          <select aria-label="按应用筛选" value={app} onChange={(e) => setApp(e.target.value)} className="rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs">
            <option value="">全部应用</option>
            {apps.map((code) => <option key={code}>{code}</option>)}
          </select>
          <select aria-label="按状态筛选" value={status} onChange={(e) => setStatus(e.target.value)} className="rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs">
            <option value="">全部状态</option>
            {statuses.map((key) => <option key={key} value={key}>{getStatus(key)[0]}</option>)}
          </select>
        </div>
      )}
      {loading ? <p role="status" className="p-8 text-center text-sm text-slate-400">正在加载流水线记录…</p>
        : loadError ? <p role="alert" className="p-8 text-center text-sm text-rose-300">流水线记录加载失败</p>
        : runs.length > 0 && filtered.length === 0 ? <p className="p-8 text-center text-sm text-slate-400">没有符合筛选条件的运行记录</p>
        : runs.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-slate-800 bg-[#0f1629] py-16 text-center">
          <p className="text-sm text-slate-300">目前还没有流水线运行记录。</p>
          <p className="mt-1 text-xs text-slate-500">
            去「应用总览」点击任意应用的「运行流水线」即可生成可视化 DAG 运行大屏。
          </p>
        </div>
      ) : (
        <div className="overflow-hidden rounded-2xl border border-slate-800 bg-[#0f1629]">
          <div className="divide-y divide-slate-800/80">
            {filtered.map((r) => (
              <Link
                key={r.id}
                href={`/runs/${r.id}`}
                className="flex flex-wrap items-center justify-between gap-4 px-5 py-4 transition hover:bg-slate-900/70"
              >
                <div className="space-y-1">
                  <div className="flex flex-wrap items-center gap-2.5">
                    <span className="font-mono text-sm font-semibold text-white">
                      Run #{r.run_number}
                    </span>
                    <span className="rounded bg-slate-800 px-2 py-0.5 font-mono text-xs text-sky-300">
                      {r.app_code}
                    </span>
                    <StatusBadge status={r.status} />
                    <ExecutionModeBadge mode={r.execution_mode} />
                    <span className="rounded bg-indigo-500/15 px-2 py-0.5 text-[11px] text-indigo-300">
                      {STRATEGY_META[r.strategy]?.short || r.strategy}
                    </span>
                  </div>
                  <div className="font-mono text-xs text-slate-400">
                    分支 {r.branch} · Commit {r.commit}
                    {r.artifact ? ` · 产物 ${r.artifact.full_image}` : ""}
                  </div>
                </div>
                <span className="inline-flex items-center gap-1 text-xs text-sky-400">
                  进入 DAG 大屏
                  <ExternalLink className="h-3.5 w-3.5" />
                </span>
              </Link>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
