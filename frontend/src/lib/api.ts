import { API_BASE, ReleaseRecord } from "./types";

// Support both the same-origin proxy and explicitly configured API origins.
export async function apiFetch(url: string, options: RequestInit = {}) {
  const response = await fetch(url, { ...options, credentials: "include" });
  if (response.status === 401 && typeof window !== "undefined") {
    window.dispatchEvent(new Event("kubedock:unauthorized"));
  }
  return response;
}

export async function rollbackRelease(id: number, headers: Record<string, string>): Promise<ReleaseRecord> {
  const response = await apiFetch(`${API_BASE}/releases/${id}/rollback`, { method: "POST", headers });
  const data = await response.json().catch(() => null);
  if (!response.ok || !data?.id) {
    throw new Error(data?.error || `未能确认回滚结果（HTTP ${response.status}），请刷新发布记录。`);
  }
  return data;
}
