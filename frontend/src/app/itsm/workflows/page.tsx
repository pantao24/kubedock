"use client";

import React, { useEffect, useMemo, useState } from "react";
import {
  CheckCircle2,
  FileSliders,
  GitBranch,
  History,
  Link2,
  Plus,
  RefreshCw,
  Rocket,
  Search,
  ShieldAlert,
  Trash2,
} from "lucide-react";
import Modal from "@/components/ui/Modal";
import { useToast } from "@/components/ui/ToastProvider";
import { useGovernance } from "@/components/UserContext";
import {
  Heading,
  LoadState,
  fieldClass,
  primaryClass,
  secondaryClass,
  useWorkspaceData,
  useWorkspaceRequest,
} from "@/components/WorkspaceData";
import WorkflowGraphCanvas from "@/components/itsm/WorkflowGraphCanvas";
import WorkflowInspectorPanel from "@/components/itsm/WorkflowInspectorPanel";
import TriggerBindingsTab from "@/components/itsm/TriggerBindingsTab";
import {
  FORM_FIELD_TYPES,
  FormField,
  OpsScript,
  RISK_LEVEL_META,
  WORKFLOW_CATEGORIES,
  WORKFLOW_NODE_META,
  WorkflowDefinition,
  WorkflowEdge,
  WorkflowGraph,
  WorkflowNode,
  WorkflowNodeType,
  WorkflowValidationResult,
  formatDateTime,
  getCategoryMeta,
} from "@/lib/itsmWorkflow";

interface DraftWorkflow {
  code: string;
  name: string;
  category: string;
  description: string;
  risk_level: string;
  sla_minutes: number;
  enabled: boolean;
  form_schema: FormField[];
  graph: WorkflowGraph;
  currentVersion: number;
  builtIn: boolean;
}

function toDraft(def: WorkflowDefinition): DraftWorkflow {
  return {
    code: def.code,
    name: def.name,
    category: def.category || "general",
    description: def.description || "",
    risk_level: def.risk_level || "medium",
    sla_minutes: def.sla_minutes || 720,
    enabled: def.enabled,
    form_schema: structuredClone(def.form_schema || []),
    graph: structuredClone(def.graph || { nodes: [], edges: [] }),
    currentVersion: def.version,
    builtIn: def.built_in,
  };
}

function createEmptyWorkflowDraft(): DraftWorkflow {
  return {
    code: `wf-custom-${Math.floor(Date.now() / 1000) % 10000}`,
    name: "新建自定义审批与自动化流",
    category: "general",
    description: "自定义动态表单 → 审批 → 封网校验 → 自动执行动作",
    risk_level: "medium",
    sla_minutes: 720,
    enabled: true,
    form_schema: [
      { key: "env", label: "目标环境", type: "env_select", required: true, default: "prod" },
      { key: "reason", label: "变更原因", type: "textarea", required: true },
    ],
    graph: {
      nodes: [
        { key: "start", type: "start", name: "提交工单表单" },
        {
          key: "approve_1",
          type: "approval",
          name: "负责人审批",
          approval: {
            mode: "any",
            approver_roles: ["platform_admin", "app_owner"],
            forbid_self_approve: false,
            timeout_hours: 12,
            notify: true,
          },
        },
        {
          key: "notify_done",
          type: "service_task",
          name: "结果通知",
          service_task: {
            action: "notify",
            params: { title: "工单已完成", summary: "{{form.reason}}" },
          },
        },
      ],
      edges: [
        { from: "start", to: "approve_1" },
        { from: "approve_1", to: "notify_done" },
      ],
    },
    currentVersion: 0,
    builtIn: false,
  };
}

export default function WorkflowsPage() {
  const { hasPermission, currentUser } = useGovernance();
  const canManage =
    currentUser?.role === "platform_admin" || hasPermission("approval_policy:manage");
  const send = useWorkspaceRequest();
  const toast = useToast();

  const [activeTab, setActiveTab] = useState<"designer" | "bindings">("designer");
  const [subView, setSubView] = useState<"graph" | "form">("graph");
  const [search, setSearch] = useState("");
  const [selectedCode, setSelectedCode] = useState<string>("");
  const [draft, setDraft] = useState<DraftWorkflow | null>(null);
  const [dirty, setDirty] = useState(false);

  const [selectedNodeKey, setSelectedNodeKey] = useState<string | null>(null);
  const [selectedEdgeIndex, setSelectedEdgeIndex] = useState<number | null>(null);

  const [validation, setValidation] = useState<WorkflowValidationResult | null>(null);
  const [validating, setValidating] = useState(false);
  const [publishing, setPublishing] = useState(false);

  const [versionsOpen, setVersionsOpen] = useState(false);
  const [versions, setVersions] = useState<WorkflowDefinition[]>([]);
  const [versionsLoading, setVersionsLoading] = useState(false);

  const wfState = useWorkspaceData<{ workflows: WorkflowDefinition[] }>("itsm/workflows");
  const scriptsState = useWorkspaceData<{ scripts: OpsScript[] }>("itsm/scripts");

  const workflows = useMemo(() => wfState.data?.workflows || [], [wfState.data]);
  const scripts = useMemo(() => scriptsState.data?.scripts || [], [scriptsState.data]);

  const filteredWorkflows = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return workflows;
    return workflows.filter(
      (wf) =>
        wf.name.toLowerCase().includes(q) ||
        wf.code.toLowerCase().includes(q) ||
        wf.category.toLowerCase().includes(q),
    );
  }, [workflows, search]);

  useEffect(() => {
    if (!workflows.length) return;
    if (!selectedCode) {
      const first = workflows[0];
      setSelectedCode(first.code);
      setDraft(toDraft(first));
      setSelectedNodeKey(first.graph.nodes[0]?.key || null);
      setDirty(false);
      return;
    }
    const found = workflows.find((w) => w.code === selectedCode);
    if (found && (!draft || (!dirty && draft.currentVersion !== found.version))) {
      setDraft(toDraft(found));
      setSelectedNodeKey((prev) =>
        found.graph.nodes.some((n) => n.key === prev) ? prev : found.graph.nodes[0]?.key || null,
      );
    }
  }, [workflows, selectedCode, draft, dirty]);

  const selectWorkflow = (wf: WorkflowDefinition) => {
    setSelectedCode(wf.code);
    setDraft(toDraft(wf));
    setSelectedNodeKey(wf.graph.nodes[0]?.key || null);
    setSelectedEdgeIndex(null);
    setValidation(null);
    setDirty(false);
  };

  const handleStartNewWorkflow = () => {
    const fresh = createEmptyWorkflowDraft();
    setSelectedCode(fresh.code);
    setDraft(fresh);
    setSelectedNodeKey("start");
    setSelectedEdgeIndex(null);
    setValidation(null);
    setDirty(true);
    setSubView("graph");
  };

  const updateDraft = (updater: (prev: DraftWorkflow) => DraftWorkflow) => {
    setDraft((prev) => (prev ? updater(prev) : prev));
    setDirty(true);
    setValidation(null);
  };

  const addNode = (type: WorkflowNodeType) => {
    if (!draft) return;
    const baseKey = `${type}_${draft.graph.nodes.length + 1}`;
    let key = baseKey;
    let suffix = 1;
    while (draft.graph.nodes.some((n) => n.key === key)) {
      suffix++;
      key = `${type}_${draft.graph.nodes.length + suffix}`;
    }

    const meta = WORKFLOW_NODE_META[type];
    const newNode: WorkflowNode = {
      key,
      type,
      name: `${meta.label} ${draft.graph.nodes.length + 1}`,
      ...(type === "approval" && {
        approval: {
          mode: "any",
          approver_roles: ["platform_admin"],
          forbid_self_approve: true,
          timeout_hours: 12,
          notify: true,
        },
      }),
      ...(type === "freeze_gate" && {
        freeze_gate: { environment_expr: "{{form.env}}", allow_emergency_rollback: true },
      }),
      ...(type === "script_task" && {
        script_task: {
          script_code: scripts[0]?.code || "check-pod-health",
          timeout_sec: 120,
          failure_policy: "fail_and_wait_retry",
          params: { env: "{{form.env}}" },
        },
      }),
      ...(type === "service_task" && {
        service_task: {
          action: "notify",
          params: { title: "流程节点通知", summary: "{{form.reason}}" },
        },
      }),
    };

    const connectFrom = selectedNodeKey || draft.graph.nodes[draft.graph.nodes.length - 1]?.key;
    updateDraft((prev) => ({
      ...prev,
      graph: {
        nodes: [...prev.graph.nodes, newNode],
        edges: connectFrom
          ? [...prev.graph.edges, { from: connectFrom, to: newNode.key }]
          : prev.graph.edges,
      },
    }));
    setSelectedNodeKey(newNode.key);
    setSelectedEdgeIndex(null);
  };

  const handleValidate = async () => {
    if (!draft) return;
    setValidating(true);
    try {
      const res = await send<WorkflowValidationResult>("itsm/workflows/validate", "POST", {
        graph: draft.graph,
      });
      setValidation(res);
      if (res.valid) {
        toast("success", `流程图校验通过（可达节点 ${res.reachable_count} 个）`);
      } else {
        toast("warning", `流程图存在 ${res.errors?.length || 1} 项配置问题`);
      }
    } catch (err) {
      toast("error", (err as Error).message);
    } finally {
      setValidating(false);
    }
  };

  const handlePublishVersion = async () => {
    if (!draft) return;
    setPublishing(true);
    try {
      const val = await send<WorkflowValidationResult>("itsm/workflows/validate", "POST", {
        graph: draft.graph,
      });
      setValidation(val);
      if (!val.valid) {
        toast("error", val.errors?.[0] || "流程图校验未通过，请先修复错误后再发布");
        return;
      }
      const created = await send<WorkflowDefinition>("itsm/workflows", "POST", {
        code: draft.code.trim(),
        name: draft.name.trim(),
        category: draft.category,
        description: draft.description.trim(),
        risk_level: draft.risk_level,
        sla_minutes: Number(draft.sla_minutes) || 720,
        enabled: draft.enabled,
        form_schema: draft.form_schema,
        graph: draft.graph,
      });
      toast("success", `已发布「${created.name}」不可变版本 v${created.version}`);
      setSelectedCode(created.code);
      setDraft(toDraft(created));
      setDirty(false);
      wfState.reload();
    } catch (err) {
      toast("error", (err as Error).message);
    } finally {
      setPublishing(false);
    }
  };

  const openVersionHistory = async () => {
    if (!draft || draft.currentVersion === 0) return;
    setVersionsOpen(true);
    setVersionsLoading(true);
    try {
      const res = await send<{ versions: WorkflowDefinition[] }>(
        `itsm/workflows/${encodeURIComponent(draft.code)}/versions`,
      );
      setVersions(res.versions || []);
    } catch (err) {
      toast("error", (err as Error).message);
    } finally {
      setVersionsLoading(false);
    }
  };

  return (
    <div className="space-y-5">
      <Heading
        title="流程编排与触发绑定"
        subtitle="对标 Flowable 不可变版本模型：一套统一流程编排器 + 事件触发绑定层，驱动全平台发布、K8s 变更、临时权限与运维脚本审批。"
      >
        <div className="flex flex-wrap items-center gap-2">
          <div
            className="inline-flex items-center gap-0.5 rounded-lg border border-slate-800 bg-slate-900/70 p-0.5"
            role="tablist"
            aria-label="流程中心视图"
          >
            <button
              type="button"
              role="tab"
              aria-selected={activeTab === "designer"}
              onClick={() => setActiveTab("designer")}
              className={`inline-flex h-7 items-center gap-1.5 rounded-md px-3 text-xs font-medium transition ${
                activeTab === "designer"
                  ? "bg-slate-800 text-white shadow-2xs"
                  : "text-slate-400 hover:text-white"
              }`}
            >
              <GitBranch className="h-3.5 w-3.5" aria-hidden="true" />
              流程编排器
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={activeTab === "bindings"}
              onClick={() => setActiveTab("bindings")}
              className={`inline-flex h-7 items-center gap-1.5 rounded-md px-3 text-xs font-medium transition ${
                activeTab === "bindings"
                  ? "bg-slate-800 text-white shadow-2xs"
                  : "text-slate-400 hover:text-white"
              }`}
            >
              <Link2 className="h-3.5 w-3.5" aria-hidden="true" />
              流程触发绑定
            </button>
          </div>

          <button type="button" onClick={wfState.reload} className={secondaryClass}>
            <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
            刷新
          </button>
        </div>
      </Heading>

      <LoadState error={wfState.error} loaded={!!wfState.data} />

      {activeTab === "bindings" ? (
        <TriggerBindingsTab
          workflows={workflows}
          canManage={canManage}
          onJumpToWorkflow={(code) => {
            const target = workflows.find((w) => w.code === code);
            if (target) selectWorkflow(target);
            setActiveTab("designer");
          }}
        />
      ) : (
        <div className="grid gap-4 xl:grid-cols-[276px_minmax(0,1fr)]">
          {/* Left Rail: Versioned Workflow Definitions */}
          <aside className="kd-surface flex flex-col rounded-xl p-3">
            <div className="flex items-center justify-between gap-2 pb-2.5">
              <span className="kd-section-eyebrow">流程模板 ({workflows.length})</span>
              {canManage && (
                <button
                  type="button"
                  onClick={handleStartNewWorkflow}
                  className="inline-flex h-6 items-center gap-1 rounded-md bg-sky-500 px-2 text-[11px] font-medium text-white transition hover:bg-sky-400"
                >
                  <Plus className="h-3 w-3" aria-hidden="true" />
                  新建模板
                </button>
              )}
            </div>

            <div className="relative mb-2.5">
              <Search
                className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-500"
                aria-hidden="true"
              />
              <input
                aria-label="筛选流程模板"
                placeholder="搜名称、编码或分类…"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                className="h-8 w-full rounded-lg border border-slate-800 bg-slate-900 pr-2.5 pl-8 text-xs text-white placeholder:text-slate-500 outline-none focus:border-sky-500"
              />
            </div>

            <div className="space-y-1.5 overflow-y-auto xl:max-h-[720px]">
              {filteredWorkflows.map((wf) => {
                const active = draft?.code === wf.code;
                const cat = getCategoryMeta(wf.category);
                return (
                  <button
                    key={wf.code}
                    type="button"
                    onClick={() => selectWorkflow(wf)}
                    className={`w-full rounded-xl border p-3 text-left transition ${
                      active
                        ? "border-sky-500/50 bg-sky-500/10"
                        : "border-slate-800 bg-slate-900/30 hover:border-slate-700 hover:bg-slate-800/40"
                    }`}
                  >
                    <div className="flex items-center justify-between gap-1.5">
                      <span className="truncate text-xs font-semibold text-white">{wf.name}</span>
                      <span className="shrink-0 rounded border border-slate-700 bg-slate-900 px-1.5 py-0.5 font-mono text-[10px] font-medium text-sky-300">
                        v{wf.version}
                      </span>
                    </div>
                    <div className="mt-1 truncate font-mono text-[10px] text-slate-400">
                      {wf.code}
                    </div>
                    <div className="mt-2 flex flex-wrap items-center gap-1.5">
                      <span className={`rounded border px-1.5 py-0.5 text-[10px] font-medium ${cat.badgeClass}`}>
                        {cat.label}
                      </span>
                      {wf.built_in && (
                        <span className="rounded border border-slate-700 bg-slate-800/80 px-1.5 py-0.5 text-[10px] text-slate-400">
                          内置
                        </span>
                      )}
                      <span
                        className={`ml-auto h-1.5 w-1.5 rounded-full ${
                          wf.enabled ? "bg-emerald-500" : "bg-slate-500"
                        }`}
                        title={wf.enabled ? "已启用" : "已停用"}
                      />
                    </div>
                  </button>
                );
              })}
            </div>
          </aside>

          {/* Main Right Area: Designer Toolbar + Canvas + Inspector */}
          {draft && (
            <div className="min-w-0 space-y-4">
              {/* Top Definition Metadata & Action Bar */}
              <section className="kd-surface space-y-3.5 rounded-xl p-4">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <h2 className="text-[15px] font-semibold tracking-tight text-white">
                        {draft.name}
                      </h2>
                      <span className="rounded-md border border-sky-500/35 bg-sky-500/10 px-2 py-0.5 font-mono text-[11px] font-medium text-sky-300">
                        {draft.currentVersion > 0 ? `v${draft.currentVersion}` : "草稿（未发布）"}
                      </span>
                      {dirty && (
                        <span className="rounded-md border border-amber-500/35 bg-amber-500/10 px-2 py-0.5 text-[11px] font-medium text-amber-300">
                          有未发布修改
                        </span>
                      )}
                    </div>
                    <p className="text-xs text-slate-400">
                      不可变版本保护：发布新版本仅递增版本号，不影响在途审批或执行中的历史工单。
                    </p>
                  </div>

                  <div className="flex flex-wrap items-center gap-2">
                    {draft.currentVersion > 0 && (
                      <button type="button" onClick={() => void openVersionHistory()} className={secondaryClass}>
                        <History className="h-3.5 w-3.5" aria-hidden="true" />
                        版本历史
                      </button>
                    )}
                    <button
                      type="button"
                      disabled={validating}
                      onClick={() => void handleValidate()}
                      className={secondaryClass}
                    >
                      <CheckCircle2 className="h-3.5 w-3.5" aria-hidden="true" />
                      {validating ? "校验中…" : "校验流程图"}
                    </button>
                    {canManage && (
                      <button
                        type="button"
                        disabled={publishing}
                        onClick={() => void handlePublishVersion()}
                        className={primaryClass}
                      >
                        <Rocket className="h-3.5 w-3.5" aria-hidden="true" />
                        {publishing
                          ? "发布中…"
                          : draft.currentVersion > 0
                          ? `发布新版本 (v${draft.currentVersion + 1})`
                          : "发布 v1"}
                      </button>
                    )}
                  </div>
                </div>

                {/* Compact Meta Inputs */}
                <div className="grid gap-3 border-t border-slate-800 pt-3.5 sm:grid-cols-2 lg:grid-cols-5">
                  <label className="block text-[11px] font-medium text-slate-400">
                    模板标识 (Code)
                    <input
                      disabled={!canManage || draft.currentVersion > 0}
                      className={`${fieldClass} font-mono`}
                      value={draft.code}
                      onChange={(e) => updateDraft((p) => ({ ...p, code: e.target.value }))}
                    />
                  </label>
                  <label className="block text-[11px] font-medium text-slate-400">
                    模板名称
                    <input
                      disabled={!canManage}
                      className={fieldClass}
                      value={draft.name}
                      onChange={(e) => updateDraft((p) => ({ ...p, name: e.target.value }))}
                    />
                  </label>
                  <label className="block text-[11px] font-medium text-slate-400">
                    业务分类
                    <select
                      disabled={!canManage}
                      className={fieldClass}
                      value={draft.category}
                      onChange={(e) => updateDraft((p) => ({ ...p, category: e.target.value }))}
                    >
                      {WORKFLOW_CATEGORIES.map((c) => (
                        <option key={c.value} value={c.value}>
                          {c.label}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="block text-[11px] font-medium text-slate-400">
                    风险等级
                    <select
                      disabled={!canManage}
                      className={fieldClass}
                      value={draft.risk_level}
                      onChange={(e) => updateDraft((p) => ({ ...p, risk_level: e.target.value }))}
                    >
                      {Object.entries(RISK_LEVEL_META).map(([k, v]) => (
                        <option key={k} value={k}>
                          {v.label} ({k})
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="block text-[11px] font-medium text-slate-400">
                    SLA 时限（分钟）
                    <input
                      type="number"
                      min={15}
                      disabled={!canManage}
                      className={`${fieldClass} font-mono`}
                      value={draft.sla_minutes}
                      onChange={(e) =>
                        updateDraft((p) => ({ ...p, sla_minutes: Number(e.target.value) || 720 }))
                      }
                    />
                  </label>
                </div>

                {/* Validation Result Banner */}
                {validation && (
                  <div
                    className={`rounded-lg border px-3.5 py-2.5 text-xs ${
                      validation.valid
                        ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-300"
                        : "border-rose-500/30 bg-rose-500/10 text-rose-300"
                    }`}
                  >
                    {validation.valid ? (
                      <div className="flex flex-wrap items-center gap-2">
                        <CheckCircle2 className="h-4 w-4 shrink-0" aria-hidden="true" />
                        <span className="font-medium">
                          DAG 拓扑校验通过（可达节点 {validation.reachable_count} 个）
                        </span>
                        {validation.topological_order?.length ? (
                          <span className="font-mono text-[11px] opacity-85">
                            顺序：{validation.topological_order.join(" → ")}
                          </span>
                        ) : null}
                      </div>
                    ) : (
                      <div className="space-y-1">
                        <div className="flex items-center gap-1.5 font-semibold">
                          <ShieldAlert className="h-4 w-4 shrink-0" aria-hidden="true" />
                          流程图校验发现以下问题：
                        </div>
                        <ul className="list-disc pl-5 text-[11px]">
                          {(validation.errors || []).map((err, i) => (
                            <li key={i}>{err}</li>
                          ))}
                        </ul>
                      </div>
                    )}
                  </div>
                )}

                {/* Canvas vs Form Schema Sub-View Switcher + Node Quick Add Bar */}
                <div className="flex flex-wrap items-center justify-between gap-2 border-t border-slate-800 pt-3">
                  <div className="inline-flex items-center gap-0.5 rounded-lg border border-slate-800 bg-slate-900/70 p-0.5">
                    <button
                      type="button"
                      onClick={() => setSubView("graph")}
                      className={`inline-flex h-7 items-center gap-1.5 rounded-md px-3 text-xs font-medium transition ${
                        subView === "graph"
                          ? "bg-slate-800 text-white"
                          : "text-slate-400 hover:text-white"
                      }`}
                    >
                      <GitBranch className="h-3.5 w-3.5" aria-hidden="true" />
                      可视化节点图 ({draft.graph.nodes.length})
                    </button>
                    <button
                      type="button"
                      onClick={() => setSubView("form")}
                      className={`inline-flex h-7 items-center gap-1.5 rounded-md px-3 text-xs font-medium transition ${
                        subView === "form"
                          ? "bg-slate-800 text-white"
                          : "text-slate-400 hover:text-white"
                      }`}
                    >
                      <FileSliders className="h-3.5 w-3.5" aria-hidden="true" />
                      动态表单字段 ({draft.form_schema.length})
                    </button>
                  </div>

                  {subView === "graph" && canManage && (
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="text-[11px] text-slate-500">添加节点：</span>
                      {(
                        [
                          "gateway",
                          "approval",
                          "freeze_gate",
                          "script_task",
                          "service_task",
                          "end",
                        ] as WorkflowNodeType[]
                      ).map((type) => (
                        <button
                          key={type}
                          type="button"
                          onClick={() => addNode(type)}
                          className="inline-flex h-7 items-center gap-1 rounded-md border border-slate-700 bg-slate-900/70 px-2 text-[11px] font-medium text-slate-300 transition hover:border-sky-500/40 hover:text-white"
                        >
                          <Plus className="h-3 w-3 text-sky-400" aria-hidden="true" />
                          {WORKFLOW_NODE_META[type].label}
                        </button>
                      ))}
                    </div>
                  )}
                </div>
              </section>

              {subView === "graph" ? (
                <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_340px]">
                  <WorkflowGraphCanvas
                    graph={draft.graph}
                    mode="editor"
                    selectedNodeKey={selectedNodeKey}
                    selectedEdgeIndex={selectedEdgeIndex}
                    onSelectNode={(key) => {
                      setSelectedNodeKey(key);
                      setSelectedEdgeIndex(null);
                    }}
                    onSelectEdge={(idx) => {
                      setSelectedEdgeIndex(idx);
                      setSelectedNodeKey(null);
                    }}
                  />

                  <WorkflowInspectorPanel
                    graph={draft.graph}
                    scripts={scripts}
                    selectedNodeKey={selectedNodeKey}
                    selectedEdgeIndex={selectedEdgeIndex}
                    canEdit={canManage}
                    onUpdateNode={(key, updater) =>
                      updateDraft((prev) => ({
                        ...prev,
                        graph: {
                          ...prev.graph,
                          nodes: prev.graph.nodes.map((n) => (n.key === key ? updater(n) : n)),
                        },
                      }))
                    }
                    onDeleteNode={(key) => {
                      updateDraft((prev) => ({
                        ...prev,
                        graph: {
                          nodes: prev.graph.nodes.filter((n) => n.key !== key),
                          edges: prev.graph.edges.filter((e) => e.from !== key && e.to !== key),
                        },
                      }));
                      setSelectedNodeKey(null);
                    }}
                    onAddEdge={(edge: WorkflowEdge) =>
                      updateDraft((prev) => ({
                        ...prev,
                        graph: { ...prev.graph, edges: [...prev.graph.edges, edge] },
                      }))
                    }
                    onUpdateEdge={(idx, edge) =>
                      updateDraft((prev) => ({
                        ...prev,
                        graph: {
                          ...prev.graph,
                          edges: prev.graph.edges.map((e, i) => (i === idx ? edge : e)),
                        },
                      }))
                    }
                    onDeleteEdge={(idx) => {
                      updateDraft((prev) => ({
                        ...prev,
                        graph: {
                          ...prev.graph,
                          edges: prev.graph.edges.filter((_, i) => i !== idx),
                        },
                      }));
                      setSelectedEdgeIndex(null);
                    }}
                    onSelectEdge={(idx) => {
                      setSelectedEdgeIndex(idx);
                      setSelectedNodeKey(null);
                    }}
                  />
                </div>
              ) : (
                /* Dynamic Form Schema Editor */
                <section className="kd-surface space-y-4 rounded-xl p-5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div>
                      <h3 className="text-sm font-semibold text-white">
                        工单动态表单 Schema（`form_schema`）
                      </h3>
                      <p className="mt-0.5 text-xs text-slate-400">
                        提交工单时自动渲染并校验，所有字段键值自动注入流程变量{" "}
                        <code className="kd-inline-code rounded px-1 font-mono">{"{{form.<key>}}"}</code>。
                      </p>
                    </div>
                    {canManage && (
                      <button
                        type="button"
                        onClick={() =>
                          updateDraft((prev) => ({
                            ...prev,
                            form_schema: [
                              ...prev.form_schema,
                              {
                                key: `field_${prev.form_schema.length + 1}`,
                                label: `自定义字段 ${prev.form_schema.length + 1}`,
                                type: "text",
                                required: false,
                              },
                            ],
                          }))
                        }
                        className={primaryClass}
                      >
                        <Plus className="h-3.5 w-3.5" aria-hidden="true" />
                        新增表单字段
                      </button>
                    )}
                  </div>

                  <div className="space-y-2.5">
                    {draft.form_schema.map((field, idx) => (
                      <div
                        key={idx}
                        className="grid gap-2.5 rounded-xl border border-slate-800 bg-slate-900/40 p-3.5 sm:grid-cols-2 lg:grid-cols-[140px_140px_150px_1fr_auto]"
                      >
                        <label className="block text-[11px] text-slate-400">
                          字段 Key
                          <input
                            disabled={!canManage}
                            className={`${fieldClass} font-mono`}
                            value={field.key}
                            onChange={(e) =>
                              updateDraft((prev) => ({
                                ...prev,
                                form_schema: prev.form_schema.map((f, i) =>
                                  i === idx ? { ...f, key: e.target.value } : f,
                                ),
                              }))
                            }
                          />
                        </label>
                        <label className="block text-[11px] text-slate-400">
                          展示标题
                          <input
                            disabled={!canManage}
                            className={fieldClass}
                            value={field.label}
                            onChange={(e) =>
                              updateDraft((prev) => ({
                                ...prev,
                                form_schema: prev.form_schema.map((f, i) =>
                                  i === idx ? { ...f, label: e.target.value } : f,
                                ),
                              }))
                            }
                          />
                        </label>
                        <label className="block text-[11px] text-slate-400">
                          控件类型
                          <select
                            disabled={!canManage}
                            className={fieldClass}
                            value={field.type}
                            onChange={(e) =>
                              updateDraft((prev) => ({
                                ...prev,
                                form_schema: prev.form_schema.map((f, i) =>
                                  i === idx ? { ...f, type: e.target.value } : f,
                                ),
                              }))
                            }
                          >
                            {FORM_FIELD_TYPES.map((t) => (
                              <option key={t.value} value={t.value}>
                                {t.label}
                              </option>
                            ))}
                          </select>
                        </label>
                        <div className="grid gap-2 sm:grid-cols-2">
                          <label className="block text-[11px] text-slate-400">
                            默认值
                            <input
                              disabled={!canManage}
                              className={`${fieldClass} font-mono`}
                              value={field.default === undefined ? "" : String(field.default)}
                              onChange={(e) =>
                                updateDraft((prev) => ({
                                  ...prev,
                                  form_schema: prev.form_schema.map((f, i) =>
                                    i === idx ? { ...f, default: e.target.value } : f,
                                  ),
                                }))
                              }
                            />
                          </label>
                          {field.type === "select" ? (
                            <label className="block text-[11px] text-slate-400">
                              选项（逗号分隔）
                              <input
                                disabled={!canManage}
                                className={`${fieldClass} font-mono`}
                                value={(field.options || []).join(",")}
                                onChange={(e) =>
                                  updateDraft((prev) => ({
                                    ...prev,
                                    form_schema: prev.form_schema.map((f, i) =>
                                      i === idx
                                        ? {
                                            ...f,
                                            options: e.target.value
                                              .split(/[,，]/)
                                              .map((s) => s.trim())
                                              .filter(Boolean),
                                          }
                                        : f,
                                    ),
                                  }))
                                }
                              />
                            </label>
                          ) : (
                            <div className="flex items-end gap-3 pb-1.5 text-xs text-slate-300">
                              <label className="inline-flex items-center gap-1.5">
                                <input
                                  type="checkbox"
                                  disabled={!canManage}
                                  checked={!!field.required}
                                  onChange={(e) =>
                                    updateDraft((prev) => ({
                                      ...prev,
                                      form_schema: prev.form_schema.map((f, i) =>
                                        i === idx ? { ...f, required: e.target.checked } : f,
                                      ),
                                    }))
                                  }
                                  className="h-3.5 w-3.5 accent-blue-600"
                                />
                                必填
                              </label>
                              <label className="inline-flex items-center gap-1.5">
                                <input
                                  type="checkbox"
                                  disabled={!canManage}
                                  checked={!!field.secret || field.type === "secret"}
                                  onChange={(e) =>
                                    updateDraft((prev) => ({
                                      ...prev,
                                      form_schema: prev.form_schema.map((f, i) =>
                                        i === idx ? { ...f, secret: e.target.checked } : f,
                                      ),
                                    }))
                                  }
                                  className="h-3.5 w-3.5 accent-blue-600"
                                />
                                脱敏
                              </label>
                            </div>
                          )}
                        </div>
                        {canManage && (
                          <div className="flex items-end pb-1">
                            <button
                              type="button"
                              aria-label={`删除字段 ${field.key}`}
                              onClick={() =>
                                updateDraft((prev) => ({
                                  ...prev,
                                  form_schema: prev.form_schema.filter((_, i) => i !== idx),
                                }))
                              }
                              className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 hover:bg-rose-500/20"
                            >
                              <Trash2 className="h-3.5 w-3.5" aria-hidden="true" />
                            </button>
                          </div>
                        )}
                      </div>
                    ))}
                  </div>
                </section>
              )}
            </div>
          )}
        </div>
      )}

      {/* Version History Modal */}
      {versionsOpen && draft && (
        <Modal
          title={`版本历史：${draft.name}`}
          description={`编码 ${draft.code} · 所有已发布版本均不可变，在途工单始终锁定启动时快照`}
          size="xl"
          onClose={() => setVersionsOpen(false)}
        >
          <div className="space-y-3 p-5 text-xs">
            {versionsLoading ? (
              <div className="py-8 text-center text-slate-400">正在加载版本历史…</div>
            ) : (
              versions.map((ver) => (
                <div
                  key={ver.id}
                  className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-800 bg-slate-900/50 p-3.5"
                >
                  <div className="space-y-1">
                    <div className="flex items-center gap-2">
                      <span className="rounded border border-sky-500/35 bg-sky-500/10 px-2 py-0.5 font-mono text-[11px] font-semibold text-sky-300">
                        v{ver.version}
                      </span>
                      <span className="font-medium text-white">{ver.name}</span>
                      <span className="font-mono text-[11px] text-slate-400">
                        {ver.graph.nodes.length} 节点 · {ver.form_schema.length} 表单项
                      </span>
                    </div>
                    <div className="text-[11px] text-slate-400">
                      发布人 {ver.created_by} · {formatDateTime(ver.created_at)}
                    </div>
                  </div>
                  <button
                    type="button"
                    onClick={() => {
                      setDraft(toDraft(ver));
                      setSelectedNodeKey(ver.graph.nodes[0]?.key || null);
                      setDirty(false);
                      setVersionsOpen(false);
                      toast("info", `已载入 v${ver.version} 快照到画布（保存将发布为新版本）`);
                    }}
                    className={secondaryClass}
                  >
                    载入到画布查看/衍生
                  </button>
                </div>
              ))
            )}
          </div>
        </Modal>
      )}
    </div>
  );
}
