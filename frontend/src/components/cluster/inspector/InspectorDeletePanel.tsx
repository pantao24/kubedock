import {
  ClusterConfigMapInfo,
  ClusterDeploymentInfo,
  ClusterIngressInfo,
  ClusterPVCInfo,
  ClusterSecretInfo,
  ClusterServiceInfo
} from "@/lib/types";
import { AlertTriangle } from "lucide-react";
import React from "react";

interface Props {
  target: { kind: "Deployment"; data: ClusterDeploymentInfo; } | { kind: "Service"; data: ClusterServiceInfo; } | { kind: "Ingress"; data: ClusterIngressInfo; } | { kind: "ConfigMap"; data: ClusterConfigMapInfo; } | { kind: "Secret"; data: ClusterSecretInfo; } | { kind: "PersistentVolumeClaim"; data: ClusterPVCInfo; };
  deleteConfirmName: string;
  setDeleteConfirmName: React.Dispatch<React.SetStateAction<string>>;
  setDeleteOpen: React.Dispatch<React.SetStateAction<boolean>>;
  deleting: boolean;
  handleConfirmDelete: () => Promise<void>;
}

export default function InspectorDeletePanel({
  target,
  deleteConfirmName,
  setDeleteConfirmName,
  setDeleteOpen,
  deleting,
  handleConfirmDelete,
}: Props) {
  return (
    <div className="border-b border-rose-500/30 bg-rose-500/10 px-5 py-3 text-xs">
    <div className="flex items-start gap-2 text-rose-200">
      <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-rose-400" />
      <div className="flex-1">
        <div className="font-semibold">高危生产操作确认：永久删除 {target.kind}</div>
        <p className="mt-0.5 text-[11px] opacity-90">
          请输入完整资源名称 <code className="rounded bg-black/30 px-1.5 py-0.5 font-mono text-white">{target.data.name}</code> 以解锁删除按钮（该操作将写入审计日志）。
        </p>
        <div className="mt-2.5 flex flex-wrap items-center gap-2">
          <input
            value={deleteConfirmName}
            onChange={(e) => setDeleteConfirmName(e.target.value)}
            placeholder={`输入 ${target.data.name} 确认`}
            className="min-w-[200px] flex-1 rounded-lg border border-rose-500/40 bg-slate-950 px-2.5 py-1.5 font-mono text-xs text-white"
          />
          <button
            type="button"
            onClick={() => setDeleteOpen(false)}
            className="rounded-lg border border-slate-700 px-3 py-1.5 text-xs text-slate-300 hover:bg-slate-800"
          >
            取消
          </button>
          <button
            type="button"
            disabled={deleting || deleteConfirmName.trim() !== target.data.name}
            onClick={handleConfirmDelete}
            className="rounded-lg bg-rose-500 px-3.5 py-1.5 text-xs font-semibold text-white hover:bg-rose-600 disabled:opacity-40"
          >
            {deleting ? "删除中..." : "确认永久删除"}
          </button>
        </div>
      </div>
    </div>
  </div>
  );
}
