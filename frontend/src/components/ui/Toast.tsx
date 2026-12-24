"use client";

import { useEffect, useState } from "react";

export function useToast() {
  const [message, setMessage] = useState<{ text: string; error: boolean }>();
  useEffect(() => {
    if (!message) return;
    const timer = setTimeout(() => setMessage(undefined), 5000);
    return () => clearTimeout(timer);
  }, [message]);
  return {
    notify: (text: string, kind?: "error") => setMessage({ text, error: kind === "error" }),
    toast: message && (
      <p className={`rounded-lg border border-slate-700 px-3 py-2 text-xs ${message.error ? "text-rose-400" : "text-emerald-400"}`}
        role={message.error ? "alert" : "status"}>{message.text}</p>
    ),
  };
}
