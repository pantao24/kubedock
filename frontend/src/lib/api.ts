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

// RBAC endpoints use JSON for success and errors, except for 204 deletions.
export async function rbacRequest<T>(path: string, method = "GET", body?: unknown): Promise<T> {
  const response = await apiFetch(`${API_BASE}/${path}`, {
    method,
    cache: "no-store",
    ...(body !== undefined && {
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  }).catch(() => {
    throw new Error("无法连接权限服务，请检查网络并刷新后重试。");
  });
  if (response.status === 204) return undefined as T;
  if (!response.ok) {
    const data = await response.json().catch(() => null);
    throw new Error(data?.error || `权限请求失败（HTTP ${response.status}）`);
  }
  return response.json().catch(() => {
    throw new Error("无法确认操作结果，请刷新后核对。");
  });
}
