import { API_BASE, ReleaseRecord, type ChangeRequest, type ProductionChangeInput } from "./types";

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

export async function responseError(response: Response, message: string): Promise<Error> {
  const body = await response.json().catch(() => null);
  return new Error(typeof body?.error === "string" && body.error
    ? body.error
    : `${message}（HTTP ${response.status}${response.statusText ? ` ${response.statusText}` : ""}）`);
}

export async function getRollbackImageDiff(release: ReleaseRecord) {
  const response = await apiFetch(`${API_BASE}/apps/${encodeURIComponent(release.app_code)}`, { cache: "no-store" });
  if (!response.ok) throw await responseError(response, "无法读取当前环境镜像");
  const app: import("./types").AppSummary = await response.json();
  const environment = app.environments.find((item) => item.code === release.environment);
  if (!environment || !release.image) throw new Error("无法核对回滚环境或目标镜像，请刷新发布记录。");
  return { current: environment.current_image || "暂无已部署镜像", target: release.image };
}

type CanaryPromotion = { target_weight?: number; full?: boolean };

async function updateCanary(
  id: number,
  action: "promote" | "abort",
  body: CanaryPromotion | { reason: string },
  headers: Record<string, string>,
): Promise<ReleaseRecord> {
  const response = await apiFetch(`${API_BASE}/releases/${id}/canary/${action}`, {
    method: "POST",
    headers: { ...headers, "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (!response.ok) throw await responseError(response, "灰度操作失败");
  return response.json();
}

export function promoteCanary(id: number, body: CanaryPromotion, headers: Record<string, string>) {
  return updateCanary(id, "promote", body, headers);
}

export function abortCanary(id: number, reason: string, headers: Record<string, string>) {
  return updateCanary(id, "abort", { reason }, headers);
}

export function requiresApproval(response: Response, body: { approval_required?: boolean; code?: string; kind?: string }, kind: ProductionChangeInput["kind"]) {
  return response.status === 403 && (body.approval_required === true || body.code === "approval_required") && (!body.kind || body.kind === kind);
}

export async function createProductionChange(input: ProductionChangeInput & { reason: string }) {
  const result = await rbacRequest<ChangeRequest>("change-requests", "POST", input);
  if (!result?.id) throw new Error("无法确认工单已创建，请在审批台核对。");
  return result;
}
