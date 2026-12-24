"use client";

import { AlertTriangle } from "lucide-react";
import { createContext, useCallback, useContext, useEffect, useId, useRef, useState, type ReactNode } from "react";
import Modal from "./Modal";

export default function ActionConfirmDialog({ title, busy, error, onConfirm, onClose }: {
  title: string;
  busy: boolean;
  error: string;
  onConfirm: () => void;
  onClose: () => void;
}) {
  return (
    <Modal title={title} busy={busy} onClose={onClose}>
      <div className="space-y-4 p-5">
        {error && (
          <p role="alert" className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
            {error}
          </p>
        )}
        <div className="flex justify-end gap-2">
          <button
            type="button"
            disabled={busy}
            onClick={onClose}
            className="inline-flex h-8 items-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium text-slate-300 transition hover:bg-slate-800 hover:text-white disabled:opacity-50"
          >
            取消
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={onConfirm}
            className="inline-flex h-8 items-center rounded-lg bg-sky-500 px-4 text-xs font-semibold text-white transition active:scale-[0.985] hover:bg-sky-400 disabled:opacity-50"
          >
            确认
          </button>
        </div>
      </div>
    </Modal>
  );
}

interface Confirmation {
  title: string;
  target: string;
  warning: string;
  imageDiff?: { current: string; target: string };
}

export function ConfirmDialog({ title, target, warning, imageDiff, children, onDecision }: Confirmation & {
  children?: ReactNode;
  onDecision: (accepted: boolean) => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const descriptionId = useId();

  useEffect(() => {
    const element = dialog.current!;
    const trigger = document.activeElement;
    element.showModal();
    return () => {
      element.close();
      if (trigger instanceof HTMLElement && trigger.isConnected) trigger.focus();
    };
  }, []);

  return (
    <dialog
      ref={dialog}
      aria-labelledby={titleId}
      aria-describedby={descriptionId}
      onCancel={(event) => {
        event.preventDefault();
        onDecision(false);
      }}
      className="kd-confirm m-auto w-[calc(100%-2rem)] max-w-lg rounded-2xl border p-5"
    >
      <div className="flex items-start gap-3">
        <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl border border-rose-500/25 bg-rose-500/10 text-rose-400">
          <AlertTriangle className="h-4.5 w-4.5" aria-hidden="true" />
        </div>
        <div className="min-w-0 flex-1">
          <h2 id={titleId} className="text-[15px] font-semibold tracking-tight text-white">
            {title}
          </h2>
          <p className="mt-1.5 inline-block max-w-full break-all rounded-md border border-slate-800 bg-slate-900/70 px-2 py-0.5 font-mono text-xs font-medium text-slate-200">
            {target}
          </p>
          <p id={descriptionId} className="mt-2.5 text-xs leading-relaxed text-slate-400">
            {warning}
          </p>
        </div>
      </div>

      {imageDiff && (
        <dl className="mt-4 space-y-1.5 rounded-xl border border-slate-800 bg-slate-900/60 p-3.5 text-xs">
          <div>
            <dt className="text-[11px] font-medium text-slate-400">当前镜像</dt>
            <dd className="mt-0.5 break-all font-mono text-slate-300">{imageDiff.current}</dd>
          </div>
          <div className="border-t border-slate-800 pt-2">
            <dt className="text-[11px] font-medium text-emerald-400">→ 目标镜像</dt>
            <dd className="mt-0.5 break-all font-mono font-medium text-emerald-300">{imageDiff.target}</dd>
          </div>
        </dl>
      )}

      {children}

      <div className="mt-5 flex justify-end gap-2 border-t border-slate-800 pt-4">
        <button
          type="button"
          autoFocus
          onClick={() => onDecision(false)}
          className="inline-flex h-8 items-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium text-slate-300 transition hover:bg-slate-800 hover:text-white"
        >
          取消
        </button>
        <button
          type="button"
          onClick={() => onDecision(true)}
          className="inline-flex h-8 items-center rounded-lg bg-rose-600 px-4 text-xs font-semibold text-white transition active:scale-[0.985] hover:bg-rose-500"
        >
          确认{title}
        </button>
      </div>
    </dialog>
  );
}

const ConfirmContext = createContext<(request: Confirmation) => Promise<boolean>>(async () => false);

export function ConfirmProvider({ children }: { children: ReactNode }) {
  const [request, setRequest] = useState<Confirmation | null>(null);
  const pending = useRef<((accepted: boolean) => void) | null>(null);
  const confirm = useCallback(
    (next: Confirmation) =>
      new Promise<boolean>((resolve) => {
        if (pending.current) {
          resolve(false);
          return;
        }
        pending.current = resolve;
        setRequest(next);
      }),
    [],
  );

  return (
    <ConfirmContext.Provider value={confirm}>
      {children}
      {request && (
        <ConfirmDialog
          {...request}
          onDecision={(accepted) => {
            const resolve = pending.current;
            pending.current = null;
            setRequest(null);
            resolve?.(accepted);
          }}
        />
      )}
    </ConfirmContext.Provider>
  );
}

export function useConfirm() {
  return useContext(ConfirmContext);
}
