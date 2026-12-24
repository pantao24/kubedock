"use client";

import React, { useState } from "react";
import { ArrowRight, Link2, Plus, Trash2 } from "lucide-react";
import { fieldClass, secondaryClass } from "@/components/WorkspaceData";
import {
  OpsScript,
  SERVICE_ACTIONS,
  WORKFLOW_NODE_META,
  WorkflowEdge,
  WorkflowGraph,
  WorkflowNode,
} from "@/lib/itsmWorkflow";

interface Props {
  graph: WorkflowGraph;
  scripts: OpsScript[];
  selectedNodeKey: string | null;
  selectedEdgeIndex: number | null;
  canEdit: boolean;
  onUpdateNode: (nodeKey: string, updater: (node: WorkflowNode) => WorkflowNode) => void;
  onDeleteNode: (nodeKey: string) => void;
  onAddEdge: (edge: WorkflowEdge) => void;
  onUpdateEdge: (index: number, edge: WorkflowEdge) => void;
  onDeleteEdge: (index: number) => void;
  onSelectEdge: (index: number | null) => void;
}

const APPROVER_SOURCES = [
  { code: "primary_owner", label: "应用主 Owner" },
  { code: "backup_owner", label: "应用备 Owner" },
  { code: "platform_admin", label: "平台管理员" },
  { code: "team_lead", label: "团队负责人" },
];

const DEFAULT_ROLES = ["platform_admin", "app_owner", "sre_operator", "developer"];

export default function WorkflowInspectorPanel({
  graph,
  scripts,
  selectedNodeKey,
  selectedEdgeIndex,
  canEdit,
  onUpdateNode,
  onDeleteNode,
  onAddEdge,
  onUpdateEdge,
  onDeleteEdge,
  onSelectEdge,
}: Props) {
  const [newTarget, setNewTarget] = useState("");
  const [newParamKey, setNewParamKey] = useState("");
  const [newParamVal, setNewParamVal] = useState("");

  if (selectedEdgeIndex !== null && graph.edges[selectedEdgeIndex]) {
    const edge = graph.edges[selectedEdgeIndex];
    const fromNode = graph.nodes.find((n) => n.key === edge.from);
    const toNode = graph.nodes.find((n) => n.key === edge.to);
    return (
      <div className="kd-surface flex flex-col gap-4 rounded-xl p-4">
        <div className="flex items-center justify-between border-b border-slate-800 pb-3">
          <div>
            <p className="kd-section-eyebrow">连线属性</p>
            <h3 className="mt-0.5 flex items-center gap-1.5 text-sm font-semibold text-white">
              <span className="truncate">{fromNode?.name || edge.from}</span>
              <ArrowRight className="h-3.5 w-3.5 shrink-0 text-slate-500" aria-hidden="true" />
              <span className="truncate">{toNode?.name || edge.to}</span>
            </h3>
          </div>
          {canEdit && (
            <button
              type="button"
              onClick={() => onDeleteEdge(selectedEdgeIndex)}
              className="inline-flex h-7 items-center gap-1 rounded-lg border border-rose-500/30 bg-rose-500/10 px-2.5 text-[11px] font-medium text-rose-300 transition hover:bg-rose-500/20"
            >
              <Trash2 className="h-3 w-3" aria-hidden="true" />
              删除连线
            </button>
          )}
        </div>

        <label className="block text-xs font-medium text-slate-400">
          源节点 (From)
          <select
            disabled={!canEdit}
            className={fieldClass}
            value={edge.from}
            onChange={(e) => onUpdateEdge(selectedEdgeIndex, { ...edge, from: e.target.value })}
          >
            {graph.nodes.map((n) => (
              <option key={n.key} value={n.key}>
                {n.name} ({n.key})
              </option>
            ))}
          </select>
        </label>

        <label className="block text-xs font-medium text-slate-400">
          目标节点 (To)
          <select
            disabled={!canEdit}
            className={fieldClass}
            value={edge.to}
            onChange={(e) => onUpdateEdge(selectedEdgeIndex, { ...edge, to: e.target.value })}
          >
            {graph.nodes.map((n) => (
              <option key={n.key} value={n.key}>
                {n.name} ({n.key})
              </option>
            ))}
          </select>
        </label>

        <label className="block text-xs font-medium text-slate-400">
          分支标签 (Label)
          <input
            disabled={!canEdit}
            className={fieldClass}
            placeholder="例如：P0 核心服务 / 生产环境"
            value={edge.label || ""}
            onChange={(e) => onUpdateEdge(selectedEdgeIndex, { ...edge, label: e.target.value })}
          />
        </label>

        <label className="block text-xs font-medium text-slate-400">
          条件表达式 (Condition)
          <input
            disabled={!canEdit || !!edge.is_default}
            className={`${fieldClass} font-mono`}
            placeholder='例如：form.tier == "P0" 或 form.env == "prod"'
            value={edge.condition || ""}
            onChange={(e) =>
              onUpdateEdge(selectedEdgeIndex, { ...edge, condition: e.target.value })
            }
          />
        </label>

        <div className="grid grid-cols-2 gap-3">
          <label className="block text-xs font-medium text-slate-400">
            优先级 (Priority)
            <input
              type="number"
              disabled={!canEdit}
              className={`${fieldClass} font-mono`}
              value={edge.priority ?? 0}
              onChange={(e) =>
                onUpdateEdge(selectedEdgeIndex, {
                  ...edge,
                  priority: Number(e.target.value) || 0,
                })
              }
            />
          </label>
          <div className="flex items-end pb-1">
            <label className="inline-flex items-center gap-2 text-xs text-slate-300">
              <input
                type="checkbox"
                disabled={!canEdit}
                checked={!!edge.is_default}
                onChange={(e) =>
                  onUpdateEdge(selectedEdgeIndex, {
                    ...edge,
                    is_default: e.target.checked,
                    condition: e.target.checked ? "" : edge.condition,
                  })
                }
                className="h-3.5 w-3.5 accent-blue-600"
              />
              设为默认分支 (Default)
            </label>
          </div>
        </div>
      </div>
    );
  }

  const node = graph.nodes.find((n) => n.key === selectedNodeKey);
  if (!node) {
    return (
      <div className="kd-surface flex min-h-[260px] flex-col items-center justify-center rounded-xl p-6 text-center text-xs text-slate-400">
        <Link2 className="mb-2.5 h-6 w-6 text-slate-500" aria-hidden="true" />
        <p className="font-medium text-slate-200">点击画布中的节点或连线</p>
        <p className="mt-1 leading-relaxed text-slate-400">
          在右侧实时配置审批规则、封网门禁、脚本库变量映射 <code className="kd-inline-code rounded px-1 font-mono">{"{{form.xxx}}"}</code> 与条件分支。
        </p>
      </div>
    );
  }

  const meta = WORKFLOW_NODE_META[node.type] || WORKFLOW_NODE_META.service_task;
  const outgoingEdges = graph.edges
    .map((edge, idx) => ({ edge, idx }))
    .filter(({ edge }) => edge.from === node.key);

  const toggleInList = (list: string[] | undefined, value: string): string[] => {
    const arr = list || [];
    return arr.includes(value) ? arr.filter((v) => v !== value) : [...arr, value];
  };

  return (
    <div className="kd-surface flex flex-col gap-4 rounded-xl p-4">
      <div className="flex items-start justify-between gap-2 border-b border-slate-800 pb-3">
        <div className="min-w-0">
          <span className={`inline-flex rounded-md border px-2 py-0.5 font-mono text-[10px] font-medium ${meta.badgeClass}`}>
            {meta.label} · {node.type}
          </span>
          <h3 className="mt-1.5 truncate text-sm font-semibold text-white">{node.name}</h3>
        </div>
        {canEdit && node.type !== "start" && (
          <button
            type="button"
            onClick={() => onDeleteNode(node.key)}
            className="inline-flex h-7 shrink-0 items-center gap-1 rounded-lg border border-rose-500/30 bg-rose-500/10 px-2 text-[11px] font-medium text-rose-300 transition hover:bg-rose-500/20"
          >
            <Trash2 className="h-3 w-3" aria-hidden="true" />
            删除
          </button>
        )}
      </div>

      {/* Common Node Identity */}
      <div className="grid grid-cols-2 gap-3">
        <label className="block text-xs font-medium text-slate-400">
          节点名称
          <input
            disabled={!canEdit}
            className={fieldClass}
            value={node.name}
            onChange={(e) => onUpdateNode(node.key, (n) => ({ ...n, name: e.target.value }))}
          />
        </label>
        <label className="block text-xs font-medium text-slate-400">
          节点标识 (Key)
          <input
            disabled
            className={`${fieldClass} font-mono`}
            value={node.key}
          />
        </label>
      </div>

      {/* Type-Specific Configuration */}
      {node.type === "approval" && (
        <div className="space-y-3 rounded-xl border border-slate-800 bg-slate-900/40 p-3.5">
          <p className="kd-section-eyebrow">审批节点配置</p>
          <div className="grid grid-cols-2 gap-3">
            <label className="block text-xs font-medium text-slate-400">
              审批模式
              <select
                disabled={!canEdit}
                className={fieldClass}
                value={node.approval?.mode || "any"}
                onChange={(e) =>
                  onUpdateNode(node.key, (n) => ({
                    ...n,
                    approval: { ...n.approval, mode: e.target.value as "any" | "all" },
                  }))
                }
              >
                <option value="any">或签（任一审批人通过）</option>
                <option value="all">会签（全部审批人通过）</option>
              </select>
            </label>
            <label className="block text-xs font-medium text-slate-400">
              SLA 超时（小时）
              <input
                type="number"
                min={1}
                disabled={!canEdit}
                className={`${fieldClass} font-mono`}
                value={node.approval?.timeout_hours ?? 24}
                onChange={(e) =>
                  onUpdateNode(node.key, (n) => ({
                    ...n,
                    approval: { ...n.approval, timeout_hours: Number(e.target.value) || 24 },
                  }))
                }
              />
            </label>
          </div>

          <div>
            <span className="text-xs font-medium text-slate-400">动态审批来源</span>
            <div className="mt-1.5 flex flex-wrap gap-1.5">
              {APPROVER_SOURCES.map((src) => {
                const active = (node.approval?.approver_sources || []).includes(src.code);
                return (
                  <button
                    key={src.code}
                    type="button"
                    disabled={!canEdit}
                    onClick={() =>
                      onUpdateNode(node.key, (n) => ({
                        ...n,
                        approval: {
                          ...n.approval,
                          approver_sources: toggleInList(n.approval?.approver_sources, src.code),
                        },
                      }))
                    }
                    className={`rounded-md border px-2 py-1 text-[11px] font-medium transition ${
                      active
                        ? "border-sky-500/40 bg-sky-500/15 text-sky-300"
                        : "border-slate-800 bg-slate-900/60 text-slate-400 hover:text-white"
                    }`}
                  >
                    {src.label}
                  </button>
                );
              })}
            </div>
          </div>

          <div>
            <span className="text-xs font-medium text-slate-400">候选角色</span>
            <div className="mt-1.5 flex flex-wrap gap-1.5">
              {DEFAULT_ROLES.map((role) => {
                const active = (node.approval?.approver_roles || []).includes(role);
                return (
                  <button
                    key={role}
                    type="button"
                    disabled={!canEdit}
                    onClick={() =>
                      onUpdateNode(node.key, (n) => ({
                        ...n,
                        approval: {
                          ...n.approval,
                          approver_roles: toggleInList(n.approval?.approver_roles, role),
                        },
                      }))
                    }
                    className={`rounded-md border px-2 py-1 font-mono text-[11px] transition ${
                      active
                        ? "border-amber-500/40 bg-amber-500/15 text-amber-300"
                        : "border-slate-800 bg-slate-900/60 text-slate-400 hover:text-white"
                    }`}
                  >
                    {role}
                  </button>
                );
              })}
            </div>
          </div>

          <label className="block text-xs font-medium text-slate-400">
            指定审批人用户名（逗号分隔）
            <input
              disabled={!canEdit}
              className={`${fieldClass} font-mono`}
              placeholder="例如：zhangwei, lina"
              value={(node.approval?.approvers || []).join(", ")}
              onChange={(e) =>
                onUpdateNode(node.key, (n) => ({
                  ...n,
                  approval: {
                    ...n.approval,
                    approvers: e.target.value
                      .split(/[,，\s]+/)
                      .map((s) => s.trim())
                      .filter(Boolean),
                  },
                }))
              }
            />
          </label>

          <div className="flex flex-wrap gap-4 pt-1 text-xs text-slate-300">
            <label className="inline-flex items-center gap-1.5">
              <input
                type="checkbox"
                disabled={!canEdit}
                checked={!!node.approval?.forbid_self_approve}
                onChange={(e) =>
                  onUpdateNode(node.key, (n) => ({
                    ...n,
                    approval: { ...n.approval, forbid_self_approve: e.target.checked },
                  }))
                }
                className="h-3.5 w-3.5 accent-blue-600"
              />
              禁止申请人自审
            </label>
            <label className="inline-flex items-center gap-1.5">
              <input
                type="checkbox"
                disabled={!canEdit}
                checked={node.approval?.notify !== false}
                onChange={(e) =>
                  onUpdateNode(node.key, (n) => ({
                    ...n,
                    approval: { ...n.approval, notify: e.target.checked },
                  }))
                }
                className="h-3.5 w-3.5 accent-blue-600"
              />
              推送 IM 待办通知
            </label>
          </div>
        </div>
      )}

      {node.type === "freeze_gate" && (
        <div className="space-y-3 rounded-xl border border-slate-800 bg-slate-900/40 p-3.5">
          <p className="kd-section-eyebrow">封网门禁配置</p>
          <label className="block text-xs font-medium text-slate-400">
            受检环境表达式
            <input
              disabled={!canEdit}
              className={`${fieldClass} font-mono`}
              placeholder="{{form.env}} 或 prod"
              value={node.freeze_gate?.environment_expr || "{{form.env}}"}
              onChange={(e) =>
                onUpdateNode(node.key, (n) => ({
                  ...n,
                  freeze_gate: { ...n.freeze_gate, environment_expr: e.target.value },
                }))
              }
            />
          </label>
          <label className="inline-flex items-center gap-2 text-xs text-slate-300">
            <input
              type="checkbox"
              disabled={!canEdit}
              checked={node.freeze_gate?.allow_emergency_rollback !== false}
              onChange={(e) =>
                onUpdateNode(node.key, (n) => ({
                  ...n,
                  freeze_gate: { ...n.freeze_gate, allow_emergency_rollback: e.target.checked },
                }))
              }
              className="h-3.5 w-3.5 accent-blue-600"
            />
            允许紧急回滚白名单放行
          </label>
        </div>
      )}

      {node.type === "script_task" && (
        <div className="space-y-3 rounded-xl border border-slate-800 bg-slate-900/40 p-3.5">
          <p className="kd-section-eyebrow">运维脚本沙箱配置</p>
          <label className="block text-xs font-medium text-slate-400">
            绑定脚本库脚本（支持表达式如 {"{{form.script_code}}"}）
            <div className="mt-1.5 flex gap-2">
              <select
                disabled={!canEdit}
                className="h-9 min-w-0 flex-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 text-xs text-white outline-none focus:border-sky-500"
                value={
                  scripts.some((s) => s.code === node.script_task?.script_code)
                    ? node.script_task?.script_code
                    : "__custom__"
                }
                onChange={(e) => {
                  const chosen = e.target.value;
                  if (chosen === "__custom__") return;
                  const sc = scripts.find((s) => s.code === chosen);
                  onUpdateNode(node.key, (n) => {
                    const nextParams: Record<string, string> = { ...(n.script_task?.params || {}) };
                    if (sc) {
                      for (const f of sc.params_schema || []) {
                        if (!(f.key in nextParams)) nextParams[f.key] = `{{form.${f.key}}}`;
                      }
                    }
                    return {
                      ...n,
                      script_task: {
                        ...n.script_task,
                        script_code: chosen,
                        image: sc?.image || n.script_task?.image,
                        timeout_sec: sc?.timeout_sec || n.script_task?.timeout_sec,
                        params: nextParams,
                      },
                    };
                  });
                }}
              >
                <option value="__custom__">自定义 / 动态表达式</option>
                {scripts.map((sc) => (
                  <option key={sc.code} value={sc.code}>
                    {sc.name} ({sc.code} · v{sc.version})
                  </option>
                ))}
              </select>
            </div>
            <input
              disabled={!canEdit}
              className={`${fieldClass} font-mono`}
              placeholder="check-pod-health 或 {{form.script_code}}"
              value={node.script_task?.script_code || ""}
              onChange={(e) =>
                onUpdateNode(node.key, (n) => ({
                  ...n,
                  script_task: { ...n.script_task, script_code: e.target.value },
                }))
              }
            />
          </label>

          <div className="grid grid-cols-2 gap-3">
            <label className="block text-xs font-medium text-slate-400">
              超时（秒）
              <input
                type="number"
                min={5}
                disabled={!canEdit}
                className={`${fieldClass} font-mono`}
                value={node.script_task?.timeout_sec ?? 120}
                onChange={(e) =>
                  onUpdateNode(node.key, (n) => ({
                    ...n,
                    script_task: { ...n.script_task, timeout_sec: Number(e.target.value) || 120 },
                  }))
                }
              />
            </label>
            <label className="block text-xs font-medium text-slate-400">
              失败策略
              <select
                disabled={!canEdit}
                className={fieldClass}
                value={node.script_task?.failure_policy || "fail_and_wait_retry"}
                onChange={(e) =>
                  onUpdateNode(node.key, (n) => ({
                    ...n,
                    script_task: { ...n.script_task, failure_policy: e.target.value },
                  }))
                }
              >
                <option value="fail_and_wait_retry">暂停等待重试</option>
                <option value="continue">记录失败并继续</option>
              </select>
            </label>
          </div>

          {/* Script Param Variable Bindings */}
          <div className="space-y-2">
            <span className="text-xs font-medium text-slate-400">
              参数变量映射（注入为 <code className="font-mono text-[10px]">OPS_PARAM_*</code>）
            </span>
            {Object.entries(node.script_task?.params || {}).map(([k, v]) => (
              <div key={k} className="flex items-center gap-1.5">
                <span className="w-24 shrink-0 truncate rounded border border-slate-800 bg-slate-950 px-2 py-1.5 font-mono text-[11px] text-slate-300">
                  {k}
                </span>
                <input
                  disabled={!canEdit}
                  className="h-8 min-w-0 flex-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 font-mono text-[11px] text-white outline-none focus:border-sky-500"
                  value={v}
                  onChange={(e) =>
                    onUpdateNode(node.key, (n) => ({
                      ...n,
                      script_task: {
                        ...n.script_task,
                        params: { ...(n.script_task?.params || {}), [k]: e.target.value },
                      },
                    }))
                  }
                />
                {canEdit && (
                  <button
                    type="button"
                    aria-label={`移除参数 ${k}`}
                    onClick={() =>
                      onUpdateNode(node.key, (n) => {
                        const next = { ...(n.script_task?.params || {}) };
                        delete next[k];
                        return { ...n, script_task: { ...n.script_task, params: next } };
                      })
                    }
                    className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-slate-400 hover:bg-rose-500/10 hover:text-rose-300"
                  >
                    <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                  </button>
                )}
              </div>
            ))}
            {canEdit && (
              <div className="flex items-center gap-1.5">
                <input
                  placeholder="参数名 (如 env)"
                  className="h-8 w-24 rounded-lg border border-slate-700 bg-slate-900 px-2 font-mono text-[11px] text-white outline-none focus:border-sky-500"
                  value={newParamKey}
                  onChange={(e) => setNewParamKey(e.target.value)}
                />
                <input
                  placeholder="{{form.env}}"
                  className="h-8 min-w-0 flex-1 rounded-lg border border-slate-700 bg-slate-900 px-2 font-mono text-[11px] text-white outline-none focus:border-sky-500"
                  value={newParamVal}
                  onChange={(e) => setNewParamVal(e.target.value)}
                />
                <button
                  type="button"
                  onClick={() => {
                    const k = newParamKey.trim();
                    if (!k) return;
                    onUpdateNode(node.key, (n) => ({
                      ...n,
                      script_task: {
                        ...n.script_task,
                        params: { ...(n.script_task?.params || {}), [k]: newParamVal.trim() || `{{form.${k}}}` },
                      },
                    }));
                    setNewParamKey("");
                    setNewParamVal("");
                  }}
                  className={secondaryClass}
                >
                  <Plus className="h-3.5 w-3.5" aria-hidden="true" />
                </button>
              </div>
            )}
          </div>
        </div>
      )}

      {node.type === "service_task" && (
        <div className="space-y-3 rounded-xl border border-slate-800 bg-slate-900/40 p-3.5">
          <p className="kd-section-eyebrow">平台原子动作配置</p>
          <label className="block text-xs font-medium text-slate-400">
            动作类型 (Action)
            <select
              disabled={!canEdit}
              className={fieldClass}
              value={node.service_task?.action || "notify"}
              onChange={(e) =>
                onUpdateNode(node.key, (n) => ({
                  ...n,
                  service_task: { ...n.service_task, action: e.target.value },
                }))
              }
            >
              {SERVICE_ACTIONS.map((a) => (
                <option key={a.value} value={a.value}>
                  {a.label} ({a.value})
                </option>
              ))}
            </select>
          </label>
          <label className="block text-xs font-medium text-slate-400">
            动作参数映射（JSON，支持 {"{{form.xxx}}"} / {"{{steps.node.field}}"}）
            <textarea
              disabled={!canEdit}
              rows={5}
              className={`${fieldClass} font-mono text-[11px]`}
              value={JSON.stringify(node.service_task?.params || {}, null, 2)}
              onChange={(e) => {
                try {
                  const parsed = JSON.parse(e.target.value);
                  if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
                    onUpdateNode(node.key, (n) => ({
                      ...n,
                      service_task: {
                        action: n.service_task?.action || "notify",
                        ...n.service_task,
                        params: parsed,
                      },
                    }));
                  }
                } catch {
                  // Allow intermediate edits while typing valid JSON
                }
              }}
            />
          </label>
        </div>
      )}

      {/* Outgoing Edges Manager */}
      <div className="space-y-2.5 border-t border-slate-800 pt-3">
        <div className="flex items-center justify-between">
          <p className="kd-section-eyebrow">下游连线 ({outgoingEdges.length})</p>
          {node.type === "gateway" && (
            <span className="text-[10px] text-amber-300">网关需至少 1 条默认分支</span>
          )}
        </div>

        <div className="space-y-1.5">
          {outgoingEdges.map(({ edge, idx }) => {
            const target = graph.nodes.find((n) => n.key === edge.to);
            return (
              <div
                key={`${edge.from}->${edge.to}-${idx}`}
                className="flex items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-900/50 px-2.5 py-2 text-xs"
              >
                <button
                  type="button"
                  onClick={() => onSelectEdge(idx)}
                  className="min-w-0 flex-1 text-left transition hover:text-sky-300"
                >
                  <div className="flex items-center gap-1.5 font-medium text-slate-200">
                    <ArrowRight className="h-3 w-3 shrink-0 text-slate-500" aria-hidden="true" />
                    <span className="truncate">{target?.name || edge.to}</span>
                  </div>
                  <div className="mt-0.5 truncate font-mono text-[10px] text-slate-400">
                    {edge.is_default
                      ? "默认分支 (is_default)"
                      : edge.condition || edge.label || "无条件流转"}
                  </div>
                </button>
                {canEdit && (
                  <button
                    type="button"
                    aria-label="删除连线"
                    onClick={() => onDeleteEdge(idx)}
                    className="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded text-slate-400 hover:bg-rose-500/10 hover:text-rose-300"
                  >
                    <Trash2 className="h-3 w-3" aria-hidden="true" />
                  </button>
                )}
              </div>
            );
          })}
        </div>

        {canEdit && (
          <div className="flex items-center gap-1.5">
            <select
              aria-label="选择目标节点"
              value={newTarget}
              onChange={(e) => setNewTarget(e.target.value)}
              className="h-8 min-w-0 flex-1 rounded-lg border border-slate-700 bg-slate-900 px-2 text-xs text-white outline-none focus:border-sky-500"
            >
              <option value="">连接到下游节点…</option>
              {graph.nodes
                .filter((n) => n.key !== node.key && n.type !== "start")
                .map((n) => (
                  <option key={n.key} value={n.key}>
                    {n.name} ({n.key})
                  </option>
                ))}
            </select>
            <button
              type="button"
              disabled={!newTarget}
              onClick={() => {
                if (!newTarget) return;
                onAddEdge({
                  from: node.key,
                  to: newTarget,
                  label: node.type === "gateway" ? "新条件分支" : undefined,
                  is_default:
                    node.type === "gateway" &&
                    !outgoingEdges.some(({ edge }) => edge.is_default),
                });
                setNewTarget("");
              }}
              className={secondaryClass}
            >
              <Plus className="h-3.5 w-3.5" aria-hidden="true" />
              连线
            </button>
          </div>
        )}
      </div>
    </div>
  );
}
