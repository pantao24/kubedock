import {
  ClusterConfigMapInfo,
  ClusterDeploymentInfo,
  ClusterIngressInfo,
  ClusterPVCInfo,
  ClusterPodInfo,
  ClusterServiceInfo
} from "@/lib/types";
import {
  Check,
  Copy,
  Edit3,
  Save
} from "lucide-react";
import React from "react";

interface Props {
  yamlEditing: boolean;
  canApply: boolean;
  target: { kind: "Deployment"; data: ClusterDeploymentInfo; } | { kind: "Pod"; data: ClusterPodInfo; } | { kind: "Service"; data: ClusterServiceInfo; } | { kind: "Ingress"; data: ClusterIngressInfo; } | { kind: "ConfigMap"; data: ClusterConfigMapInfo; } | { kind: "PersistentVolumeClaim"; data: ClusterPVCInfo; };
  setYamlEditing: React.Dispatch<React.SetStateAction<boolean>>;
  loadYAML: () => Promise<void>;
  yamlSaving: boolean;
  handleSaveYAML: () => Promise<void>;
  handleCopy: (key: string, txt: string) => void;
  yamlText: string;
  copiedKey: string | null;
  setYamlText: React.Dispatch<React.SetStateAction<string>>;
  yamlLoading: boolean;
}

export default function InspectorYamlPanel({
  yamlEditing,
  canApply,
  target,
  setYamlEditing,
  loadYAML,
  yamlSaving,
  handleSaveYAML,
  handleCopy,
  yamlText,
  copiedKey,
  setYamlText,
  yamlLoading,
}: Props) {
  return (
    <div className="flex h-full flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-slate-400">
          {yamlEditing
            ? "编辑模式：修改后点击「保存并 Apply」立即生效"
            : "已自动剔除 managedFields 冗余元数据"}
        </span>
        <div className="flex items-center gap-1.5">
          {canApply && target.kind !== "Pod" && (
            yamlEditing ? (
              <>
                <button
                  type="button"
                  onClick={() => {
                    setYamlEditing(false);
                    void loadYAML();
                  }}
                  className="rounded-lg border border-slate-700 px-2.5 py-1 text-[11px] text-slate-300 hover:bg-slate-800"
                >
                  取消
                </button>
                <button
                  type="button"
                  disabled={yamlSaving}
                  onClick={handleSaveYAML}
                  className="inline-flex items-center gap-1 rounded-lg bg-sky-500 px-3 py-1 text-[11px] font-medium text-white hover:bg-sky-400 disabled:opacity-50"
                >
                  <Save className="h-3.5 w-3.5" />
                  {yamlSaving ? "Apply 中..." : "保存并 Apply"}
                </button>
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

      {canApply && yamlEditing ? (
        <textarea
          value={yamlText}
          onChange={(e) => setYamlText(e.target.value)}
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
