export const STATUS_BADGE: Record<string, { label: string; cls: string }> = {
  active: { label: "在职", cls: "bg-emerald-500/15 text-emerald-300 border-emerald-500/30" },
  departed: { label: "已离职", cls: "bg-rose-500/15 text-rose-300 border-rose-500/30" },
  transferred: { label: "已转组", cls: "bg-amber-500/15 text-amber-300 border-amber-500/30" },
};
