"use client";

import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from "react";

type Tone = "success" | "error" | "warning" | "info";
const labels: Record<Tone, string> = { success: "成功", error: "失败", warning: "警告", info: "提示" };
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
  const toast = useCallback((tone: Tone, message: string) => {
    const id = nextId.current++;
    setItems((previous) => [...previous, { id, tone, message }]);
    timers.current.set(id, setTimeout(() => dismiss(id), tone === "error" ? 10000 : 5000));
  }, [dismiss]);

  useEffect(() => {
    const activeTimers = timers.current;
    return () => activeTimers.forEach((timer) => clearTimeout(timer));
  }, []);

  return (
    <ToastContext.Provider value={toast}>
      {children}
      <div className="pointer-events-none fixed right-4 bottom-4 z-[100] grid w-96 max-w-[calc(100vw-2rem)] gap-2">
        {items.map(({ id, tone, message }) => (
          <div key={id} className="kd-confirm pointer-events-auto flex items-start gap-3 rounded-xl border p-3 text-sm shadow-xl">
            <p role={tone === "error" ? "alert" : "status"} className="min-w-0 flex-1 break-words">
              <strong className={`kd-tone-${tone}`}>{labels[tone]} </strong>{message}
            </p>
            <button type="button" aria-label="关闭提示" onClick={() => dismiss(id)}>×</button>
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  );
}

export function useToast() {
  return useContext(ToastContext);
}
