import { STATUS_BADGE } from "./statusBadgeMeta";

export default function StatusBadge({ status }: { status: string }) {
  const badge = STATUS_BADGE[status] || STATUS_BADGE.active;
  return (
    <span className={`rounded-md border px-1.5 py-0.5 text-[10px] font-medium ${badge.cls}`}>
      {badge.label}
    </span>
  );
}
