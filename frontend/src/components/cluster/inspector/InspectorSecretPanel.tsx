import { formatAge } from "../format";
import { ClusterSecretInfo } from "@/lib/types";
import {
  Lock,
  Save
} from "lucide-react";
import React from "react";

interface Props {
  canRotate: boolean;
  target: { kind: "Secret"; data: ClusterSecretInfo; };
  secSaving: boolean;
  handlePatchSecret: (setData: Record<string, string>, deleteKeys: string[]) => Promise<void>;
  secNewKey: string;
  setSecNewKey: React.Dispatch<React.SetStateAction<string>>;
  secNewVal: string;
  setSecNewVal: React.Dispatch<React.SetStateAction<string>>;
}

export default function InspectorSecretPanel({
  canRotate,
  target,
  secSaving,
  handlePatchSecret,
  secNewKey,
  setSecNewKey,
  secNewVal,
  setSecNewVal,
}: Props) {
  return (
    <div className="space-y-4">
      <div className="flex items-start gap-2.5 rounded-xl border border-emerald-500/30 bg-emerald-500/10 p-3.5 text-emerald-200">
        <Lock className="mt-0.5 h-4 w-4 shrink-0 text-emerald-400" aria-hidden="true" />
        <div>
          <div className="font-semibold">安全脱敏保护已生效</div>
          <p className="mt-0.5 text-[11px] opacity-85">
            KubeDock 仅显示 Secret 的键名。{canRotate && "可按键更新密钥，未修改的键保持原样。"}
          </p>
        </div>
      </div>

      <div className="grid grid-cols-2 gap-3 rounded-xl border border-slate-800 bg-slate-900/50 p-4">
        <div>
          <div className="text-[10px] text-slate-500">Secret 类型</div>
          <div className="mt-1 font-mono text-white">{target.data.type}</div>
        </div>
        <div>
          <div className="text-[10px] text-slate-500">键数量 / 时长</div>
          <div className="mt-1 font-mono text-white">
            {target.data.key_count} Keys · {formatAge(target.data.created_at)}
          </div>
        </div>
      </div>

      <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4">
        <div className="mb-2 font-semibold text-white">现有脱敏 Key 列表</div>
        <div className="space-y-1.5">
          {target.data.data_keys.length === 0 ? (
            <div className="text-slate-500">(无键值)</div>
          ) : (
            target.data.data_keys.map((k) => (
              <div
                key={k}
                className="flex items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-950 px-3 py-2 font-mono text-[11px]"
              >
                <span className="text-slate-200">{k}</span>
                <div className="flex items-center gap-2">
                  <span className="text-slate-500">••••••••••••</span>
                  {canRotate && (
                    <button
                      type="button"
                      disabled={secSaving}
                      onClick={() => {
                        if (window.confirm(`确认从 Secret「${target.data.name}」中移除键「${k}」吗？`)) {
                          void handlePatchSecret({}, [k]);
                        }
                      }}
                      className="rounded px-1.5 py-0.5 text-[10px] text-rose-400 hover:bg-rose-500/15"
                    >
                      移除
                    </button>
                  )}
                </div>
              </div>
            ))
          )}
        </div>
      </div>

      {canRotate && (
        <div className="space-y-2.5 rounded-xl border border-slate-800 bg-slate-900/50 p-4">
          <div className="font-semibold text-white">新增或轮换单个 Key（直接输入明文）</div>
          <div className="grid gap-2 sm:grid-cols-2">
            <input
              value={secNewKey}
              onChange={(e) => setSecNewKey(e.target.value)}
              placeholder="Key 名称（同名则覆盖更新）"
              className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 font-mono text-xs text-white"
            />
            <input
              type="password"
              value={secNewVal}
              onChange={(e) => setSecNewVal(e.target.value)}
              placeholder="新的 Secret 值"
              className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 font-mono text-xs text-white"
            />
          </div>
          <button
            type="button"
            disabled={secSaving || !secNewKey.trim() || !secNewVal}
            onClick={() => void handlePatchSecret({ [secNewKey.trim()]: secNewVal }, [])}
            className="inline-flex items-center gap-1 rounded-lg bg-emerald-500 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-emerald-400 disabled:opacity-50"
          >
            <Save className="h-3.5 w-3.5" />
            {secSaving ? "写入中..." : "安全写入 / 更新该密钥"}
          </button>
        </div>
      )}
    </div>
  );
}
