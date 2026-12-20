export default function ExecutionModeBadge({ mode }: { mode?: string }) {
  const [label, color] =
    mode === "mock" ? ["Mock 演练", "bg-sky-500/15 text-sky-300"] :
    mode === "k8s_kaniko" ? ["真实 Kaniko", "bg-amber-500/15 text-amber-300"] :
    mode === "k8s_live" ? ["真实 K8s", "bg-emerald-500/15 text-emerald-300"] :
    ["历史记录 · 模式未知", "bg-slate-800 text-slate-300"];
  return <span className={`inline-flex rounded px-2 py-0.5 text-xs font-medium ${color}`}>{label}</span>;
}
