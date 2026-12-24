"use client";

import React, { useMemo } from "react";
import {
  AlertCircle,
  CheckCircle2,
  Clock,
  Cpu,
  Flag,
  GitBranch,
  Play,
  ShieldCheck,
  Snowflake,
  Terminal,
} from "lucide-react";
import {
  WORKFLOW_NODE_META,
  WorkflowEdge,
  WorkflowGraph,
  WorkflowInstance,
  WorkflowNode,
  WorkflowNodeExecution,
  WorkflowNodeType,
  computeWorkflowGraphLayout,
  getNodeVisualState,
} from "@/lib/itsmWorkflow";

const NODE_ICONS: Record<WorkflowNodeType, React.ComponentType<{ className?: string }>> = {
  start: Play,
  gateway: GitBranch,
  approval: ShieldCheck,
  freeze_gate: Snowflake,
  script_task: Terminal,
  service_task: Cpu,
  end: Flag,
};

interface Props {
  graph: WorkflowGraph;
  mode?: "editor" | "runtime" | "preview";
  selectedNodeKey?: string | null;
  selectedEdgeIndex?: number | null;
  instance?: Pick<WorkflowInstance, "status" | "current_node_keys"> | null;
  nodeExecutions?: WorkflowNodeExecution[];
  onSelectNode?: (nodeKey: string) => void;
  onSelectEdge?: (edgeIndex: number) => void;
  className?: string;
}

function summarizeNode(node: WorkflowNode): string {
  switch (node.type) {
    case "start":
      return "表单触发入口";
    case "gateway":
      return "XOR 条件分支";
    case "approval": {
      const mode = node.approval?.mode === "all" ? "会签(全票)" : "或签(任一)";
      const sla = node.approval?.timeout_hours ? `${node.approval.timeout_hours}h` : "";
      return [mode, sla].filter(Boolean).join(" · ");
    }
    case "freeze_gate":
      return `环境 ${node.freeze_gate?.environment_expr || "prod"}`;
    case "script_task":
      return node.script_task?.script_code
        ? `脚本 ${node.script_task.script_code}`
        : `内联 ${node.script_task?.language || "shell"}`;
    case "service_task":
      return node.service_task?.action || "平台动作";
    case "end":
      return "流程结束";
    default:
      return node.key;
  }
}

function edgeDisplayLabel(edge: WorkflowEdge): string {
  if (edge.label) return edge.label;
  if (edge.is_default) return "默认分支";
  if (edge.condition) return edge.condition;
  return "";
}

export default function WorkflowGraphCanvas({
  graph,
  mode = "editor",
  selectedNodeKey,
  selectedEdgeIndex,
  instance,
  nodeExecutions = [],
  onSelectNode,
  onSelectEdge,
  className = "",
}: Props) {
  const compact = mode === "preview";
  const layout = useMemo(() => computeWorkflowGraphLayout(graph, { compact }), [graph, compact]);
  const posMap = useMemo(() => new Map(layout.nodes.map((p) => [p.node.key, p])), [layout]);

  const visualMap = useMemo(() => {
    const map = new Map<string, ReturnType<typeof getNodeVisualState>>();
    if (mode !== "runtime") return map;
    for (const p of layout.nodes) {
      map.set(p.node.key, getNodeVisualState(p.node.key, instance, nodeExecutions));
    }
    return map;
  }, [layout.nodes, mode, instance, nodeExecutions]);

  const markerSuffix = mode;

  if (!graph?.nodes?.length) {
    return (
      <div
        className={`flex min-h-[160px] items-center justify-center rounded-xl border border-dashed border-slate-800 bg-slate-900/30 p-6 text-xs text-slate-400 ${className}`}
      >
        当前流程图尚无节点，请点击上方「+ 添加节点」开始编排。
      </div>
    );
  }

  return (
    <div
      className={`relative overflow-x-auto overflow-y-hidden rounded-xl border border-slate-800 ${className}`}
      style={{
        backgroundColor: "var(--kd-elevated)",
        backgroundImage: "radial-gradient(var(--kd-border-strong) 1px, transparent 1px)",
        backgroundSize: "18px 18px",
      }}
    >
      {/* Runtime status legend */}
      {mode === "runtime" && (
        <div
          className="sticky left-0 z-10 flex flex-wrap items-center justify-between gap-2 border-b border-slate-800 px-4 py-2 text-[11px]"
          style={{ backgroundColor: "var(--kd-surface)" }}
        >
          <span className="font-medium text-slate-300">实时流程拓扑（点击任意节点查看执行详情与日志）</span>
          <div className="flex flex-wrap items-center gap-3 text-slate-400">
            <span className="inline-flex items-center gap-1.5">
              <span className="h-2 w-2 rounded-full bg-emerald-500" />
              已完成
            </span>
            <span className="inline-flex items-center gap-1.5">
              <span className="h-2 w-2 animate-pulse rounded-full bg-blue-500" />
              审批/执行中
            </span>
            <span className="inline-flex items-center gap-1.5">
              <span className="h-2 w-2 rounded-full bg-amber-500" />
              封网挂起
            </span>
            <span className="inline-flex items-center gap-1.5">
              <span className="h-2 w-2 rounded-full bg-rose-500" />
              失败/驳回
            </span>
            <span className="inline-flex items-center gap-1.5">
              <span className="h-2 w-2 rounded-full bg-slate-500/60" />
              待流转
            </span>
          </div>
        </div>
      )}

      <div
        className="relative"
        style={{ width: `${layout.width}px`, height: `${layout.height}px`, minWidth: "100%" }}
      >
        {/* SVG Edges Layer */}
        <svg
          width={layout.width}
          height={layout.height}
          className="pointer-events-none absolute inset-0"
          aria-hidden="true"
        >
          <defs>
            <marker
              id={`wf-arrow-default-${markerSuffix}`}
              viewBox="0 0 10 10"
              refX="8.5"
              refY="5"
              markerWidth="6.5"
              markerHeight="6.5"
              orient="auto-start-reverse"
            >
              <path d="M 1 1.5 L 8.5 5 L 1 8.5 z" fill="var(--kd-fg-subtle)" />
            </marker>
            <marker
              id={`wf-arrow-selected-${markerSuffix}`}
              viewBox="0 0 10 10"
              refX="8.5"
              refY="5"
              markerWidth="7"
              markerHeight="7"
              orient="auto-start-reverse"
            >
              <path d="M 1 1.5 L 8.5 5 L 1 8.5 z" fill="#2563EB" />
            </marker>
            <marker
              id={`wf-arrow-done-${markerSuffix}`}
              viewBox="0 0 10 10"
              refX="8.5"
              refY="5"
              markerWidth="6.5"
              markerHeight="6.5"
              orient="auto-start-reverse"
            >
              <path d="M 1 1.5 L 8.5 5 L 1 8.5 z" fill="#10B981" />
            </marker>
          </defs>

          {(graph.edges || []).map((edge, idx) => {
            const fromPos = posMap.get(edge.from);
            const toPos = posMap.get(edge.to);
            if (!fromPos || !toPos) return null;

            const startX = fromPos.x + layout.nodeWidth;
            const startY = fromPos.y + layout.nodeHeight / 2;
            const endX = toPos.x;
            const endY = toPos.y + layout.nodeHeight / 2;
            const dx = Math.max(Math.abs(endX - startX) * 0.45, 28);
            const pathD =
              endX >= startX - 8
                ? `M ${startX} ${startY} C ${startX + dx} ${startY}, ${endX - dx} ${endY}, ${endX - 2} ${endY}`
                : `M ${startX} ${startY} C ${startX + 44} ${startY - 46}, ${endX - 44} ${endY - 46}, ${endX - 2} ${endY}`;

            const isSelected = mode === "editor" && selectedEdgeIndex === idx;
            const fromVisual = visualMap.get(edge.from)?.visual;
            const toVisual = visualMap.get(edge.to)?.visual;
            const isTraversed =
              mode === "runtime" &&
              fromVisual === "succeeded" &&
              toVisual &&
              toVisual !== "pending";

            const stroke = isSelected
              ? "#2563EB"
              : isTraversed
              ? "#10B981"
              : "var(--kd-border-strong)";
            const marker = isSelected
              ? `url(#wf-arrow-selected-${markerSuffix})`
              : isTraversed
              ? `url(#wf-arrow-done-${markerSuffix})`
              : `url(#wf-arrow-default-${markerSuffix})`;

            return (
              <g key={`${edge.from}->${edge.to}-${idx}`}>
                {/* Invisible wider hit target for editor edge click */}
                {mode === "editor" && onSelectEdge && (
                  <path
                    d={pathD}
                    fill="none"
                    stroke="transparent"
                    strokeWidth="14"
                    className="pointer-events-auto cursor-pointer"
                    onClick={() => onSelectEdge(idx)}
                  />
                )}
                <path
                  d={pathD}
                  fill="none"
                  stroke={stroke}
                  strokeWidth={isSelected ? 2.4 : isTraversed ? 2 : 1.5}
                  strokeDasharray={edge.is_default ? "5 4" : undefined}
                  markerEnd={marker}
                />
              </g>
            );
          })}
        </svg>

        {/* Edge Condition Labels */}
        {(graph.edges || []).map((edge, idx) => {
          const text = edgeDisplayLabel(edge);
          if (!text) return null;
          const fromPos = posMap.get(edge.from);
          const toPos = posMap.get(edge.to);
          if (!fromPos || !toPos) return null;

          const midX = (fromPos.x + layout.nodeWidth + toPos.x) / 2;
          const midY = (fromPos.y + toPos.y) / 2 + layout.nodeHeight / 2;
          const isSelected = mode === "editor" && selectedEdgeIndex === idx;

          return (
            <button
              key={`label-${edge.from}-${edge.to}-${idx}`}
              type="button"
              disabled={mode !== "editor" || !onSelectEdge}
              onClick={() => onSelectEdge?.(idx)}
              style={{ left: `${midX}px`, top: `${midY}px` }}
              title={edge.condition ? `${text} (${edge.condition})` : text}
              className={`absolute z-10 max-w-[132px] -translate-x-1/2 -translate-y-1/2 truncate rounded-full border px-2 py-0.5 font-mono text-[10px] font-medium transition ${
                isSelected
                  ? "border-sky-500 bg-sky-500/20 text-sky-300 shadow-xs"
                  : edge.is_default
                  ? "border-slate-700 bg-[#0f1629] text-slate-400"
                  : "border-indigo-500/35 bg-[#0f1629] text-indigo-300"
              } ${mode === "editor" ? "hover:border-sky-500/60" : "cursor-default"}`}
            >
              {text}
            </button>
          );
        })}

        {/* Node Cards Layer */}
        {layout.nodes.map(({ node, x, y }) => {
          const meta = WORKFLOW_NODE_META[node.type] || WORKFLOW_NODE_META.service_task;
          const Icon = NODE_ICONS[node.type] || Cpu;
          const isSelected = selectedNodeKey === node.key;
          const runtimeState = visualMap.get(node.key);

          let cardClass = "kd-surface border-slate-800 hover:border-slate-700";
          let statusDot: React.ReactNode = null;

          if (mode === "runtime" && runtimeState) {
            switch (runtimeState.visual) {
              case "succeeded":
                cardClass = "kd-surface border-emerald-500/50 bg-emerald-500/[0.06]";
                statusDot = <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-emerald-400" aria-hidden="true" />;
                break;
              case "active":
                cardClass =
                  "kd-surface border-sky-500/80 bg-sky-500/10 ring-2 ring-sky-500/25";
                statusDot = (
                  <span className="inline-flex h-2.5 w-2.5 shrink-0 rounded-full bg-blue-500 animate-pulse" />
                );
                break;
              case "blocked":
                cardClass = "kd-surface border-amber-500/60 bg-amber-500/10 ring-2 ring-amber-500/20";
                statusDot = <Snowflake className="h-3.5 w-3.5 shrink-0 text-amber-400" aria-hidden="true" />;
                break;
              case "failed":
                cardClass = "kd-surface border-rose-500/65 bg-rose-500/10 ring-2 ring-rose-500/20";
                statusDot = <AlertCircle className="h-3.5 w-3.5 shrink-0 text-rose-400" aria-hidden="true" />;
                break;
              default:
                cardClass = "kd-surface border-slate-800 opacity-75 hover:opacity-100";
                statusDot = <Clock className="h-3 w-3 shrink-0 text-slate-500" aria-hidden="true" />;
                break;
            }
          }

          if (isSelected) {
            cardClass += " ring-2 ring-sky-500 border-sky-500";
          }

          const clickable = Boolean(onSelectNode);

          return (
            <button
              key={node.key}
              type="button"
              disabled={!clickable}
              onClick={() => onSelectNode?.(node.key)}
              style={{
                left: `${x}px`,
                top: `${y}px`,
                width: `${layout.nodeWidth}px`,
                height: `${layout.nodeHeight}px`,
              }}
              className={`absolute flex flex-col justify-between rounded-xl border text-left transition ${
                compact ? "p-2.5" : "p-3"
              } ${cardClass} ${clickable ? "cursor-pointer" : "cursor-default"}`}
            >
              <div className="flex items-center justify-between gap-1.5">
                <span
                  className={`inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 font-mono text-[10px] font-medium ${meta.badgeClass}`}
                >
                  <Icon className="h-3 w-3 shrink-0" aria-hidden="true" />
                  <span>{meta.shortLabel}</span>
                </span>
                {mode === "runtime" && runtimeState ? (
                  <span className="inline-flex items-center gap-1 text-[10px] font-medium text-slate-300">
                    {statusDot}
                    {!compact && <span className="truncate">{runtimeState.label}</span>}
                  </span>
                ) : (
                  <span className="truncate font-mono text-[10px] text-slate-500">{node.key}</span>
                )}
              </div>

              <div className="min-w-0">
                <div
                  className={`truncate font-semibold tracking-tight text-white ${
                    compact ? "text-xs" : "text-[13px]"
                  }`}
                >
                  {node.name || node.key}
                </div>
                {!compact && (
                  <div className="mt-0.5 truncate font-mono text-[11px] text-slate-400">
                    {summarizeNode(node)}
                  </div>
                )}
              </div>
            </button>
          );
        })}
      </div>
    </div>
  );
}
