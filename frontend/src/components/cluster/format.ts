export function formatAge(iso?: string): string {
  if (!iso) return "—";
  const ts = new Date(iso).getTime();
  if (Number.isNaN(ts) || ts <= 0) return "—";
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (diffSec < 60) return `${diffSec}s`;
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h`;
  return `${Math.floor(diffSec / 86400)}d`;
}

export function formatCores(millis: number): string {
  if (!millis) return "0m";
  if (millis < 1000) return `${millis}m`;
  return `${(millis / 1000).toFixed(2).replace(/\.?0+$/, "")} Core`;
}

export function formatBytes(bytes: number): string {
  if (!bytes) return "0 Mi";
  const gi = bytes / (1024 * 1024 * 1024);
  if (gi >= 1) return `${gi.toFixed(2).replace(/\.?0+$/, "")} Gi`;
  const mi = bytes / (1024 * 1024);
  return `${Math.round(mi)} Mi`;
}

export function pct(used: number, total: number): number {
  if (!total || total <= 0) return 0;
  return Math.min(100, Math.round((used / total) * 100));
}

export function formatPodUsage(pod: { cpu_usage_millis?: number; memory_usage_bytes?: number }) {
  const cpu = pod.cpu_usage_millis ?? 0;
  const memory = pod.memory_usage_bytes ?? 0;
  return cpu || memory ? `${cpu}m / ${Math.round(memory / 1048576)}Mi` : "-";
}
