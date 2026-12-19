"use client";

import React, { useEffect, useState } from "react";
import Link from "next/link";
import { ExternalLink, RotateCcw } from "lucide-react";
import { API_BASE, ReleaseRecord, STRATEGY_META } from "@/lib/types";

export default function ReleasesListPage() {
  const [releases, setReleases] = useState<ReleaseRecord[]>([]);
  const [loadingId, setLoadingId] = useState<number | null>(null);

  const loadReleases = async () => {
    const res = await fetch(`${API_BASE}/releases`).then((r) => r.json());
    setReleases(res.releases || []);
  };

  useEffect(() => {
    loadReleases().catch(() => {});
  }, []);

  const handleRollback = async (id: number) => {
    setLoadingId(id);
    try {
      await fetch(`${API_BASE}/releases/${id}/rollback`, { method: "POST" });
      await loadReleases();
    } finally {
      setLoadingId(null);
    }
  };

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight text-white">发布与一键回滚</h1>
        <p className="mt-1 text-xs text-slate-400">
          每次发布都冻结完整镜像与 K8s YAML 快照，点进任意发布单可查看中文健康诊断，或秒级回滚到历史版本。
        </p>
      </div>

      <div className="overflow-hidden rounded-2xl border border-slate-800 bg-[#0f1629]">
        <div className="divide-y divide-slate-800/80">
          {releases.map((rel) => (
            <div
              key={rel.id}
              className="flex flex-wrap items-center justify-between gap-4 px-5 py-4 transition hover:bg-slate-900/50"
            >
              <div className="space-y-1">
                <div className="flex flex-wrap items-center gap-2">
                  <Link
                    href={`/releases/${rel.id}`}
                    className="font-mono text-sm font-semibold text-white hover:text-sky-300"
                  >
                    Release #{rel.id}
                  </Link>
                  <Link
                    href={`/apps/${rel.app_code}`}
                    className="rounded bg-slate-800 px-2 py-0.5 font-mono text-xs text-sky-300 hover:bg-slate-700"
                  >
                    {rel.app_code}
                  </Link>
                  <span className="rounded bg-slate-800 px-2 py-0.5 text-xs text-slate-300">
                    {rel.environment}
                  </span>
                  <span className="rounded bg-indigo-500/15 px-2 py-0.5 text-xs text-indigo-300">
                    {STRATEGY_META[rel.strategy]?.short || rel.strategy}
                  </span>
                  <span
                    className={`rounded px-2 py-0.5 text-xs ${
                      rel.action === "rollback"
                        ? "bg-amber-500/15 text-amber-300"
                        : "bg-emerald-500/15 text-emerald-300"
                    }`}
                  >
                    {rel.action === "rollback" ? "回滚" : "发布"}
                  </span>
                </div>
                <div className="font-mono text-xs text-slate-400">
                  {rel.previous_image} ──▶ <span className="text-emerald-300">{rel.image}</span>
                </div>
              </div>

              <div className="flex items-center gap-2">
                <Link
                  href={`/releases/${rel.id}`}
                  className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-slate-300 hover:border-sky-500 hover:text-white"
                >
                  诊断与快照
                  <ExternalLink className="h-3.5 w-3.5" />
                </Link>
                <button
                  onClick={() => handleRollback(rel.id)}
                  disabled={loadingId === rel.id}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-1.5 text-xs font-medium text-amber-300 hover:bg-amber-500/20 disabled:opacity-50"
                >
                  <RotateCcw className="h-3.5 w-3.5" />
                  {loadingId === rel.id ? "回滚中..." : "一键回滚"}
                </button>
              </div>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}
