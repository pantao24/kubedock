import { STATUS_BADGE } from "./statusBadgeMeta";

const statuses = {
  succeeded: ["成功", "success"],
  running: ["进行中", "info"],
  waiting_promote: ["灰度观察中", "warning"],
  deploying_preview: ["部署预览版中", "info"],
  waiting_cutover: ["待切流验证", "warning"],
  cutover_done: ["观察期（已切流）", "info"],
  cleaned_up: ["已收尾完成", "success"],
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
  approved: ["已通过", "success"],
  blocked_freeze: ["封网挂起", "warning"],
  blocked_by_freeze: ["封网挂起", "warning"],
  withdrawn: ["已撤回", "neutral"],
} as const;

export function getStatus(status: string) {
  return statuses[status as keyof typeof statuses] ?? [status || "未知", "neutral"];
}

export default function StatusBadge({ status, weight }: { status: string; weight?: number }) {
  const memberBadge = Object.hasOwn(STATUS_BADGE, status) ? STATUS_BADGE[status] : undefined;
  if (memberBadge) {
    return (
      <span className={`inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[11px] font-medium ${memberBadge.cls}`}>
        <span className="h-1.5 w-1.5 rounded-full bg-current" aria-hidden="true" />
        {memberBadge.label}
      </span>
    );
  }
  const [label, tone] = getStatus(status);
  const pulse =
    status === "running" ||
    status === "waiting_promote" ||
    status === "deploying_preview" ||
    status === "waiting_cutover";
  return (
    <span className={`kd-tone-${tone} kd-tinted inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-[11px] font-medium whitespace-nowrap`}>
      <span className={`h-1.5 w-1.5 shrink-0 rounded-full bg-current ${pulse ? "animate-pulse" : ""}`} aria-hidden="true" />
      <span>
        {label}
        {status === "waiting_promote" && weight !== undefined && (
          <span className="font-mono"> · {weight}%</span>
        )}
      </span>
    </span>
  );
}
