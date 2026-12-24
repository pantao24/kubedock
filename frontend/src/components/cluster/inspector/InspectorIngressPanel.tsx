import { ClusterIngressInfo } from "@/lib/types";

interface Props {
  target: { kind: "Ingress"; data: ClusterIngressInfo; };
}

export default function InspectorIngressPanel({ target }: Props) {
  return (
    <div className="space-y-4">
      <div className="grid grid-cols-2 gap-3 rounded-xl border border-slate-800 bg-slate-900/50 p-4">
        <div>
          <div className="text-[10px] text-slate-500">Ingress Class</div>
          <div className="mt-1 font-mono text-white">{target.data.class_name || "default"}</div>
        </div>
        <div>
          <div className="text-[10px] text-slate-500">HTTPS / TLS 加密</div>
          <div className="mt-1 font-medium text-emerald-400">
            {target.data.tls ? "已开启 TLS 证书" : "仅 HTTP 访问"}
          </div>
        </div>
      </div>

      <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4">
        <div className="mb-2 font-semibold text-white">域名与转发规则</div>
        <div className="space-y-2">
          {(target.data.paths.length ? target.data.paths : target.data.hosts).map((rule, idx) => (
            <div
              key={idx}
              className="rounded-lg border border-slate-800 bg-slate-950 px-3 py-2 font-mono text-[11px] text-sky-300"
            >
              {rule}
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}
