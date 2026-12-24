import { ClusterServiceInfo } from "@/lib/types";

interface Props {
  target: { kind: "Service"; data: ClusterServiceInfo; };
}

export default function InspectorServicePanel({ target }: Props) {
  return (
    <div className="space-y-4">
      <div className="grid grid-cols-2 gap-3 rounded-xl border border-slate-800 bg-slate-900/50 p-4">
        <div>
          <div className="text-[10px] text-slate-500">服务类型</div>
          <div className="mt-1 font-mono font-semibold text-white">{target.data.type}</div>
        </div>
        <div>
          <div className="text-[10px] text-slate-500">Cluster IP</div>
          <div className="mt-1 font-mono text-white">{target.data.cluster_ip || "None (Headless)"}</div>
        </div>
        <div className="col-span-2">
          <div className="text-[10px] text-slate-500">端口映射</div>
          <div className="mt-1 flex flex-wrap gap-1.5">
            {target.data.ports.length === 0 ? (
              <span className="text-slate-500">—</span>
            ) : (
              target.data.ports.map((port, idx) => (
                <span
                  key={idx}
                  className="rounded border border-slate-800 bg-slate-950 px-2 py-0.5 font-mono text-[11px] text-sky-300"
                >
                  {port}
                </span>
              ))
            )}
          </div>
        </div>
      </div>

      <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4">
        <div className="mb-2 font-semibold text-white">流量选择器 (Selector)</div>
        {target.data.selector && Object.keys(target.data.selector).length > 0 ? (
          <div className="flex flex-wrap gap-1.5">
            {Object.entries(target.data.selector).map(([k, v]) => (
              <span
                key={k}
                className="rounded border border-slate-800 bg-slate-950 px-2 py-0.5 font-mono text-[10px] text-slate-300"
              >
                {k}={v}
              </span>
            ))}
          </div>
        ) : (
          <div className="text-slate-500">未配置 Selector（外部或手动 Endpoints）</div>
        )}
      </div>
    </div>
  );
}
