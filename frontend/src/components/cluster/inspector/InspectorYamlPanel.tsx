import type { InspectedTarget } from "@/components/ClusterInspectorDrawer";
import type { DryRunApplyResult } from "@/lib/types";
import {
  AlertCircle,
  Check,
  CheckCircle2,
  Copy,
  Edit3,
  FlaskConical,
  Save
} from "lucide-react";
import React from "react";

interface Props {
  yamlEditing: boolean;
  canApply: boolean;
  canEdit: boolean;
  approvalKinds: readonly ("prod_edit_compute" | "prod_edit_env")[];
  onRequestApproval: (kind: "prod_edit_compute" | "prod_edit_env") => void;
  target: Exclude<InspectedTarget, { kind: "Node" | "Secret" }>;
  setYamlEditing: React.Dispatch<React.SetStateAction<boolean>>;
  loadYAML: () => Promise<void>;
  yamlSaving: boolean;
  yamlDryRunning: boolean;
  yamlDryRunResult: DryRunApplyResult | null;
  handleDryRunYAML: () => Promise<void>;
  handleSaveYAML: () => Promise<void>;
  handleCopy: (key: string, txt: string) => void;
  yamlText: string;
  copiedKey: string | null;
  setYamlText: React.Dispatch<React.SetStateAction<string>>;
  onClearDryRun: () => void;
  yamlLoading: boolean;
}

export default function InspectorYamlPanel({
  yamlEditing,
  canApply,
  canEdit,
  approvalKinds,
  onRequestApproval,
  target,
  setYamlEditing,
  loadYAML,
  yamlSaving,
  yamlDryRunning,
  yamlDryRunResult,
  handleDryRunYAML,
  handleSaveYAML,
  handleCopy,
  yamlText,
  copiedKey,
  setYamlText,
  onClearDryRun,
  yamlLoading,
}: Props) {
  return (
    <div className="flex h-full flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-slate-400">
          {yamlEditing
            ? "编辑容器配置后保存或提交审批"
            : "已自动剔除 managedFields 冗余元数据"}
        </span>
        <div className="flex items-center gap-1.5">
          {canEdit && target.kind !== "Pod" && (
            yamlEditing ? (
              <>
                <button
                  type="button"
                  onClick={() => {
                    setYamlEditing(false);
                    onClearDryRun();
                    void loadYAML();
                  }}
                  className="rounded-lg border border-slate-700 px-2.5 py-1 text-[11px] text-slate-300 hover:bg-slate-800"
                >
                  取消
                </button>
                {approvalKinds.map((kind) => (
                  <button key={kind} type="button" disabled={yamlSaving || yamlDryRunning} onClick={() => onRequestApproval(kind)} className="rounded-lg border border-sky-500/40 px-3 py-1 text-xs text-sky-300">
                    {kind === "prod_edit_compute" ? "申请配额变更" : "申请环境变量变更"}
                  </button>
                ))}
                {canApply && (
                  <>
                    <button
                      type="button"
                      disabled={yamlSaving || yamlDryRunning || !yamlText.trim()}
                      onClick={() => void handleDryRunYAML()}
                      className="inline-flex items-center gap-1 rounded-lg border border-sky-500/40 bg-sky-500/10 px-2.5 py-1 text-[11px] font-medium text-sky-300 hover:bg-sky-500/20 disabled:opacity-50"
                    >
                      <FlaskConical className="h-3.5 w-3.5" />
                      {yamlDryRunning ? "预检中..." : "Dry-Run 预检"}
                    </button>
                    <button
                      type="button"
                      disabled={yamlSaving || yamlDryRunning}
                      onClick={handleSaveYAML}
                      className="inline-flex items-center gap-1 rounded-lg bg-sky-500 px-3 py-1 text-[11px] font-medium text-white hover:bg-sky-400 disabled:opacity-50"
                    >
                      <Save className="h-3.5 w-3.5" />
                      {yamlSaving
                        ? "Apply 中..."
                        : yamlDryRunResult?.valid
                        ? "预检通过 · 立即 Apply"
                        : "保存并 Apply"}
                    </button>
                  </>
                )}
              </>
            ) : (
              <button
                type="button"
                onClick={() => setYamlEditing(true)}
                className="inline-flex items-center gap-1 rounded-lg border border-sky-500/40 bg-sky-500/10 px-2.5 py-1 text-[11px] text-sky-300 hover:bg-sky-500/20"
              >
                <Edit3 className="h-3.5 w-3.5" />
                在线编辑 YAML
              </button>
            )
          )}
          <button
            type="button"
            onClick={() => handleCopy("__yaml__", yamlText)}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1 text-[11px] text-slate-200 hover:bg-slate-800"
          >
            {copiedKey === "__yaml__" ? (
              <>
                <Check className="h-3.5 w-3.5 text-emerald-400" />
                已复制
              </>
            ) : (
              <>
                <Copy className="h-3.5 w-3.5" />
                复制 YAML
              </>
            )}
          </button>
        </div>
      </div>

      {yamlDryRunResult && (
        <div
          className={`space-y-2 rounded-xl border p-3 text-xs ${
            yamlDryRunResult.valid
              ? "border-emerald-500/35 bg-emerald-500/10 text-emerald-200"
              : "border-rose-500/35 bg-rose-500/10 text-rose-200"
          }`}
        >
          <div className="flex items-center justify-between gap-2 font-semibold">
            <span className="inline-flex items-center gap-1.5">
              {yamlDryRunResult.valid ? (
                <CheckCircle2 className="h-3.5 w-3.5 text-emerald-400" />
              ) : (
                <AlertCircle className="h-3.5 w-3.5 text-rose-400" />
              )}
              {yamlDryRunResult.valid
                ? "Server-Side Dry-Run 预检通过（未修改集群状态）"
                : "Server-Side Dry-Run 预检未通过"}
            </span>
          </div>
          {yamlDryRunResult.error && (
            <p className="font-mono text-[11px] text-rose-200">{yamlDryRunResult.error}</p>
          )}
          {yamlDryRunResult.resources?.length > 0 && (
            <div className="space-y-1">
              {yamlDryRunResult.resources.map((item, idx) => (
                <div
                  key={`${item.kind}-${item.namespace}-${item.name}-${idx}`}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-800/80 bg-slate-950/60 px-2.5 py-1.5 font-mono text-[11px]"
                >
                  <span className="text-slate-200">
                    {item.kind} {item.namespace ? `${item.namespace}/` : ""}{item.name}
                  </span>
                  <span
                    className={item.valid ? "text-emerald-300" : "text-rose-300"}
                  >
                    {item.valid
                      ? item.action === "created"
                        ? "预计创建 (created)"
                        : "预计更新 (updated)"
                      : item.error || "校验失败"}
                  </span>
                </div>
              ))}
            </div>
          )}
          {yamlDryRunResult.warnings?.length > 0 && (
            <ul className="list-disc space-y-0.5 pl-4 text-[11px] text-amber-200">
              {yamlDryRunResult.warnings.map((w, idx) => (
                <li key={idx}>{w}</li>
              ))}
            </ul>
          )}
        </div>
      )}

      {canEdit && yamlEditing ? (
        <textarea
          value={yamlText}
          onChange={(e) => {
            setYamlText(e.target.value);
            onClearDryRun();
          }}
          spellCheck={false}
          className="min-h-[420px] flex-1 rounded-xl border border-sky-500/40 bg-[#070b14] p-4 font-mono text-[11px] leading-5 text-slate-200"
        />
      ) : (
        <pre className="min-h-[420px] flex-1 overflow-auto rounded-xl border border-slate-800 bg-[#070b14] p-4 font-mono text-[11px] leading-5 text-slate-200">
          {yamlLoading ? "正在拉取实时 YAML..." : yamlText}
        </pre>
      )}
    </div>
  );
}
