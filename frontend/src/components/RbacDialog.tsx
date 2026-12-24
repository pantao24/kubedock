"use client";

import Modal from "@/components/ui/Modal";
import { AlertCircle } from "lucide-react";
import type { ReactNode } from "react";

export const fieldClass =
  "mt-1.5 block w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white outline-none focus:border-sky-500 focus:ring-2 focus:ring-sky-500/20 disabled:opacity-70";
export const primaryClass =
  "inline-flex items-center justify-center gap-1.5 rounded-lg bg-sky-500 px-3.5 py-2 text-xs font-semibold text-white hover:bg-sky-400 disabled:cursor-not-allowed disabled:opacity-50";
export const secondaryClass =
  "inline-flex items-center justify-center gap-1.5 rounded-lg border border-slate-700 px-3 py-1.5 text-xs text-slate-300 transition hover:border-sky-500/50 hover:text-sky-300 disabled:opacity-50";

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
          <p role="alert" className="flex items-center gap-2 px-5 pb-3 text-xs text-rose-300">
            <AlertCircle size={15} />
            {error}
          </p>
        )}
        <div className="flex justify-end gap-2 border-t border-slate-800 px-5 py-3">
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
