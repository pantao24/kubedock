"use client";

import Modal from "@/components/ui/Modal";
import { AlertCircle } from "lucide-react";
import type { ReactNode } from "react";

export const fieldClass =
  "mt-1.5 block min-h-9 w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white placeholder:text-slate-500 outline-none transition focus:border-sky-500 focus:ring-2 focus:ring-sky-500/20 disabled:opacity-60";
export const primaryClass =
  "inline-flex h-8 items-center justify-center gap-1.5 rounded-lg bg-sky-500 px-3.5 text-xs font-medium text-white transition active:scale-[0.985] hover:bg-sky-400 disabled:cursor-not-allowed disabled:opacity-50";
export const secondaryClass =
  "inline-flex h-8 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900/60 px-3 text-xs font-medium text-slate-300 transition active:scale-[0.985] hover:border-slate-600 hover:bg-slate-800 hover:text-white disabled:opacity-50";

interface Props {
  title: string;
  wide?: boolean;
  busy: boolean;
  error: string;
  submit?: string;
  onSubmit: () => void;
  onClose: () => void;
  children: ReactNode;
}

export function RbacDialog({ title, wide, busy, error, submit, onSubmit, onClose, children }: Props) {
  return (
    <Modal title={title} size={wide ? "2xl" : "lg"} busy={busy} onClose={onClose}>
      <form
        className="flex min-h-0 flex-col"
        onSubmit={(e) => {
          e.preventDefault();
          if (submit && !busy) onSubmit();
        }}
      >
        <div className="space-y-4 overflow-y-auto px-5 py-4 text-xs text-slate-300">{children}</div>
        {error && (
          <div role="alert" className="mx-5 mb-3 flex items-center gap-2 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
            <AlertCircle className="h-4 w-4 shrink-0" />
            <span>{error}</span>
          </div>
        )}
        <div className="flex justify-end gap-2 border-t border-slate-800 px-5 py-3.5">
          <button type="button" disabled={busy} className={secondaryClass} onClick={onClose}>
            {submit ? "取消" : "关闭"}
          </button>
          {submit && (
            <button type="submit" disabled={busy} className={primaryClass}>
              {busy ? "保存中…" : submit}
            </button>
          )}
        </div>
      </form>
    </Modal>
  );
}
