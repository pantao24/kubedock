import { formatAge } from "../format";
import { ClusterDeploymentInfo } from "@/lib/types";

interface Props {
  onEditConfig?: () => void;
  target: { kind: "Deployment"; data: ClusterDeploymentInfo; };
}

export default function InspectorDeploymentPanel({ target, onEditConfig }: Props) {
  return (
    <div className="space-y-4">
      {onEditConfig && <button type="button" onClick={onEditConfig} className="rounded-lg border border-slate-700 px-3 py-2 text-sky-300">
        编辑容器配额与环境变量
      </button>}
      <div className="grid grid-cols-2 gap-3 rounded-xl border border-slate-800 bg-slate-900/50 p-4">
        <div>
          <div className="text-[10px] text-slate-500">副本健康</div>
          <div className="mt-1 font-mono text-sm font-semibold text-white">
            {target.data.ready_replicas} / {target.data.desired_replicas} Ready
          </div>
        </div>
        <div>
          <div className="text-[10px] text-slate-500">更新策略</div>
          <div className="mt-1 font-mono text-slate-200">{target.data.strategy}</div>
        </div>
        <div>
          <div className="text-[10px] text-slate-500">托管来源</div>
          <div className="mt-1 text-slate-200">
            {target.data.managed_by_kubedock ? "KubeDock 平台纳管" : "集群原生工作负载"}
          </div>
        </div>
        <div>
          <div className="text-[10px] text-slate-500">运行时长</div>
          <div className="mt-1 font-mono text-slate-200">{formatAge(target.data.created_at)}</div>
        </div>
      </div>

      <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4">
        <div className="mb-2 font-semibold text-white">容器镜像</div>
        <div className="space-y-1.5">
          {target.data.images.map((img, i) => (
            <div
              key={i}
              className="break-all rounded-lg border border-slate-800 bg-slate-950 px-3 py-2 font-mono text-[11px] text-sky-300"
            >
              {img}
            </div>
          ))}
        </div>
      </div>

      {target.data.labels && Object.keys(target.data.labels).length > 0 && (
        <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4">
          <div className="mb-2 font-semibold text-white">Labels</div>
          <div className="flex flex-wrap gap-1.5">
            {Object.entries(target.data.labels).map(([k, v]) => (
              <span
                key={k}
                className="rounded border border-slate-800 bg-slate-950 px-2 py-0.5 font-mono text-[10px] text-slate-300"
              >
                {k}={v}
              </span>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
