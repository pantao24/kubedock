export default function ExecutionModeBadge({ mode }: { mode?: string }) {
  const [label, color] =
    mode === "mock"
      ? ["Mock 演练", "border-sky-500/25 bg-sky-500/10 text-sky-300"]
      : mode === "k8s_kaniko"
      ? ["Kaniko 构建", "border-amber-500/25 bg-amber-500/10 text-amber-300"]
      : mode === "k8s_live"
      ? ["K8s Live", "border-emerald-500/25 bg-emerald-500/10 text-emerald-300"]
      : ["历史记录", "border-slate-700 bg-slate-800/80 text-slate-300"];
  return (
    <span className={`inline-flex items-center rounded-md border px-2 py-0.5 font-mono text-[11px] font-medium ${color}`}>
      {label}
    </span>
  );
}
