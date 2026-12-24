import { formatAge } from "../format";
import { ClusterConfigMapInfo } from "@/lib/types";
import {
  Check,
  Copy,
  Edit3,
  Plus,
  Save,
  Trash2
} from "lucide-react";
import React from "react";

interface Props {
  cmEditing: boolean;
  cmRows: { key: string; value: string; }[];
  target: { kind: "ConfigMap"; data: ClusterConfigMapInfo; };
  canEditConfig: boolean;
  setCmRows: React.Dispatch<React.SetStateAction<{ key: string; value: string; }[]>>;
  setCmEditing: React.Dispatch<React.SetStateAction<boolean>>;
  cmSaving: boolean;
  handleSaveConfigMap: () => Promise<void>;
  handleCopy: (key: string, txt: string) => void;
  copiedKey: string | null;
}

export default function InspectorConfigMapPanel({
  cmEditing,
  cmRows,
  target,
  canEditConfig,
  setCmRows,
  setCmEditing,
  cmSaving,
  handleSaveConfigMap,
  handleCopy,
  copiedKey,
}: Props) {
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-slate-400">
          共 {cmEditing ? cmRows.length : target.data.data_keys.length} 项配置键值 · 创建于 {formatAge(target.data.created_at)} 前
        </span>
        {canEditConfig && (
          <div className="flex items-center gap-1.5">
            {cmEditing ? (
              <>
                <button
                  type="button"
                  onClick={() => setCmRows((prev) => [...prev, { key: "", value: "" }])}
                  className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1 text-[11px] text-sky-300 hover:bg-slate-800"
                >
                  <Plus className="h-3 w-3" />
                  加一项
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setCmEditing(false);
                    setCmRows(
                      target.data.data_keys.map((k) => ({
                        key: k,
                        value: target.data.data?.[k] ?? "",
                      }))
                    );
                  }}
                  className="rounded-lg border border-slate-700 px-2.5 py-1 text-[11px] text-slate-300 hover:bg-slate-800"
                >
                  取消
                </button>
                <button
                  type="button"
                  disabled={cmSaving}
                  onClick={handleSaveConfigMap}
                  className="inline-flex items-center gap-1 rounded-lg bg-sky-500 px-3 py-1 text-[11px] font-medium text-white hover:bg-sky-400 disabled:opacity-50"
                >
                  <Save className="h-3 w-3" />
                  {cmSaving ? "保存中..." : "保存更改"}
                </button>
              </>
            ) : (
              <button
                type="button"
                onClick={() => {
                  const keys = target.data.data_keys.length
                    ? target.data.data_keys
                    : Object.keys(target.data.data || {});
                  setCmRows(
                    keys.length > 0
                      ? keys.map((k) => ({ key: k, value: target.data.data?.[k] ?? "" }))
                      : [{ key: "", value: "" }]
                  );
                  setCmEditing(true);
                }}
                className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1 text-[11px] text-sky-300 hover:border-sky-500/50"
              >
                <Edit3 className="h-3 w-3" />
                在线编辑键值
              </button>
            )}
          </div>
        )}
      </div>

      {canEditConfig && cmEditing ? (
        <div className="space-y-2.5">
          {cmRows.map((row, idx) => {
            const lineCount = row.value ? row.value.split("\n").length : 1;
            const rows = Math.min(12, Math.max(3, lineCount + 1));
            return (
              <div key={idx} className="space-y-1.5 rounded-xl border border-slate-800 bg-slate-900/60 p-3">
                <div className="flex items-center gap-2">
                  <span className="shrink-0 text-[10px] font-medium text-slate-400">Key</span>
                  <input
                    value={row.key}
                    onChange={(e) =>
                      setCmRows((prev) => prev.map((r, i) => (i === idx ? { ...r, key: e.target.value } : r)))
                    }
                    placeholder="配置项键名（例如 application.yaml）"
                    className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 font-mono text-xs text-sky-300"
                  />
                  <button aria-label="删除该配置项"
                    type="button"
                    onClick={() => setCmRows((prev) => prev.filter((_, i) => i !== idx))}
                    className="rounded p-1.5 text-slate-500 hover:bg-slate-800 hover:text-rose-400"
                    title="删除该配置项"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
                <div className="text-[10px] font-medium text-slate-400">配置值（Value）</div>
                <textarea
                  rows={rows}
                  value={row.value}
                  onChange={(e) =>
                    setCmRows((prev) => prev.map((r, i) => (i === idx ? { ...r, value: e.target.value } : r)))
                  }
                  placeholder="输入配置内容..."
                  spellCheck={false}
                  className="w-full rounded-lg border border-slate-700 bg-[#070b14] p-2.5 font-mono text-[11px] leading-5 text-slate-200"
                />
              </div>
            );
          })}
        </div>
      ) : target.data.data_keys.length === 0 ? (
        <div className="rounded-xl border border-dashed border-slate-800 py-8 text-center text-slate-500">
          空 ConfigMap，暂无数据项
        </div>
      ) : (
        target.data.data_keys.map((k) => {
          const val = target.data.data?.[k] ?? "";
          return (
            <div key={k} className="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/50">
              <div className="flex items-center justify-between border-b border-slate-800 px-3.5 py-2">
                <span className="font-mono font-semibold text-sky-300">{k}</span>
                <button
                  type="button"
                  onClick={() => handleCopy(k, val)}
                  className="inline-flex items-center gap-1 rounded border border-slate-700 px-2 py-0.5 text-[10px] text-slate-300 hover:bg-slate-800"
                >
                  {copiedKey === k ? (
                    <>
                      <Check className="h-3 w-3 text-emerald-400" />
                      已复制
                    </>
                  ) : (
                    <>
                      <Copy className="h-3 w-3" />
                      复制值
                    </>
                  )}
                </button>
              </div>
              <pre className="max-h-60 overflow-auto whitespace-pre-wrap break-all bg-[#070b14] p-3 font-mono text-[11px] leading-5 text-slate-200">
                {val || "(空字符串)"}
              </pre>
            </div>
          );
        })
      )}
    </div>
  );
}
