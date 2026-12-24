"use client";
import { useToast } from "@/components/ui/ToastProvider";
import { responseError, apiFetch } from "@/lib/api";
import { useConfirm } from "@/components/ui/ConfirmDialog";
import ExecutionModeBadge from "@/components/ExecutionModeBadge";
import LogViewer from "@/components/ui/LogViewer";
import StatusBadge from "@/components/ui/StatusBadge";
import React, { useEffect, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import {
  AlertTriangle,
  ArrowLeft,
  ArrowRight,
  Ban,
  Check,
  CheckCircle2,
  Clock,
  FileCode2,
  Layers,
  Loader2,
  Share2,
  ShieldAlert,
  Terminal,
  XCircle,
} from "lucide-react";
import {
  API_BASE,
  LogRecord,
  PipelineRun,
  STRATEGY_META,
  StepState,
  StepStatus,
} from "@/lib/types";
import { useGovernance } from "@/components/UserContext";

function stepAppearance(status: StepStatus | string) {
  switch (status) {
    case "succeeded":
      return {
        border: "border-emerald-500/40 bg-emerald-500/[0.06]",
        bar: "bg-emerald-500",
        icon: <CheckCircle2 className="h-4 w-4 text-emerald-400" />,
      };
    case "running":
      return {
        border: "border-sky-500/50 bg-sky-500/[0.08]",
        bar: "bg-sky-500",
        icon: <Loader2 className="h-4 w-4 animate-spin text-sky-400" />,
      };
    case "waiting_approval":
      return {
        border: "border-amber-500/50 bg-amber-500/[0.08]",
        bar: "bg-amber-500",
        icon: <ShieldAlert className="h-4 w-4 text-amber-400" />,
      };
    case "failed":
    case "rejected":
      return {
        border: "border-rose-500/45 bg-rose-500/[0.07]",
        bar: "bg-rose-500",
        icon: <XCircle className="h-4 w-4 text-rose-400" />,
      };
    case "canceled":
    case "skipped":
      return {
        border: "border-slate-800 bg-slate-900/50 opacity-75",
        bar: "bg-slate-600",
        icon: <Ban className="h-4 w-4 text-slate-400" />,
      };
    default:
      return {
        border: "border-slate-800 bg-slate-900/60",
        bar: "bg-slate-600",
        icon: <Clock className="h-4 w-4 text-slate-400" />,
      };
  }
}

export default function RunDetailPage() {
  const confirm = useConfirm();
  const toast = useToast();
  const [canceling, setCanceling] = useState(false);
  const params = useParams<{ id: string }>();
  const runId = params?.id || "";
  const { actorHeaders, refreshGovernance } = useGovernance();

  const [run, setRun] = useState<PipelineRun | null>(null);
  const [selectedStep, setSelectedStep] = useState<string>("");
  const [logs, setLogs] = useState<LogRecord[]>([]);
  const [bottomTab, setBottomTab] = useState<"logs" | "yaml">("logs");
  const [copiedLink, setCopiedLink] = useState(false);
  const [notFound, setNotFound] = useState(false);
  const [actionError, setActionError] = useState("");

  useEffect(() => {
    if (!runId) return;
    apiFetch(`${API_BASE}/runs/${runId}`)
      .then((r) => {
        if (!r.ok) {
          setNotFound(true);
          return null;
        }
        return r.json();
      })
      .then((data: PipelineRun | null) => {
        if (!data) return;
        setRun(data);
        setSelectedStep((prev) => prev || data.steps?.[0]?.key || "");
      })
      .catch(() => setNotFound(true));
  }, [runId]);

  useEffect(() => {
    if (!runId || notFound) return;
    const es = new EventSource(`${API_BASE}/runs/${runId}/events/stream`, { withCredentials: true });
    es.onmessage = (ev) => {
      try {
        const parsed = JSON.parse(ev.data);
        if (parsed.type === "run_update" && parsed.data) {
          const updated: PipelineRun = parsed.data;
          setRun(updated);
          setSelectedStep((prev) => prev || updated.steps?.[0]?.key || "");
        }
      } catch {
        // ignore
      }
    };
    return () => es.close();
  }, [runId, notFound]);

  useEffect(() => {
    if (!runId || !selectedStep) return;
    setLogs([]);
    const es = new EventSource(
      `${API_BASE}/runs/${runId}/steps/${selectedStep}/logs/stream`,
      { withCredentials: true },
    );
    es.onmessage = (ev) => {
      try {
        const parsed = JSON.parse(ev.data);
        if (parsed.type === "log" && parsed.data) {
          const rec: LogRecord = parsed.data;
          setLogs((prev) => (prev.some((l) => l.seq === rec.seq) ? prev : [...prev, rec]));
        }
      } catch {
        // ignore
      }
    };
    return () => es.close();
  }, [runId, selectedStep]);

  const handleApprove = async (stepKey: string, approved: boolean) => {
    setActionError("");
    const res = await apiFetch(`${API_BASE}/runs/${runId}/steps/${stepKey}/approve`, {
      method: "POST",
      headers: { "Content-Type": "application/json", ...actorHeaders() },
      body: JSON.stringify({
        approved,
        comment: approved ? "Approved via Run Detail Page" : "Rejected via Run Detail Page",
      }),
    });
    if (!res.ok) {
      const errData = await res.json().catch(() => ({}));
      setActionError(errData.error || "审批操作被拒绝");
    }
    await refreshGovernance();
  };

  const handleCancel = async () => {
    if (
      !(await confirm({
        title: "中止流水线",
        target: `运行单 #${runId}`,
        warning: "正在执行的流水线将收到中止请求。",
      }))
    )
      return;
    setCanceling(true);
    try {
      const res = await apiFetch(`${API_BASE}/runs/${runId}/cancel`, { method: "POST", headers: actorHeaders() });
      if (!res.ok) throw await responseError(res, "中止流水线失败");
      toast("success", "已提交中止请求。");
    } catch (error) {
      toast("error", error instanceof Error ? error.message : "中止流水线失败。");
    } finally {
      setCanceling(false);
    }
  };

  const handleShare = async () => {
    await navigator.clipboard.writeText(window.location.href);
    setCopiedLink(true);
    setTimeout(() => setCopiedLink(false), 1800);
  };

  if (notFound) {
    return (
      <div className="kd-surface rounded-xl p-10 text-center">
        <p className="text-sm text-slate-300">未找到流水线运行 #{runId}。</p>
        <Link
          href="/runs"
          className="mt-4 inline-flex h-8 items-center gap-1.5 rounded-lg bg-sky-500 px-4 text-xs font-medium text-white"
        >
          <ArrowLeft className="h-3.5 w-3.5" /> 返回流水线列表
        </Link>
      </div>
    );
  }

  if (!run) {
    return (
      <div className="kd-surface animate-pulse space-y-4 rounded-xl p-6" role="status">
        <div className="kd-skeleton h-5 w-52" />
        <div className="kd-skeleton h-28 w-full" />
        <div className="kd-skeleton h-64 w-full" />
      </div>
    );
  }

  const layersMap = new Map<number, StepState[]>();
  (run.steps || []).forEach((s) => {
    const arr = layersMap.get(s.layer) || [];
    arr.push(s);
    layersMap.set(s.layer, arr);
  });
  const sortedLayers = Array.from(layersMap.entries()).sort((a, b) => a[0] - b[0]);

  return (
    <div className="space-y-5">
      {actionError && (
        <div role="alert" className="flex items-center gap-2 rounded-xl border border-rose-500/30 bg-rose-500/10 px-4 py-3 text-xs text-rose-300">
          <AlertTriangle className="h-4 w-4 shrink-0 text-rose-400" aria-hidden="true" />
          <span>{actionError}</span>
        </div>
      )}

      {/* Run Summary Header */}
      <section className="kd-surface rounded-xl p-5">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-2">
            <div className="flex flex-wrap items-center gap-2.5">
              <h1 className="font-mono text-xl font-semibold tracking-tight text-white">
                {run.app_code} · Run #{run.run_number}
              </h1>
              <StatusBadge status={run.status} />
              <ExecutionModeBadge mode={run.execution_mode} />
              <span className="rounded-md border border-indigo-500/25 bg-indigo-500/10 px-2 py-0.5 text-[11px] font-medium text-indigo-300">
                {STRATEGY_META[run.strategy]?.name || run.strategy}
              </span>
            </div>
            <p className="font-mono text-xs text-slate-400">
              分支 {run.branch} · Commit {run.commit || "未指定"}
              {run.artifact?.build_context === "demo-context" ? " · 示例构建上下文" : ""}
              {run.artifact ? ` · 制品 ${run.artifact.full_image}` : ""}
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={handleShare}
              className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900/60 px-3 text-xs font-medium text-slate-300 transition hover:border-slate-600 hover:text-white"
            >
              {copiedLink ? (
                <Check className="h-3.5 w-3.5 text-emerald-400" />
              ) : (
                <Share2 className="h-3.5 w-3.5" />
              )}
              {copiedLink ? "已复制链接" : "复制分享链接"}
            </button>
            {["running", "waiting_approval"].includes(run.status) && (
              <button
                type="button"
                onClick={handleCancel}
                disabled={canceling}
                className="inline-flex h-8 items-center rounded-lg border border-rose-500/35 bg-rose-500/10 px-3 text-xs font-medium text-rose-300 transition hover:bg-rose-500/20 disabled:opacity-50"
              >
                中止流水线
              </button>
            )}
            <Link
              href={`/apps/${run.app_code}`}
              className="inline-flex h-8 items-center gap-1 rounded-lg border border-slate-700 bg-slate-900/60 px-3 text-xs font-medium text-slate-200 transition hover:border-slate-600 hover:text-white"
            >
              应用工作台 →
            </Link>
          </div>
        </div>
      </section>

      {/* Precision Visual DAG Topology Graph */}
      <section className="kd-surface rounded-xl p-5">
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Layers className="h-4 w-4 text-sky-400" aria-hidden="true" />
            <h2 className="text-sm font-semibold tracking-tight text-white">DAG 流水线拓扑图</h2>
          </div>
          <span className="text-[11px] text-slate-400">点击任意节点查看实时步骤日志</span>
        </div>

        <div className="overflow-x-auto pb-2">
          <div className="flex min-w-max items-center gap-3">
            {sortedLayers.map(([layerIdx, layerSteps], colIdx) => (
              <React.Fragment key={layerIdx}>
                <div className="flex flex-col gap-3">
                  {layerSteps.map((step) => {
                    const ui = stepAppearance(step.status);
                    const isSelected = selectedStep === step.key;
                    return (
                      <div
                        key={step.key}
                        className={`relative w-56 overflow-hidden rounded-xl border transition-all ${ui.border} ${
                          isSelected ? "ring-2 ring-sky-500/70" : "hover:border-slate-600"
                        }`}
                      >
                        <div className={`h-0.5 w-full ${ui.bar}`} />
                        <div className="p-3.5">
                          <button
                            type="button"
                            aria-pressed={isSelected}
                            onClick={() => {
                              setSelectedStep(step.key);
                              setBottomTab("logs");
                            }}
                            className="w-full text-left"
                          >
                            <span className="flex items-center justify-between gap-2">
                              <span className="font-mono text-[10px] font-medium tracking-wider text-slate-400 uppercase">
                                {step.type}
                              </span>
                              {ui.icon}
                            </span>
                            <span className="mt-1.5 block text-[13px] font-semibold text-white">
                              {step.name}
                            </span>
                            <span className="mt-2.5 flex items-center justify-between gap-2 text-xs">
                              <StatusBadge status={step.status} />
                              {step.depends_on?.length > 0 && (
                                <span className="truncate font-mono text-[10px] text-slate-500">
                                  ← {step.depends_on.join(", ")}
                                </span>
                              )}
                            </span>
                          </button>

                          {step.status === "waiting_approval" && (
                            <div className="mt-3 flex gap-2 border-t border-slate-800/80 pt-2.5">
                              <button
                                type="button"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  handleApprove(step.key, true);
                                }}
                                className="inline-flex h-7 flex-1 items-center justify-center rounded-md bg-emerald-500 text-xs font-medium text-white transition hover:bg-emerald-400"
                              >
                                审批通过
                              </button>
                              <button
                                type="button"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  handleApprove(step.key, false);
                                }}
                                className="inline-flex h-7 flex-1 items-center justify-center rounded-md bg-rose-600 text-xs font-medium text-white transition hover:bg-rose-500"
                              >
                                拒绝
                              </button>
                            </div>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>
                {colIdx < sortedLayers.length - 1 && (
                  <div className="flex items-center text-slate-500/70 select-none" aria-hidden="true">
                    <span className="h-px w-4 bg-current" />
                    <ArrowRight className="-ml-1 h-3.5 w-3.5" />
                  </div>
                )}
              </React.Fragment>
            ))}
          </div>
        </div>
      </section>

      {/* Live SSE Log Terminal + Rendered YAML */}
      <section className="kd-surface rounded-xl p-5">
        <div className="mb-4 flex flex-wrap items-center gap-1.5 border-b border-slate-800 pb-3">
          <button
            type="button"
            onClick={() => setBottomTab("logs")}
            className={`inline-flex h-8 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition ${
              bottomTab === "logs"
                ? "bg-sky-500/15 text-sky-300"
                : "text-slate-400 hover:bg-slate-800/60 hover:text-white"
            }`}
          >
            <Terminal className="h-3.5 w-3.5" aria-hidden="true" />
            实时步骤日志 (<span className="font-mono">{selectedStep || "—"}</span>)
          </button>
          <button
            type="button"
            onClick={() => setBottomTab("yaml")}
            className={`inline-flex h-8 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition ${
              bottomTab === "yaml"
                ? "bg-sky-500/15 text-sky-300"
                : "text-slate-400 hover:bg-slate-800/60 hover:text-white"
            }`}
          >
            <FileCode2 className="h-3.5 w-3.5" aria-hidden="true" />
            渲染 K8s YAML
          </button>
        </div>

        {bottomTab === "logs" ? (
          <LogViewer
            key={selectedStep}
            lines={logs}
            filename={`run-${runId}-${selectedStep}.log`}
            empty="等待该步骤产生实时日志…"
          />
        ) : (
          <pre className="kd-code-surface h-80 overflow-auto rounded-xl border p-4 font-mono text-xs leading-relaxed text-emerald-300">
            {run.rendered_yaml || "流水线执行到 K8s 部署步骤后将在此展示完整 YAML 快照。"}
          </pre>
        )}
      </section>
    </div>
  );
}
