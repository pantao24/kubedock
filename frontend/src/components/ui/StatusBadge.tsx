import { STATUS_BADGE } from "./statusBadgeMeta";

const statuses = {
  succeeded: ["成功", "success"],
  running: ["进行中", "info"],
  waiting_promote: ["灰度观察中", "warning"],
  paused: ["已暂停", "warning"],
  waiting_approval: ["等待审批", "warning"],
  failed: ["失败", "error"],
  aborted: ["已中止", "error"],
  canceled: ["已取消", "error"],
  rejected: ["已拒绝", "error"],
  skipped: ["已跳过", "neutral"],
  queued: ["排队中", "info"],
  pending: ["待处理", "info"],
  rolled_back: ["已回滚", "warning"],
} as const;

export function getStatus(status: string) {
  return statuses[status as keyof typeof statuses] ?? [status || "未知", "neutral"];
}

export default function StatusBadge({ status, weight }: { status: string; weight?: number }) {
  const memberBadge = Object.hasOwn(STATUS_BADGE, status) ? STATUS_BADGE[status] : undefined;
  if (memberBadge) return <span className={`rounded-md border px-1.5 py-0.5 text-[10px] font-medium ${memberBadge.cls}`}>{memberBadge.label}</span>;
  const [label, tone] = getStatus(status);
  return <span className={`kd-tone-${tone} kd-tinted rounded-full px-2.5 py-0.5 text-xs font-medium`}>{label}{status === "waiting_promote" && weight !== undefined && `（${weight}%）`}</span>;
}
