const statuses = {
  succeeded: ["成功", "success"],
  running: ["进行中", "info"],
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

export default function StatusBadge({ status }: { status: string }) {
  const [label, tone] = getStatus(status);
  return <span className={`kd-tone-${tone} kd-tinted rounded-full px-2.5 py-0.5 text-xs font-medium`}>{label}</span>;
}
