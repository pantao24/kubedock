import { ClusterPVCInfo } from "@/lib/types";

interface Props {
  target: { kind: "PersistentVolumeClaim"; data: ClusterPVCInfo; };
}

export default function InspectorPersistentVolumeClaimPanel({ target }: Props) {
  return (
    <div className="space-y-4">
      <div className="grid grid-cols-2 gap-3 rounded-xl border border-slate-800 bg-slate-900/50 p-4">
        <div>
          <div className="text-[10px] text-slate-500">绑定状态</div>
          <div className="mt-1 font-medium text-emerald-400">{target.data.status}</div>
        </div>
        <div>
          <div className="text-[10px] text-slate-500">存储容量</div>
          <div className="mt-1 font-mono text-sm font-semibold text-white">
            {target.data.capacity || "—"}
          </div>
        </div>
        <div>
          <div className="text-[10px] text-slate-500">StorageClass</div>
          <div className="mt-1 font-mono text-slate-200">{target.data.storage_class || "default"}</div>
        </div>
        <div>
          <div className="text-[10px] text-slate-500">绑定 PV 名称</div>
          <div className="mt-1 truncate font-mono text-slate-200">{target.data.volume_name || "待分配"}</div>
        </div>
        <div className="col-span-2">
          <div className="text-[10px] text-slate-500">访问模式 (Access Modes)</div>
          <div className="mt-1 flex flex-wrap gap-1.5">
            {target.data.access_modes.map((m) => (
              <span
                key={m}
                className="rounded border border-slate-800 bg-slate-950 px-2 py-0.5 font-mono text-[11px] text-sky-300"
              >
                {m}
              </span>
            ))}
          </div>
        </div>
      </div>
    </div>
  );
}
