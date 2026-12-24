"use client";
import { useToast } from "@/components/ui/ToastProvider";
import { responseError } from "@/lib/api";
import { useConfirm } from "@/components/ui/ConfirmDialog";

import ExecutionModeBadge from "@/components/ExecutionModeBadge";

import { apiFetch } from "@/lib/api";

import React, { useEffect, useRef, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import {
  AlertTriangle,
  ArrowLeft,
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

function statusBadge(status: StepStatus | string) {
  switch (status) {
    case "succeeded":
      return {
        ring: "border-emerald-500/60 bg-emerald-500/10 text-emerald-300",
        label: "成功",
        icon: <CheckCircle2 className="h-4 w-4 text-emerald-400" />,
      };
    case "running":
      return {
        ring: "border-sky-500/70 bg-sky-500/15 text-sky-200 shadow-lg shadow-sky-500/10",
        label: "运行中",
        icon: <Loader2 className="h-4 w-4 animate-spin text-sky-400" />,
      };
    case "waiting_approval":
      return {
        ring: "border-amber-400/80 bg-amber-500/15 text-amber-200 shadow-lg shadow-amber-500/10",
        label: "待审批",
        icon: <ShieldAlert className="h-4 w-4 text-amber-400" />,
      };
    case "failed":
    case "rejected":
      return {
        ring: "border-rose-500/70 bg-rose-500/15 text-rose-200",
        label: status === "rejected" ? "已拒绝" : "失败",
        icon: <XCircle className="h-4 w-4 text-rose-400" />,
      };
    case "canceled":
    case "skipped":
      return {
        ring: "border-slate-700 bg-slate-800/50 text-slate-400",
        label: status === "canceled" ? "已取消" : "已跳过",
        icon: <Ban className="h-4 w-4 text-slate-400" />,
      };
    default:
      return {
        ring: "border-slate-700/80 bg-slate-900/70 text-slate-300",
        label: "等待中",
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
  const logEndRef = useRef<HTMLDivElement>(null);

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
      `${API_BASE}/runs/${runId}/steps/${selectedStep}/logs/stream`, { withCredentials: true }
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

  useEffect(() => {
    logEndRef.current?.scrollIntoView({ behavior: "smooth" });
  }, [logs]);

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
    if (!await confirm({ title: "中止流水线", target: `运行单 #${runId}`, warning: "正在执行的流水线将收到中止请求。" })) return;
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
      <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-10 text-center">
        <p className="text-sm text-slate-300">未找到流水线运行 #{runId}。</p>
        <Link
          href="/runs"
          className="mt-4 inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-4 py-2 text-xs font-semibold text-white"
        >
          <ArrowLeft className="h-3.5 w-3.5" /> 返回流水线列表
        </Link>
      </div>
    );
  }

  if (!run) {
    return (
      <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-10 text-center text-sm text-slate-400">
        正在连接实时 DAG 流...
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
    <div className="space-y-6">
      {/* Breadcrumb & Top Actions */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2 text-xs text-slate-400">
          <Link href="/runs" className="inline-flex items-center gap-1 hover:text-sky-300">
            <ArrowLeft className="h-3.5 w-3.5" />
            流水线记录
          </Link>
          <span>/</span>
          <Link href={`/apps/${run.app_code}`} className="font-mono hover:text-sky-300">
            {run.app_code}
          </Link>
          <span>/</span>
          <span className="font-mono text-white">Run #{run.run_number}</span>
        </div>

        <div className="flex items-center gap-2">
          <button
            onClick={handleShare}
            className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-slate-300 hover:border-sky-500 hover:text-white"
          >
            {copiedLink ? (
              <Check className="h-3.5 w-3.5 text-emerald-400" />
            ) : (
              <Share2 className="h-3.5 w-3.5" />
            )}
            {copiedLink ? "已复制审批链接" : "复制分享/审批链接"}
          </button>
          {["running", "waiting_approval"].includes(run.status) && (
            <button
              onClick={handleCancel}
              disabled={canceling}
              className="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-1.5 text-xs text-rose-300 hover:bg-rose-500/20"
            >
              中止流水线
            </button>
          )}
        </div>
      </div>

      {/* Run Summary Banner */}
      {actionError && (
        <div className="flex items-center gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-4 py-3 text-xs text-rose-200">
          <AlertTriangle className="h-4 w-4 shrink-0 text-rose-400" aria-hidden="true" />
          <span>{actionError}</span>
        </div>
      )}
      <section className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div>
            <div className="flex flex-wrap items-center gap-2.5">
              <h1 className="text-xl font-semibold text-white">
                {run.app_code} · Run #{run.run_number}
              </h1>
              <span className="rounded-full border border-sky-500/30 bg-sky-500/15 px-3 py-0.5 text-xs font-medium text-sky-300">
                {run.status}
              </span>
              <ExecutionModeBadge mode={run.execution_mode} />
              <span className="rounded-full border border-indigo-500/30 bg-indigo-500/10 px-2.5 py-0.5 text-xs text-indigo-300">
                生产策略：{STRATEGY_META[run.strategy]?.name || run.strategy}
              </span>
            </div>
            <p className="mt-1.5 font-mono text-xs text-slate-400">
              分支：{run.branch} · Commit：{run.commit || "未指定"} {run.artifact?.build_context === "demo-context" && "· 示例构建上下文"}
              {run.artifact ? ` · 制品镜像：${run.artifact.full_image}` : ""}
            </p>
          </div>
          <Link
            href={`/apps/${run.app_code}`}
            className="rounded-lg border border-slate-700 bg-slate-900 px-3.5 py-2 text-xs text-slate-300 hover:border-sky-500 hover:text-white"
          >
            打开应用工作台 →
          </Link>
        </div>
      </section>

      {/* Full-Width Visual DAG Graph */}
      <section className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5 shadow-xl">
        <div className="mb-4 flex items-center gap-2">
          <Layers className="h-5 w-5 text-sky-400" />
          <h2 className="font-semibold text-white">实时 DAG 拓扑执行图</h2>
          <span className="text-xs text-slate-400">（点击任意节点在下方查看该步骤实时日志）</span>
        </div>
        <div className="overflow-x-auto pb-2">
          <div className="flex min-w-max items-center gap-5">
            {sortedLayers.map(([layerIdx, layerSteps], colIdx) => (
              <React.Fragment key={layerIdx}>
                <div className="flex flex-col gap-3">
                  {layerSteps.map((step) => {
                    const ui = statusBadge(step.status);
                    const isSelected = selectedStep === step.key;
                    return (
                      <div
                        key={step.key}
                        onClick={() => {
                          setSelectedStep(step.key);
                          setBottomTab("logs");
                        }}
                        className={`w-56 cursor-pointer rounded-xl border p-3.5 transition ${ui.ring} ${
                          isSelected ? "ring-2 ring-sky-400" : "hover:border-slate-500"
                        }`}
                      >
                        <div className="flex items-center justify-between gap-2">
                          <span className="text-[11px] font-medium uppercase tracking-wider opacity-75">
                            {step.type}
                          </span>
                          {ui.icon}
                        </div>
                        <div className="mt-1.5 text-sm font-semibold text-white">{step.name}</div>
                        <div className="mt-2 flex items-center justify-between text-xs opacity-80">
                          <span>{ui.label}</span>
                          {step.depends_on?.length > 0 && (
                            <span className="truncate font-mono text-[10px] opacity-70">
                              ← {step.depends_on.join(", ")}
                            </span>
                          )}
                        </div>
                        {step.status === "waiting_approval" && (
                          <div className="mt-3 flex gap-2">
                            <button
                              onClick={(e) => {
                                e.stopPropagation();
                                handleApprove(step.key, true);
                              }}
                              className="flex-1 rounded-md bg-emerald-500 px-2 py-1.5 text-xs font-semibold text-slate-950 hover:bg-emerald-400"
                            >
                              审批通过
                            </button>
                            <button
                              onClick={(e) => {
                                e.stopPropagation();
                                handleApprove(step.key, false);
                              }}
                              className="flex-1 rounded-md bg-rose-500/80 px-2 py-1.5 text-xs font-semibold text-white hover:bg-rose-500"
                            >
                              拒绝
                            </button>
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>
                {colIdx < sortedLayers.length - 1 && (
                  <div className="select-none text-slate-600">──▶</div>
                )}
              </React.Fragment>
            ))}
          </div>
        </div>
      </section>

      {/* Live SSE Log Terminal + Rendered YAML */}
      <section className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5 shadow-xl">
        <div className="mb-4 flex items-center gap-2 border-b border-slate-800 pb-3">
          <button
            onClick={() => setBottomTab("logs")}
            className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-medium ${
              bottomTab === "logs"
                ? "bg-sky-500/15 text-sky-300"
                : "text-slate-400 hover:text-white"
            }`}
          >
            <Terminal className="h-4 w-4" />
            实时步骤日志 ({selectedStep || "-"})
          </button>
          <button
            onClick={() => setBottomTab("yaml")}
            className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-medium ${
              bottomTab === "yaml"
                ? "bg-sky-500/15 text-sky-300"
                : "text-slate-400 hover:text-white"
            }`}
          >
            <FileCode2 className="h-4 w-4" />
            本次发布渲染的 K8s YAML
          </button>
        </div>

        {bottomTab === "logs" ? (
          <div className="h-80 overflow-y-auto rounded-xl border border-slate-800 bg-[#070b14] p-4 font-mono text-xs leading-6">
            {logs.length === 0 ? (
              <p className="text-slate-500">等待该步骤产生实时日志...</p>
            ) : (
              logs.map((l) => (
                <div key={l.seq} className="flex gap-3">
                  <span className="select-none text-slate-600">
                    {String(l.seq).padStart(3, "0")}
                  </span>
                  <span
                    className={
                      l.level === "warn"
                        ? "text-amber-300"
                        : l.level === "error"
                        ? "text-rose-400"
                        : "text-slate-200"
                    }
                  >
                    {l.message}
                  </span>
                </div>
              ))
            )}
            <div ref={logEndRef} />
          </div>
        ) : (
          <pre className="h-80 overflow-auto rounded-xl border border-slate-800 bg-[#070b14] p-4 font-mono text-xs text-emerald-300">
            {run.rendered_yaml || "流水线执行到 K8s 部署步骤后将在此展示完整 YAML 快照。"}
          </pre>
        )}
      </section>
    </div>
  );
}
