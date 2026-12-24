"use client";

import { AlertCircle, AlertTriangle, CheckCircle2, Info, X } from "lucide-react";
import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from "react";

type Tone = "success" | "error" | "warning" | "info";
const labels: Record<Tone, string> = { success: "成功", error: "失败", warning: "警告", info: "提示" };
const icons: Record<Tone, React.ComponentType<{ className?: string }>> = {
  success: CheckCircle2,
  error: AlertCircle,
  warning: AlertTriangle,
  info: Info,
};
const ToastContext = createContext<(tone: Tone, message: string) => void>(() => {});

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<{ id: number; tone: Tone; message: string }[]>([]);
  const nextId = useRef(0);
  const timers = useRef(new Map<number, ReturnType<typeof setTimeout>>());
  const dismiss = useCallback((id: number) => {
    clearTimeout(timers.current.get(id));
    timers.current.delete(id);
    setItems((previous) => previous.filter((item) => item.id !== id));
  }, []);
  const toast = useCallback(
    (tone: Tone, message: string) => {
      const id = nextId.current++;
      setItems((previous) => [...previous, { id, tone, message }]);
      timers.current.set(id, setTimeout(() => dismiss(id), tone === "error" ? 10000 : 5000));
    },
    [dismiss],
  );

  useEffect(() => {
    const activeTimers = timers.current;
    return () => activeTimers.forEach((timer) => clearTimeout(timer));
  }, []);

  return (
    <ToastContext.Provider value={toast}>
      {children}
      <div className="pointer-events-none fixed right-5 bottom-5 z-[100] grid w-96 max-w-[calc(100vw-2rem)] gap-2">
        {items.map(({ id, tone, message }) => {
          const Icon = icons[tone];
          return (
            <div
              key={id}
              className="kd-confirm pointer-events-auto flex items-start gap-2.5 rounded-xl border px-3.5 py-3 text-xs"
            >
              <Icon className={`kd-tone-${tone} mt-0.5 h-4 w-4 shrink-0`} aria-hidden="true" />
              <p role={tone === "error" ? "alert" : "status"} className="min-w-0 flex-1 leading-relaxed break-words text-slate-200">
                <strong className={`kd-tone-${tone} mr-1.5 font-semibold`}>{labels[tone]}</strong>
                {message}
              </p>
              <button
                type="button"
                aria-label="关闭提示"
                onClick={() => dismiss(id)}
                className="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded text-slate-400 transition hover:bg-slate-800 hover:text-white"
              >
                <X className="h-3.5 w-3.5" aria-hidden="true" />
              </button>
            </div>
          );
        })}
      </div>
    </ToastContext.Provider>
  );
}

export function useToast() {
  return useContext(ToastContext);
}
