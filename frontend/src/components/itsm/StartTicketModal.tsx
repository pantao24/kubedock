"use client";

import React, { useEffect, useState } from "react";
import {
  ArrowLeft,
  ArrowRight,
  CalendarClock,
  CheckCircle2,
  GitBranch,
  Send,
  Sparkles,
} from "lucide-react";
import Modal from "@/components/ui/Modal";
import { useToast } from "@/components/ui/ToastProvider";
import {
  fieldClass,
  primaryClass,
  secondaryClass,
  useWorkspaceData,
  useWorkspaceRequest,
} from "@/components/WorkspaceData";
import WorkflowGraphCanvas from "@/components/itsm/WorkflowGraphCanvas";
import DynamicFormRenderer from "@/components/itsm/DynamicFormRenderer";
import {
  PRIORITY_META,
  RISK_LEVEL_META,
  TRIGGER_EVENTS,
  TriggerResolveResult,
  WorkflowDefinition,
  WorkflowInstanceDetail,
  buildInitialFormValues,
  getCategoryMeta,
  parseMatchConditionsText,
  validateDynamicForm,
} from "@/lib/itsmWorkflow";

interface Props {
  onClose: () => void;
  onCreated: (detail: WorkflowInstanceDetail) => void;
}

export default function StartTicketModal({ onClose, onCreated }: Props) {
  const send = useWorkspaceRequest();
  const toast = useToast();
  const wfState = useWorkspaceData<{ workflows: WorkflowDefinition[] }>("itsm/workflows");
  const workflows = (wfState.data?.workflows || []).filter((w) => w.enabled);

  const [step, setStep] = useState<1 | 2>(1);
  const [pickMode, setPickMode] = useState<"template" | "event">("template");
  const [selectedDef, setSelectedDef] = useState<WorkflowDefinition | null>(null);

  // Trigger event auto-resolve mode
  const [triggerEvent, setTriggerEvent] = useState("app_release");
  const [triggerCtxText, setTriggerCtxText] = useState("env=prod, tier=P0");
  const [resolving, setResolving] = useState(false);
  const [resolved, setResolved] = useState<TriggerResolveResult | null>(null);
  const [resolveErr, setResolveErr] = useState("");

  // Step 2: Form & schedule
  const [title, setTitle] = useState("");
  const [priority, setPriority] = useState("normal");
  const [formValues, setFormValues] = useState<Record<string, unknown>>({});
  const [formErrors, setFormErrors] = useState<Record<string, string>>({});
  const [plannedStart, setPlannedStart] = useState("");
  const [plannedEnd, setPlannedEnd] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [submitErr, setSubmitErr] = useState("");

  useEffect(() => {
    if (!selectedDef && workflows.length > 0 && pickMode === "template") {
      setSelectedDef(workflows[0]);
    }
  }, [workflows, selectedDef, pickMode]);

  const enterStep2 = (def: WorkflowDefinition) => {
    setSelectedDef(def);
    setFormValues(buildInitialFormValues(def.form_schema));
    setFormErrors({});
    setTitle("");
    setSubmitErr("");
    setStep(2);
  };

  const handleResolveEvent = async () => {
    const { conditions, error } = parseMatchConditionsText(triggerCtxText);
    if (error) {
      setResolveErr(error);
      return;
    }
    setResolving(true);
    setResolveErr("");
    try {
      const res = await send<TriggerResolveResult>("itsm/trigger-bindings/resolve", "POST", {
        trigger_event: triggerEvent,
        context: conditions,
      });
      setResolved(res);
      if (res.matched && res.definition) {
        setSelectedDef(res.definition);
      }
    } catch (err) {
      setResolveErr((err as Error).message);
    } finally {
      setResolving(false);
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selectedDef) return;
    const { valid, errors } = validateDynamicForm(selectedDef.form_schema, formValues);
    setFormErrors(errors);
    if (!valid) return;

    setSubmitting(true);
    setSubmitErr("");
    try {
      const envVal =
        typeof formValues.env === "string" && formValues.env.trim()
          ? formValues.env.trim()
          : undefined;
      const payload: Record<string, unknown> = {
        definition_code: selectedDef.code,
        definition_version: selectedDef.version,
        title: title.trim() || `${selectedDef.name}${envVal ? ` (${envVal})` : ""}`,
        priority,
        environment: envVal,
        form_data: formValues,
      };
      if (pickMode === "event" && triggerEvent) {
        payload.trigger_event = triggerEvent;
      }
      if (plannedStart) {
        payload.planned_start_at = new Date(plannedStart).toISOString();
      }
      if (plannedEnd) {
        payload.planned_end_at = new Date(plannedEnd).toISOString();
      }
      const created = await send<WorkflowInstanceDetail>("itsm/instances", "POST", payload);
      toast("success", `工单 ${created.ticket_no} 已创建并进入流程流转`);
      onCreated(created);
    } catch (err) {
      setSubmitErr((err as Error).message);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Modal
      title={step === 1 ? "发起新工单 · 第 1 步：选择流程模板" : `发起新工单 · 第 2 步：${selectedDef?.name || ""}`}
      description={
        step === 1
          ? "选择版本化流程模板，或按业务事件自动匹配对应审批与自动化执行链路。"
          : `已锁定不可变流程快照 ${selectedDef?.code}@v${selectedDef?.version} · 提交后自动生成 CHG 单号`
      }
      size="2xl"
      busy={submitting}
      onClose={onClose}
    >
      {step === 1 ? (
        <div className="space-y-4 overflow-y-auto p-5 text-xs">
          {/* Pick Mode Toggle */}
          <div className="inline-flex items-center gap-0.5 rounded-lg border border-slate-800 bg-slate-900/70 p-0.5">
            <button
              type="button"
              onClick={() => setPickMode("template")}
              className={`inline-flex h-7 items-center gap-1.5 rounded-md px-3 text-xs font-medium transition ${
                pickMode === "template" ? "bg-slate-800 text-white" : "text-slate-400 hover:text-white"
              }`}
            >
              <GitBranch className="h-3.5 w-3.5" aria-hidden="true" />
              按流程模板选择
            </button>
            <button
              type="button"
              onClick={() => setPickMode("event")}
              className={`inline-flex h-7 items-center gap-1.5 rounded-md px-3 text-xs font-medium transition ${
                pickMode === "event" ? "bg-slate-800 text-white" : "text-slate-400 hover:text-white"
              }`}
            >
              <Sparkles className="h-3.5 w-3.5" aria-hidden="true" />
              按业务事件自动匹配
            </button>
          </div>

          {pickMode === "template" ? (
            <div className="grid gap-3 sm:grid-cols-2">
              {workflows.map((wf) => {
                const active = selectedDef?.code === wf.code;
                const cat = getCategoryMeta(wf.category);
                const risk = RISK_LEVEL_META[wf.risk_level] || RISK_LEVEL_META.medium;
                return (
                  <button
                    key={wf.code}
                    type="button"
                    onClick={() => setSelectedDef(wf)}
                    className={`rounded-xl border p-4 text-left transition ${
                      active
                        ? "border-sky-500/60 bg-sky-500/10 ring-1 ring-sky-500/30"
                        : "border-slate-800 bg-slate-900/40 hover:border-slate-700"
                    }`}
                  >
                    <div className="flex items-start justify-between gap-2">
                      <div>
                        <div className="text-[13px] font-semibold text-white">{wf.name}</div>
                        <div className="mt-0.5 font-mono text-[11px] text-slate-400">
                          {wf.code} · v{wf.version}
                        </div>
                      </div>
                      <span className={`rounded border px-1.5 py-0.5 text-[10px] font-medium ${risk.cls}`}>
                        {risk.label}
                      </span>
                    </div>
                    <p className="mt-2 line-clamp-2 text-[11px] leading-relaxed text-slate-400">
                      {wf.description}
                    </p>
                    <div className="mt-3 flex flex-wrap items-center gap-1.5 text-[10px]">
                      <span className={`rounded border px-1.5 py-0.5 font-medium ${cat.badgeClass}`}>
                        {cat.label}
                      </span>
                      <span className="rounded border border-slate-800 bg-slate-900 px-1.5 py-0.5 font-mono text-slate-400">
                        {wf.graph.nodes.length} 节点
                      </span>
                      <span className="rounded border border-slate-800 bg-slate-900 px-1.5 py-0.5 font-mono text-slate-400">
                        SLA {Math.round(wf.sla_minutes / 60)}h
                      </span>
                    </div>
                  </button>
                );
              })}
            </div>
          ) : (
            <div className="space-y-3 rounded-xl border border-slate-800 bg-slate-900/40 p-4">
              <div className="grid gap-3 sm:grid-cols-2">
                <label className="block font-medium text-slate-400">
                  业务触发事件
                  <select
                    className={fieldClass}
                    value={triggerEvent}
                    onChange={(e) => setTriggerEvent(e.target.value)}
                  >
                    {TRIGGER_EVENTS.map((ev) => (
                      <option key={ev.value} value={ev.value}>
                        {ev.label}
                      </option>
                    ))}
                  </select>
                </label>
                <label className="block font-medium text-slate-400">
                  上下文条件（如 env=prod, tier=P0）
                  <input
                    className={`${fieldClass} font-mono`}
                    value={triggerCtxText}
                    onChange={(e) => setTriggerCtxText(e.target.value)}
                  />
                </label>
              </div>
              <button
                type="button"
                disabled={resolving}
                onClick={() => void handleResolveEvent()}
                className={secondaryClass}
              >
                <Sparkles className="h-3.5 w-3.5 text-sky-400" aria-hidden="true" />
                {resolving ? "正在解析触发绑定…" : "匹配适用流程"}
              </button>
              {resolveErr && <p className="text-rose-400">{resolveErr}</p>}
              {resolved && (
                <div
                  className={`rounded-lg border px-3 py-2.5 ${
                    resolved.matched
                      ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-300"
                      : "border-amber-500/30 bg-amber-500/10 text-amber-300"
                  }`}
                >
                  {resolved.matched && resolved.definition ? (
                    <div className="flex items-center gap-2">
                      <CheckCircle2 className="h-4 w-4 shrink-0" aria-hidden="true" />
                      <span>
                        已自动匹配流程 <strong>{resolved.definition.name}</strong> (
                        <code className="font-mono">{resolved.definition.code}@v{resolved.definition.version}</code>)
                      </span>
                    </div>
                  ) : (
                    <span>{resolved.reason || "未命中绑定规则，请调整上下文或手动选择流程模板。"}</span>
                  )}
                </div>
              )}
            </div>
          )}

          {/* Compact Route Preview on Step 1 */}
          {selectedDef && (
            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <span className="kd-section-eyebrow">即将流转路线预览</span>
                <span className="font-mono text-[11px] text-slate-400">
                  {selectedDef.code} · v{selectedDef.version}
                </span>
              </div>
              <WorkflowGraphCanvas graph={selectedDef.graph} mode="preview" />
            </div>
          )}

          <div className="flex justify-end gap-2 border-t border-slate-800 pt-4">
            <button type="button" onClick={onClose} className={secondaryClass}>
              取消
            </button>
            <button
              type="button"
              disabled={!selectedDef}
              onClick={() => selectedDef && enterStep2(selectedDef)}
              className={primaryClass}
            >
              下一步：填写工单表单
              <ArrowRight className="h-3.5 w-3.5" aria-hidden="true" />
            </button>
          </div>
        </div>
      ) : (
        <form onSubmit={handleSubmit} className="space-y-4 overflow-y-auto p-5 text-xs">
          {/* Top Route Preview */}
          {selectedDef && (
            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <span className="kd-section-eyebrow">审批与执行路线预览</span>
                <span className="font-mono text-[11px] text-sky-300">
                  {selectedDef.name} · v{selectedDef.version}
                </span>
              </div>
              <WorkflowGraphCanvas graph={selectedDef.graph} mode="preview" />
            </div>
          )}

          {/* Ticket Basic Info */}
          <div className="grid gap-3 sm:grid-cols-[1fr_160px]">
            <label className="block font-medium text-slate-400">
              工单标题（留空将自动按模板生成）
              <input
                className={fieldClass}
                placeholder={`例如：${selectedDef?.name || "生产变更"} - 本次发布/申请说明`}
                value={title}
                onChange={(e) => setTitle(e.target.value)}
              />
            </label>
            <label className="block font-medium text-slate-400">
              优先级
              <select
                className={fieldClass}
                value={priority}
                onChange={(e) => setPriority(e.target.value)}
              >
                {Object.entries(PRIORITY_META).map(([k, v]) => (
                  <option key={k} value={k}>
                    {v.label} ({k})
                  </option>
                ))}
              </select>
            </label>
          </div>

          {/* Dynamic Form Fields */}
          <div className="rounded-xl border border-slate-800 bg-slate-900/35 p-4">
            <p className="kd-section-eyebrow mb-3">动态表单参数</p>
            <DynamicFormRenderer
              schema={selectedDef?.form_schema || []}
              values={formValues}
              errors={formErrors}
              onChange={(k, v) => {
                setFormValues((prev) => ({ ...prev, [k]: v }));
                if (formErrors[k]) {
                  setFormErrors((prev) => {
                    const next = { ...prev };
                    delete next[k];
                    return next;
                  });
                }
              }}
              disabled={submitting}
            />
          </div>

          {/* Optional Planned Change Window */}
          <div className="rounded-xl border border-slate-800 bg-slate-900/35 p-4">
            <div className="mb-2.5 flex items-center gap-1.5 font-medium text-slate-300">
              <CalendarClock className="h-3.5 w-3.5 text-sky-400" aria-hidden="true" />
              计划变更时间窗口（选填 · 填写后将同步呈现在「变更日历」中）
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="block text-slate-400">
                计划开始时间
                <input
                  type="datetime-local"
                  className={`${fieldClass} font-mono`}
                  value={plannedStart}
                  onChange={(e) => setPlannedStart(e.target.value)}
                />
              </label>
              <label className="block text-slate-400">
                计划结束时间
                <input
                  type="datetime-local"
                  className={`${fieldClass} font-mono`}
                  value={plannedEnd}
                  onChange={(e) => setPlannedEnd(e.target.value)}
                />
              </label>
            </div>
          </div>

          {submitErr && (
            <p role="alert" className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-rose-300">
              {submitErr}
            </p>
          )}

          <div className="flex items-center justify-between border-t border-slate-800 pt-4">
            <button
              type="button"
              disabled={submitting}
              onClick={() => setStep(1)}
              className={secondaryClass}
            >
              <ArrowLeft className="h-3.5 w-3.5" aria-hidden="true" />
              返回选模板
            </button>
            <div className="flex items-center gap-2">
              <button type="button" disabled={submitting} onClick={onClose} className={secondaryClass}>
                取消
              </button>
              <button type="submit" disabled={submitting} className={primaryClass}>
                <Send className="h-3.5 w-3.5" aria-hidden="true" />
                {submitting ? "提交中…" : "提交并生成 CHG 工单"}
              </button>
            </div>
          </div>
        </form>
      )}
    </Modal>
  );
}
