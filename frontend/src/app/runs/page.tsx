"use client";

import { apiFetch } from "@/lib/api";

import React, { useEffect, useState } from "react";
import Link from "next/link";
import {
  CheckCircle2,
  Clock,
  ExternalLink,
  Loader2,
  PlayCircle,
  ShieldAlert,
  XCircle,
} from "lucide-react";
import { API_BASE, PipelineRun, STRATEGY_META } from "@/lib/types";

function renderStatusPill(status: string) {
  switch (status) {
    case "succeeded":
      return (
        <span className="inline-flex items-center gap-1 rounded-full bg-emerald-500/15 px-2.5 py-0.5 text-xs text-emerald-300">
          <CheckCircle2 className="h-3.5 w-3.5" /> 成功
        </span>
      );
    case "running":
      return (
        <span className="inline-flex items-center gap-1 rounded-full bg-sky-500/15 px-2.5 py-0.5 text-xs text-sky-300">
          <Loader2 className="h-3.5 w-3.5 animate-spin" /> 运行中
        </span>
      );
    case "waiting_approval":
      return (
        <span className="inline-flex items-center gap-1 rounded-full bg-amber-500/15 px-2.5 py-0.5 text-xs text-amber-300">
          <ShieldAlert className="h-3.5 w-3.5" /> 待审批
        </span>
      );
    case "failed":
    case "rejected":
      return (
        <span className="inline-flex items-center gap-1 rounded-full bg-rose-500/15 px-2.5 py-0.5 text-xs text-rose-300">
          <XCircle className="h-3.5 w-3.5" /> {status === "rejected" ? "已拒绝" : "失败"}
        </span>
      );
    default:
      return (
        <span className="inline-flex items-center gap-1 rounded-full bg-slate-800 px-2.5 py-0.5 text-xs text-slate-300">
          <Clock className="h-3.5 w-3.5" /> {status}
        </span>
      );
  }
}

export default function RunsListPage() {
  const [runs, setRuns] = useState<PipelineRun[]>([]);

  useEffect(() => {
    apiFetch(`${API_BASE}/runs`)
      .then((r) => r.json())
      .then((d) => setRuns(d.runs || []))
      .catch(() => {});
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
          className="inline-flex items-center gap-1.5 rounded-xl bg-sky-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-sky-400"
        >
          <PlayCircle className="h-4 w-4" />
          去应用总览触发运行
        </Link>
      </div>

      {runs.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-slate-800 bg-[#0f1629] py-16 text-center">
          <p className="text-sm text-slate-300">目前还没有流水线运行记录。</p>
          <p className="mt-1 text-xs text-slate-500">
            去「应用总览」点击任意应用的「一键触发 CI/CD」即可生成可视化 DAG 运行大屏。
          </p>
        </div>
      ) : (
        <div className="overflow-hidden rounded-2xl border border-slate-800 bg-[#0f1629]">
          <div className="divide-y divide-slate-800/80">
            {runs.map((r) => (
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
                    {renderStatusPill(r.status)}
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
