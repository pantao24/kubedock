"use client";
import CanaryControls from "@/components/CanaryControls";
import StatusBadge, { getStatus } from "@/components/ui/StatusBadge";
import { useConfirm } from "@/components/ui/ConfirmDialog";

import ExecutionModeBadge from "@/components/ExecutionModeBadge";

import { apiFetch, getRollbackImageDiff, rollbackRelease } from "@/lib/api";

import React, { useEffect, useState } from "react";
import { useGovernance } from "@/components/UserContext";
import Link from "next/link";
import { useParams, useRouter } from "next/navigation";
import {
  ArrowLeft,
  CheckCircle2,
  CircleAlert,
  Clock,
  TriangleAlert,
  FileCode2,
  HeartPulse,
  Lightbulb,
  RotateCcw,
} from "lucide-react";
import { API_BASE, ReleaseDetail, STRATEGY_META } from "@/lib/types";

export default function ReleaseDetailPage() {
  const confirm = useConfirm();
  const params = useParams<{ id: string }>();
  const router = useRouter();
  const { actorHeaders } = useGovernance();
  const id = params?.id || "";

  const [detail, setDetail] = useState<ReleaseDetail | null>(null);
  const [rollingBack, setRollingBack] = useState(false);
  const [notFound, setNotFound] = useState(false);

  useEffect(() => {
    if (!id) return;
    apiFetch(`${API_BASE}/releases/${id}`)
      .then((r) => {
        if (!r.ok) {
          setNotFound(true);
          return null;
        }
        return r.json();
      })
      .then((d) => {
        if (d) setDetail(d);
      })
      .catch(() => setNotFound(true));
  }, [id]);

  const [rollbackError, setRollbackError] = useState("");
  const handleRollback = async () => {
    if (!detail) return;
    const release = detail;
    if (rollingBack) return;
    setRollingBack(true);
    setRollbackError("");
    try {
      const imageDiff = await getRollbackImageDiff(release);
      if (!await confirm({
        title: "回滚发布",
        target: `${release.app_code} / ${release.environment} / #${release.id}`,
        warning: "此操作将使用所选版本快照重新部署该环境，可能影响正在运行的服务。",
        imageDiff,
      })) return;
      const rec = await rollbackRelease(detail.id, actorHeaders());
      router.push(`/releases/${rec.id}`);
    } catch (err) {
      setRollbackError(err instanceof Error ? err.message : "回滚请求失败，请核对发布记录。");
    } finally {
      setRollingBack(false);
    }
  };

  if (notFound) {
    return (
      <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-10 text-center">
        <p className="text-sm text-slate-300">未找到发布单 #{id}。</p>
        <Link
          href="/releases"
          className="mt-4 inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-4 py-2 text-xs font-semibold text-white"
        >
          <ArrowLeft className="h-3.5 w-3.5" /> 返回发布列表
        </Link>
      </div>
    );
  }

  if (!detail) {
    return (
      <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-10 text-center text-sm text-slate-400">
        正在加载发布诊断详情...
      </div>
    );
  }

  const tone = detail.action === "rollback" && detail.status === "succeeded" ? "warning" : getStatus(detail.status)[1];
  const DiagnosticIcon = tone === "success" ? CheckCircle2
    : tone === "error" ? CircleAlert : tone === "warning" ? TriangleAlert : Clock;

  return (
    <div className="space-y-6">
      {rollbackError && <p role="alert" className="rounded-lg border border-rose-500/40 bg-rose-500/10 p-3 text-sm text-rose-300">{rollbackError}</p>}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-lg font-semibold text-white">发布单 #{detail.id}</h1>

        <button
          onClick={handleRollback}
          aria-disabled={rollingBack}
          className="inline-flex items-center gap-1.5 rounded-xl bg-amber-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-amber-400 aria-disabled:opacity-50"
        >
          <RotateCcw className="h-4 w-4" />
          {rollingBack ? "正在执行回滚..." : "一键回滚到此版本快照"}
        </button>
      </div>

      {/* Release Summary */}
      <section className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
        <div className="flex flex-wrap items-center gap-2.5">
          <h1 className="text-xl font-semibold text-white">
            Release #{detail.id} · {detail.app_code} ({detail.environment})
          </h1>
          <span className="inline-flex items-center gap-1.5 text-xs">
            <ExecutionModeBadge mode={detail.execution_mode} /> {detail.action === "rollback" ? "版本回滚" : "正常发布"}
          </span>
          <StatusBadge status={detail.status} />
          <span className="rounded-full border border-indigo-500/30 bg-indigo-500/10 px-2.5 py-0.5 text-xs text-indigo-300">
            {STRATEGY_META[detail.strategy]?.name || detail.strategy}
          </span>
        </div>
        <div className="mt-3 rounded-xl border border-slate-800 bg-slate-900/60 px-4 py-3 font-mono text-xs text-slate-300">
          镜像变更：{detail.previous_image} ──▶{" "}
          <span className="font-semibold text-emerald-300">{detail.image}</span>
        </div>
      </section>

      {(detail.strategy === "canary" || detail.canary_state) && (
        <CanaryControls key={detail.id} release={detail} onUpdate={async (record) => {
          setDetail((previous) => previous?.id === record.id ? { ...record, diagnostic: previous.diagnostic } : previous);
          await apiFetch(`${API_BASE}/releases/${record.id}`, { cache: "no-store" })
            .then((response) => response.ok ? response.json() : null)
            .then((fresh) => {
              if (fresh) setDetail((previous) => previous?.id === record.id ? fresh : previous);
            })
            .catch(() => {});
        }} />
      )}

      {/* Plain-Chinese K8s Diagnostic Card */}
      {!detail.canary_state && <section className={`kd-tone-${tone} kd-tinted rounded-2xl border p-5`}>
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2">
            <HeartPulse className="h-5 w-5" />
            <h2 className="text-sm font-semibold text-white">K8s 发布健康诊断（白话事件翻译）</h2>
          </div>
          <span className="inline-flex items-center gap-1 rounded-full kd-tinted px-3 py-0.5 text-xs font-medium">
            <DiagnosticIcon className="h-3.5 w-3.5" />
            {detail.diagnostic.health_score}
          </span>
        </div>
        <p className="mt-2.5 text-xs leading-6 text-slate-200">{detail.diagnostic.summary}</p>
        <div className="mt-3 space-y-1.5 rounded-xl border border-slate-800 bg-slate-900/60 p-3.5 font-mono text-xs">
          {detail.diagnostic.pod_events.map((evt, idx) => (
            <div key={idx} className="flex items-start gap-2">
              <DiagnosticIcon className="mt-0.5 h-3.5 w-3.5 shrink-0" />
              <span>{evt}</span>
            </div>
          ))}
        </div>
        <p className="mt-3 flex items-center gap-1.5 text-xs text-slate-400">
          <Lightbulb className="h-3.5 w-3.5 shrink-0 text-amber-400" aria-hidden="true" />
          <span>建议：{detail.diagnostic.suggestion}</span>
        </p>
      </section>}

      {/* Frozen K8s YAML Snapshot */}
      <section className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
        <div className="mb-3 flex items-center gap-2">
          <FileCode2 className="h-4 w-4 text-sky-400" />
          <h2 className="text-sm font-semibold text-white">本次发布的冻结 K8s YAML 快照</h2>
        </div>
        <pre className="max-h-96 overflow-auto rounded-xl border border-slate-800 bg-[#070b14] p-4 font-mono text-xs text-emerald-300">
          {detail.rendered_yaml}
        </pre>
      </section>
    </div>
  );
}
