"use client";

import React, { useState } from "react";
import {
  ArrowRight,
  CheckCircle2,
  Edit3,
  Play,
  Plus,
  Sparkles,
  Trash2,
  XCircle,
} from "lucide-react";
import Modal from "@/components/ui/Modal";
import { useConfirm } from "@/components/ui/ConfirmDialog";
import { useToast } from "@/components/ui/ToastProvider";
import {
  LoadState,
  fieldClass,
  primaryClass,
  secondaryClass,
  useWorkspaceData,
  useWorkspaceRequest,
} from "@/components/WorkspaceData";
import {
  TRIGGER_EVENTS,
  TriggerBinding,
  TriggerResolveResult,
  WorkflowDefinition,
  formatMatchConditions,
  getTriggerEventLabel,
  parseMatchConditionsText,
} from "@/lib/itsmWorkflow";

interface Props {
  workflows: WorkflowDefinition[];
  canManage: boolean;
  onJumpToWorkflow: (code: string) => void;
}

export default function TriggerBindingsTab({ workflows, canManage, onJumpToWorkflow }: Props) {
  const send = useWorkspaceRequest();
  const toast = useToast();
  const confirm = useConfirm();
  const bindingsState = useWorkspaceData<{ bindings: TriggerBinding[] }>("itsm/trigger-bindings");

  // Resolve simulator state
  const [simEvent, setSimEvent] = useState("app_release");
  const [simContextText, setSimContextText] = useState("env=prod, tier=P0");
  const [simBusy, setSimBusy] = useState(false);
  const [simResult, setSimResult] = useState<TriggerResolveResult | null>(null);
  const [simError, setSimError] = useState("");

  // Create / Edit modal state
  const [editing, setEditing] = useState<TriggerBinding | "new" | null>(null);
  const [formEvent, setFormEvent] = useState("app_release");
  const [formName, setFormName] = useState("");
  const [formPriority, setFormPriority] = useState(10);
  const [formConditionsText, setFormConditionsText] = useState("env=prod");
  const [formDefCode, setFormDefCode] = useState("");
  const [formEnabled, setFormEnabled] = useState(true);
  const [formBusy, setFormBusy] = useState(false);
  const [formError, setFormError] = useState("");

  const wfMap = new Map(workflows.map((w) => [w.code, w]));

  const openCreate = () => {
    setEditing("new");
    setFormEvent("app_release");
    setFormName("");
    setFormPriority(10);
    setFormConditionsText("env=prod");
    setFormDefCode(workflows[0]?.code || "");
    setFormEnabled(true);
    setFormError("");
  };

  const openEdit = (b: TriggerBinding) => {
    setEditing(b);
    setFormEvent(b.trigger_event);
    setFormName(b.name);
    setFormPriority(b.priority);
    setFormConditionsText(formatMatchConditions(b.match_conditions));
    setFormDefCode(b.definition_code);
    setFormEnabled(b.enabled);
    setFormError("");
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    const { conditions, error } = parseMatchConditionsText(formConditionsText);
    if (error) {
      setFormError(error);
      return;
    }
    setFormBusy(true);
    setFormError("");
    try {
      const payload = {
        trigger_event: formEvent,
        name: formName.trim(),
        priority: Number(formPriority) || 10,
        match_conditions: conditions,
        definition_code: formDefCode,
        enabled: formEnabled,
      };
      if (editing === "new") {
        await send("itsm/trigger-bindings", "POST", payload);
        toast("success", `已创建触发绑定「${payload.name}」`);
      } else if (editing) {
        await send(`itsm/trigger-bindings/${editing.id}`, "PUT", payload);
        toast("success", `已更新触发绑定「${payload.name}」`);
      }
      setEditing(null);
      bindingsState.reload();
    } catch (err) {
      setFormError((err as Error).message);
    } finally {
      setFormBusy(false);
    }
  };

  const handleDelete = async (b: TriggerBinding) => {
    const ok = await confirm({
      title: "删除触发绑定",
      target: `${b.name} (${b.trigger_event} → ${b.definition_code})`,
      warning: "删除后该业务事件将不再匹配此绑定规则，可能回退至低优先级规则或默认放行。",
    });
    if (!ok) return;
    try {
      await send(`itsm/trigger-bindings/${b.id}`, "DELETE");
      toast("success", `已删除触发绑定「${b.name}」`);
      bindingsState.reload();
    } catch (err) {
      toast("error", (err as Error).message);
    }
  };

  const handleSimulateResolve = async (e: React.FormEvent) => {
    e.preventDefault();
    const { conditions, error } = parseMatchConditionsText(simContextText);
    if (error) {
      setSimError(error);
      return;
    }
    setSimBusy(true);
    setSimError("");
    try {
      const res = await send<TriggerResolveResult>("itsm/trigger-bindings/resolve", "POST", {
        trigger_event: simEvent,
        context: conditions,
      });
      setSimResult(res);
    } catch (err) {
      setSimError((err as Error).message);
      setSimResult(null);
    } finally {
      setSimBusy(false);
    }
  };

  const bindings = [...(bindingsState.data?.bindings || [])].sort(
    (a, b) => a.priority - b.priority || a.id - b.id,
  );

  return (
    <div className="space-y-5">
      {/* Interactive Resolve Simulator Bar */}
      <section className="kd-surface rounded-xl p-5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <span className="flex h-7 w-7 items-center justify-center rounded-lg border border-sky-500/30 bg-sky-500/10 text-sky-400">
              <Sparkles className="h-3.5 w-3.5" aria-hidden="true" />
            </span>
            <div>
              <h2 className="text-sm font-semibold tracking-tight text-white">
                模拟触发解析（Resolve 联调器）
              </h2>
              <p className="text-xs text-slate-400">
                输入全平台任意业务事件与上下文条件，实时验证命中的绑定规则与流程版本。
              </p>
            </div>
          </div>
          <div className="flex flex-wrap gap-1.5">
            {[
              { label: "生产发布 P0", event: "app_release", ctx: "env=prod, tier=P0" },
              { label: "K8s 扩缩容", event: "k8s_prod_scale", ctx: "env=prod, replicas=8" },
              { label: "临时权限", event: "iam_temp_access", ctx: "scope_type=project" },
            ].map((preset) => (
              <button
                key={preset.label}
                type="button"
                onClick={() => {
                  setSimEvent(preset.event);
                  setSimContextText(preset.ctx);
                }}
                className="rounded-md border border-slate-800 bg-slate-900/70 px-2 py-1 text-[11px] text-slate-300 transition hover:border-slate-700 hover:text-white"
              >
                {preset.label}
              </button>
            ))}
          </div>
        </div>

        <form onSubmit={handleSimulateResolve} className="mt-4 grid gap-3 md:grid-cols-[240px_1fr_auto]">
          <select
            aria-label="模拟业务触发事件"
            value={simEvent}
            onChange={(e) => setSimEvent(e.target.value)}
            className="h-9 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs text-white outline-none focus:border-sky-500"
          >
            {TRIGGER_EVENTS.map((ev) => (
              <option key={ev.value} value={ev.value}>
                {ev.label}
              </option>
            ))}
          </select>

          <input
            aria-label="模拟上下文条件"
            placeholder="输入上下文键值对，如 env=prod, tier=P0"
            value={simContextText}
            onChange={(e) => setSimContextText(e.target.value)}
            className="h-9 rounded-lg border border-slate-700 bg-slate-900 px-3 font-mono text-xs text-white placeholder:text-slate-500 outline-none focus:border-sky-500"
          />

          <button type="submit" disabled={simBusy} className={`${primaryClass} h-9 px-4`}>
            <Play className="h-3.5 w-3.5" aria-hidden="true" />
            {simBusy ? "解析中…" : "模拟解析"}
          </button>
        </form>

        {simError && (
          <p role="alert" className="mt-3 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
            {simError}
          </p>
        )}

        {simResult && (
          <div
            className={`mt-3 flex flex-wrap items-center justify-between gap-3 rounded-xl border px-4 py-3 text-xs ${
              simResult.matched
                ? "border-emerald-500/35 bg-emerald-500/10"
                : "border-amber-500/35 bg-amber-500/10"
            }`}
          >
            <div className="flex items-start gap-2.5">
              {simResult.matched ? (
                <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-emerald-400" aria-hidden="true" />
              ) : (
                <XCircle className="mt-0.5 h-4 w-4 shrink-0 text-amber-400" aria-hidden="true" />
              )}
              <div>
                {simResult.matched && simResult.binding && simResult.definition ? (
                  <>
                    <div className="font-semibold text-white">
                      命中绑定：{simResult.binding.name}（优先级 P{simResult.binding.priority}）
                    </div>
                    <div className="mt-1 flex flex-wrap items-center gap-2 text-slate-300">
                      <span>自动套用流程：</span>
                      <span className="rounded border border-sky-500/30 bg-sky-500/15 px-2 py-0.5 font-medium text-sky-300">
                        {simResult.definition.name}
                      </span>
                      <span className="rounded border border-slate-700 bg-slate-900 px-1.5 py-0.5 font-mono text-[11px] text-slate-300">
                        {simResult.definition.code} · v{simResult.definition.version}
                      </span>
                    </div>
                  </>
                ) : (
                  <div className="font-medium text-amber-300">
                    未命中任何启用的触发绑定：{simResult.reason || "当前上下文没有匹配的绑定规则"}
                  </div>
                )}
              </div>
            </div>

            {simResult.matched && simResult.definition && (
              <button
                type="button"
                onClick={() => onJumpToWorkflow(simResult.definition!.code)}
                className={secondaryClass}
              >
                查看该流程图
                <ArrowRight className="h-3.5 w-3.5" aria-hidden="true" />
              </button>
            )}
          </div>
        )}
      </section>

      {/* Bindings Table */}
      <section className="kd-surface overflow-hidden rounded-xl">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-800 px-5 py-3.5">
          <div>
            <h2 className="text-sm font-semibold tracking-tight text-white">
              全平台业务事件触发绑定 ({bindings.length})
            </h2>
            <p className="mt-0.5 text-xs text-slate-400">
              一套流程引擎适配服务发布、K8s 高危变更与 IAM 临时授权，按优先级升序（数值越小越优先）顺序匹配。
            </p>
          </div>
          {canManage && (
            <button type="button" onClick={openCreate} className={primaryClass}>
              <Plus className="h-3.5 w-3.5" aria-hidden="true" />
              新建触发绑定
            </button>
          )}
        </div>

        <LoadState error={bindingsState.error} loaded={!!bindingsState.data} />

        {bindingsState.data && bindings.length === 0 && (
          <div className="py-12 text-center text-xs text-slate-400">暂无触发绑定规则</div>
        )}

        {bindings.length > 0 && (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead>
                <tr className="border-b border-slate-800 bg-slate-900/40 text-[11px] font-medium tracking-wider text-slate-400 uppercase">
                  <th className="px-4 py-2.5">优先级</th>
                  <th className="px-4 py-2.5">业务触发事件</th>
                  <th className="px-4 py-2.5">绑定规则名称</th>
                  <th className="px-4 py-2.5">匹配条件</th>
                  <th className="px-4 py-2.5">目标流程模板</th>
                  <th className="px-4 py-2.5">状态</th>
                  {canManage && <th className="px-4 py-2.5 text-right">操作</th>}
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800">
                {bindings.map((b) => {
                  const def = wfMap.get(b.definition_code);
                  const condEntries = Object.entries(b.match_conditions || {});
                  return (
                    <tr key={b.id} className="transition hover:bg-slate-800/30">
                      <td className="px-4 py-3 font-mono font-semibold text-slate-200">
                        #{b.priority}
                      </td>
                      <td className="px-4 py-3">
                        <span className="inline-flex rounded-md border border-indigo-500/30 bg-indigo-500/10 px-2 py-0.5 font-mono text-[11px] text-indigo-300">
                          {b.trigger_event}
                        </span>
                      </td>
                      <td className="px-4 py-3 font-medium text-white">{b.name}</td>
                      <td className="px-4 py-3">
                        {condEntries.length === 0 ? (
                          <span className="text-slate-500">全部上下文（通配）</span>
                        ) : (
                          <div className="flex flex-wrap gap-1">
                            {condEntries.map(([k, v]) => (
                              <span
                                key={k}
                                className="rounded border border-slate-700 bg-slate-900 px-1.5 py-0.5 font-mono text-[11px] text-slate-300"
                              >
                                {k}={String(v)}
                              </span>
                            ))}
                          </div>
                        )}
                      </td>
                      <td className="px-4 py-3">
                        <button
                          type="button"
                          onClick={() => onJumpToWorkflow(b.definition_code)}
                          className="inline-flex items-center gap-1.5 text-left text-sky-400 transition hover:text-sky-300"
                        >
                          <span className="font-medium">{def?.name || b.definition_code}</span>
                          {def && (
                            <span className="rounded border border-slate-700 bg-slate-900 px-1.5 py-0.5 font-mono text-[10px] text-slate-300">
                              v{def.version}
                            </span>
                          )}
                        </button>
                      </td>
                      <td className="px-4 py-3">
                        <span
                          className={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-medium ${
                            b.enabled
                              ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-300"
                              : "border-slate-700 bg-slate-800 text-slate-400"
                          }`}
                        >
                          <span className="h-1.5 w-1.5 rounded-full bg-current" />
                          {b.enabled ? "已启用" : "已停用"}
                        </span>
                      </td>
                      {canManage && (
                        <td className="px-4 py-3 text-right">
                          <div className="inline-flex items-center gap-1">
                            <button
                              type="button"
                              aria-label={`编辑 ${b.name}`}
                              onClick={() => openEdit(b)}
                              className="inline-flex h-7 items-center gap-1 rounded-md border border-slate-700 px-2 text-[11px] text-slate-300 hover:bg-slate-800 hover:text-white"
                            >
                              <Edit3 className="h-3 w-3" aria-hidden="true" />
                              编辑
                            </button>
                            <button
                              type="button"
                              aria-label={`删除 ${b.name}`}
                              onClick={() => void handleDelete(b)}
                              className="inline-flex h-7 items-center gap-1 rounded-md border border-rose-500/30 bg-rose-500/10 px-2 text-[11px] text-rose-300 hover:bg-rose-500/20"
                            >
                              <Trash2 className="h-3 w-3" aria-hidden="true" />
                              删除
                            </button>
                          </div>
                        </td>
                      )}
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {/* Create / Edit Modal */}
      {editing && (
        <Modal
          title={editing === "new" ? "新建流程触发绑定" : "编辑流程触发绑定"}
          description="配置业务触发事件与上下文条件，命中的请求将自动套用对应流程模板的最新启用版本。"
          size="lg"
          busy={formBusy}
          onClose={() => setEditing(null)}
        >
          <form onSubmit={handleSave} className="space-y-4 p-5 text-xs">
            <label className="block font-medium text-slate-400">
              绑定规则名称 <span className="text-rose-400">*</span>
              <input
                required
                className={fieldClass}
                placeholder="例如：生产核心 P0 服务发布双审规则"
                value={formName}
                onChange={(e) => setFormName(e.target.value)}
              />
            </label>

            <div className="grid gap-3 sm:grid-cols-2">
              <label className="block font-medium text-slate-400">
                业务触发事件
                <select
                  className={fieldClass}
                  value={formEvent}
                  onChange={(e) => setFormEvent(e.target.value)}
                >
                  {TRIGGER_EVENTS.map((ev) => (
                    <option key={ev.value} value={ev.value}>
                      {getTriggerEventLabel(ev.value)}
                    </option>
                  ))}
                </select>
              </label>

              <label className="block font-medium text-slate-400">
                优先级（数值越小越优先）
                <input
                  type="number"
                  min={1}
                  className={`${fieldClass} font-mono`}
                  value={formPriority}
                  onChange={(e) => setFormPriority(Number(e.target.value) || 10)}
                />
              </label>
            </div>

            <label className="block font-medium text-slate-400">
              目标流程模板 <span className="text-rose-400">*</span>
              <select
                required
                className={fieldClass}
                value={formDefCode}
                onChange={(e) => setFormDefCode(e.target.value)}
              >
                <option value="">选择流程模板…</option>
                {workflows.map((wf) => (
                  <option key={wf.code} value={wf.code}>
                    {wf.name} ({wf.code} · v{wf.version})
                  </option>
                ))}
              </select>
            </label>

            <label className="block font-medium text-slate-400">
              匹配条件（支持 <code className="font-mono">env=prod, tier=P0</code> 或 JSON 对象，留空则通配该事件）
              <input
                className={`${fieldClass} font-mono`}
                placeholder="env=prod, tier=P0"
                value={formConditionsText}
                onChange={(e) => setFormConditionsText(e.target.value)}
              />
            </label>

            <label className="inline-flex items-center gap-2 text-slate-300">
              <input
                type="checkbox"
                checked={formEnabled}
                onChange={(e) => setFormEnabled(e.target.checked)}
                className="h-3.5 w-3.5 accent-blue-600"
              />
              立即启用该触发绑定规则
            </label>

            {formError && (
              <p role="alert" className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-rose-300">
                {formError}
              </p>
            )}

            <div className="flex justify-end gap-2 border-t border-slate-800 pt-4">
              <button type="button" disabled={formBusy} onClick={() => setEditing(null)} className={secondaryClass}>
                取消
              </button>
              <button type="submit" disabled={formBusy} className={primaryClass}>
                {formBusy ? "保存中…" : editing === "new" ? "创建绑定" : "保存修改"}
              </button>
            </div>
          </form>
        </Modal>
      )}
    </div>
  );
}
