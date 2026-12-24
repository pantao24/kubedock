"use client";

import { AlertCircle, X } from "lucide-react";
import { useCallback, useEffect, useId, useRef, useState, type ReactNode } from "react";
import { apiFetch } from "@/lib/api";
import { API_BASE } from "@/lib/types";
import { useGovernance } from "./UserContext";
import { fieldClass, primaryClass, secondaryClass } from "./RbacDialog";

export const panel = "kd-surface rounded-xl p-5";
export { fieldClass, primaryClass, secondaryClass };

export class RequestError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
  }
}

export async function request<T>(path: string, headers: Record<string, string>, method = "GET", body?: unknown): Promise<T> {
  const response = await apiFetch(API_BASE + "/" + path, {
    method,
    cache: "no-store",
    headers: { ...headers, ...(body !== undefined ? { "Content-Type": "application/json" } : {}) },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (response.status === 204) return undefined as T;
  const data = await response.json().catch(() => null);
  if (!response.ok) throw new RequestError(data?.error || `请求失败（HTTP ${response.status}）`, response.status);
  if (!data) throw new Error("服务返回了无法识别的响应。");
  return data;
}

export function useWorkspaceRequest() {
  const { actorHeaders, currentUser } = useGovernance();
  const headers = useRef(actorHeaders);
  headers.current = actorHeaders;
  return useCallback(
    <T,>(path: string, method?: string, body?: unknown) => request<T>(path, headers.current(), method, body),
    [currentUser?.username],
  );
}

export function useWorkspaceData<T>(path: string, fallback?: string) {
  const send = useWorkspaceRequest();
  const [result, setResult] = useState<{ data?: T; error?: string; missing?: boolean; legacy?: boolean }>({});
  const [revision, setRevision] = useState(0);
  const reload = () => setRevision((previous) => previous + 1);
  useEffect(() => {
    let active = true;
    setResult({});
    const load = async () => {
      try {
        return { data: await send<T>(path) };
      } catch (error) {
        if (error instanceof RequestError && [404, 405, 501].includes(error.status)) {
          return fallback ? { data: await send<T>(fallback), legacy: true } : { missing: true };
        }
        throw error;
      }
    };
    load()
      .then((value) => {
        if (active) setResult(value);
      })
      .catch((error) => {
        if (active) setResult({ error: String(error.message || error) });
      });
    return () => {
      active = false;
    };
  }, [send, path, fallback, revision]);
  return { ...result, reload };
}

export function Heading({ title, subtitle, children }: { title: string; subtitle?: string; children?: ReactNode }) {
  return (
    <header className="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 className="text-xl font-semibold tracking-tight text-white">{title}</h1>
        {subtitle && <p className="mt-1 text-xs text-slate-400">{subtitle}</p>}
      </div>
      {children}
    </header>
  );
}

export function LoadState({ error, missing, loaded }: { error?: string; missing?: boolean; loaded?: boolean }) {
  if (loaded && !error) return null;
  if (error) {
    return (
      <div
        role="alert"
        className="flex items-center gap-2 rounded-xl border border-rose-500/30 bg-rose-500/10 px-4 py-3 text-xs text-rose-300"
      >
        <AlertCircle className="h-4 w-4 shrink-0" aria-hidden="true" />
        <span>{error}</span>
      </div>
    );
  }
  if (missing) {
    return (
      <p role="status" className="rounded-xl border border-slate-800 bg-[#0f1629] px-4 py-3 text-xs text-slate-400">
        当前服务版本尚未提供此功能。
      </p>
    );
  }
  return (
    <div role="status" aria-label="正在加载" className="kd-surface animate-pulse space-y-3 rounded-xl p-5">
      <div className="kd-skeleton h-4 w-40" />
      <div className="kd-skeleton h-3 w-full" />
      <div className="kd-skeleton h-3 w-3/4" />
    </div>
  );
}

export function Select({
  label,
  value,
  onChange,
  options,
  required,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  options: [string, string][];
  required?: boolean;
}) {
  return (
    <label className="block text-xs font-medium text-slate-400">
      {label}
      <select className={fieldClass} value={value} onChange={(e) => onChange(e.target.value)} required={required}>
        {options.map(([key, text]) => (
          <option key={key} value={key}>
            {text}
          </option>
        ))}
      </select>
    </label>
  );
}

export function Drawer({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  useEffect(() => {
    const dialog = ref.current;
    dialog?.showModal();
    return () => dialog?.close();
  }, []);
  return (
    <dialog
      ref={ref}
      aria-labelledby={titleId}
      onCancel={onClose}
      className="fixed inset-y-0 right-0 left-auto m-0 h-dvh max-h-dvh w-full max-w-xl border-l border-slate-700/80 bg-[#0d1425] p-0 text-slate-200 shadow-2xl backdrop:bg-[var(--kd-modal-backdrop)] backdrop:backdrop-blur-xs"
    >
      <div className="flex h-full flex-col">
        <header className="flex shrink-0 items-center justify-between gap-3 border-b border-slate-800 px-5 py-4">
          <h2 id={titleId} className="text-[15px] font-semibold tracking-tight text-white">
            {title}
          </h2>
          <button
            type="button"
            aria-label="关闭抽屉"
            onClick={onClose}
            className="inline-flex h-7 w-7 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-800 hover:text-white"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </button>
        </header>
        <div className="min-h-0 flex-1 space-y-4 overflow-y-auto p-5">{children}</div>
      </div>
    </dialog>
  );
}
