"use client";

import BlueGreenControls from "@/components/BlueGreenControls";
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
  ArrowRight,
  Check,
  CheckCircle2,
  CircleAlert,
  Clock,
  Copy,
  FileCode2,
  HeartPulse,
  Lightbulb,
  RotateCcw,
  TriangleAlert,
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
  const [copiedYaml, setCopiedYaml] = useState(false);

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
      if (
        !(await confirm({
          title: "回滚发布",
          target: `${release.app_code} / ${release.environment} / #${release.id}`,
          warning: "此操作将使用所选版本快照重新部署该环境，可能影响正在运行的服务。",
          imageDiff,
        }))
      )
        return;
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
      <div className="kd-surface rounded-xl p-10 text-center">
        <p className="text-sm text-slate-300">未找到发布单 #{id}。</p>
        <Link
          href="/releases"
          className="mt-4 inline-flex h-8 items-center gap-1.5 rounded-lg bg-sky-500 px-4 text-xs font-medium text-white"
        >
          <ArrowLeft className="h-3.5 w-3.5" /> 返回发布列表
        </Link>
      </div>
    );
  }

  if (!detail) {
    return (
      <div className="kd-surface animate-pulse space-y-4 rounded-xl p-6" role="status">
        <div className="kd-skeleton h-5 w-52" />
        <div className="kd-skeleton h-20 w-full" />
        <div className="kd-skeleton h-64 w-full" />
      </div>
    );
  }

  const tone =
    detail.action === "rollback" && detail.status === "succeeded"
      ? "warning"
      : getStatus(detail.status)[1];
  const DiagnosticIcon =
    tone === "success"
      ? CheckCircle2
      : tone === "error"
      ? CircleAlert
      : tone === "warning"
      ? TriangleAlert
      : Clock;

  return (
    <div className="space-y-5">
      {rollbackError && (
        <p role="alert" className="rounded-xl border border-rose-500/35 bg-rose-500/10 px-4 py-3 text-xs text-rose-300">
          {rollbackError}
        </p>
      )}

      {/* Release Summary Card */}
      <section className="kd-surface rounded-xl p-5">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-2">
            <div className="flex flex-wrap items-center gap-2.5">
              <h1 className="font-mono text-xl font-semibold tracking-tight text-white">
                Release #{detail.id} · {detail.app_code}
              </h1>
              <span className="rounded-md border border-slate-800 bg-slate-900/70 px-2 py-0.5 font-mono text-xs uppercase text-slate-300">
                {detail.environment}
              </span>
              <StatusBadge status={detail.status} />
              <ExecutionModeBadge mode={detail.execution_mode} />
              <span className="rounded-md border border-indigo-500/25 bg-indigo-500/10 px-2 py-0.5 text-[11px] font-medium text-indigo-300">
                {STRATEGY_META[detail.strategy]?.name || detail.strategy}
              </span>
              <span className="text-xs text-slate-400">
                {detail.action === "rollback"
                  ? "版本回滚"
                  : detail.action === "promote"
                  ? "制品晋级"
                  : "正常发布"}
              </span>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <Link
              href={`/apps/${encodeURIComponent(detail.app_code)}`}
              className="inline-flex h-8 items-center rounded-lg border border-slate-700 bg-slate-900/60 px-3 text-xs font-medium text-slate-300 transition hover:border-slate-600 hover:text-white"
            >
              应用工作台
            </Link>
            <button
              type="button"
              onClick={handleRollback}
              aria-disabled={rollingBack}
              className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition active:scale-[0.985] hover:bg-amber-400 aria-disabled:opacity-50"
            >
              <RotateCcw className="h-3.5 w-3.5" aria-hidden="true" />
              {rollingBack ? "正在执行回滚…" : "回滚到此版本快照"}
            </button>
          </div>
        </div>

        {/* Image Diff Bar */}
        <div className="mt-4 flex flex-wrap items-center gap-2 rounded-lg border border-slate-800 bg-slate-900/50 px-3.5 py-2.5 font-mono text-xs">
          <span className="text-[11px] font-sans font-medium text-slate-400">镜像变更</span>
          <span className="break-all text-slate-400">{detail.previous_image}</span>
          <ArrowRight className="h-3.5 w-3.5 shrink-0 text-slate-500" aria-hidden="true" />
          <span className="break-all font-semibold text-emerald-300">{detail.image}</span>
        </div>
      </section>

      {(detail.strategy === "blue_green" || detail.bluegreen_state) && (
        <BlueGreenControls
          key={`bg-${detail.id}`}
          release={detail}
          onUpdate={async (record) => {
            setDetail((previous) =>
              previous?.id === record.id ? { ...record, diagnostic: previous.diagnostic } : previous,
            );
            await apiFetch(`${API_BASE}/releases/${record.id}`, { cache: "no-store" })
              .then((response) => (response.ok ? response.json() : null))
              .then((fresh) => {
                if (fresh) setDetail((previous) => (previous?.id === record.id ? fresh : previous));
              })
              .catch(() => {});
          }}
        />
      )}

      {(detail.strategy === "canary" || detail.canary_state) && (
        <CanaryControls
          key={detail.id}
          release={detail}
          onUpdate={async (record) => {
            setDetail((previous) =>
              previous?.id === record.id ? { ...record, diagnostic: previous.diagnostic } : previous,
            );
            await apiFetch(`${API_BASE}/releases/${record.id}`, { cache: "no-store" })
              .then((response) => (response.ok ? response.json() : null))
              .then((fresh) => {
                if (fresh) setDetail((previous) => (previous?.id === record.id ? fresh : previous));
              })
              .catch(() => {});
          }}
        />
      )}

      {/* K8s Diagnostic Card */}
      {!detail.canary_state && (
        <section className={`kd-tone-${tone} kd-tinted rounded-xl border p-5`}>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <HeartPulse className="h-4.5 w-4.5" aria-hidden="true" />
              <h2 className="text-sm font-semibold text-white">K8s 发布健康诊断</h2>
            </div>
            <span className="kd-tinted inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-medium">
              <DiagnosticIcon className="h-3.5 w-3.5" aria-hidden="true" />
              {detail.diagnostic.health_score}
            </span>
          </div>
          <p className="mt-2.5 text-xs leading-relaxed text-slate-200">{detail.diagnostic.summary}</p>
          <div className="mt-3 space-y-1.5 rounded-lg border border-slate-800 bg-slate-900/60 p-3.5 font-mono text-xs text-slate-200">
            {detail.diagnostic.pod_events.map((evt, idx) => (
              <div key={idx} className="flex items-start gap-2">
                <DiagnosticIcon className={`kd-tone-${tone} mt-0.5 h-3.5 w-3.5 shrink-0`} aria-hidden="true" />
                <span>{evt}</span>
              </div>
            ))}
          </div>
          <p className="mt-3 flex items-center gap-1.5 text-xs text-slate-400">
            <Lightbulb className="h-3.5 w-3.5 shrink-0 text-amber-400" aria-hidden="true" />
            <span>建议：{detail.diagnostic.suggestion}</span>
          </p>
        </section>
      )}

      {/* Frozen K8s YAML Snapshot */}
      <section className="kd-surface overflow-hidden rounded-xl">
        <div className="flex items-center justify-between border-b border-slate-800 px-5 py-3.5">
          <div className="flex items-center gap-2">
            <FileCode2 className="h-4 w-4 text-sky-400" aria-hidden="true" />
            <h2 className="text-sm font-semibold text-white">冻结 K8s YAML 快照</h2>
          </div>
          <button
            type="button"
            onClick={async () => {
              await navigator.clipboard.writeText(detail.rendered_yaml || "");
              setCopiedYaml(true);
              setTimeout(() => setCopiedYaml(false), 1800);
            }}
            className="inline-flex h-7 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900/60 px-2.5 text-xs text-slate-300 transition hover:text-white"
          >
            {copiedYaml ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
            {copiedYaml ? "已复制" : "复制 YAML"}
          </button>
        </div>
        <div className="p-4">
          <pre className="kd-code-surface max-h-96 overflow-auto rounded-xl border p-4 font-mono text-xs leading-relaxed text-emerald-300">
            {detail.rendered_yaml}
          </pre>
        </div>
      </section>
    </div>
  );
}
