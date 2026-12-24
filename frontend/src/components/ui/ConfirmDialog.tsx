"use client";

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
      <div className="space-y-3 p-5">
        {error && <p role="alert" className="text-sm text-rose-400">{error}</p>}
        <button type="button" disabled={busy} onClick={onConfirm} className="rounded-lg bg-sky-600 px-3 py-2 text-sm text-white disabled:opacity-50">确认</button>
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
      onCancel={(event) => { event.preventDefault(); onDecision(false); }}
      className="kd-confirm m-auto w-[calc(100%-2rem)] max-w-lg rounded-2xl border p-5 shadow-2xl"
    >
      <h2 id={titleId} className="text-lg font-semibold">{title}</h2>
      <p className="mt-2 break-all font-mono text-sm font-semibold">{target}</p>
      <p id={descriptionId} className="mt-2 text-sm">{warning}</p>
      {imageDiff && (
        <dl className="kd-inline-code mt-4 grid gap-1 rounded-lg p-3 text-sm">
          <dt>当前镜像</dt><dd className="break-all font-mono">{imageDiff.current}</dd>
          <dt className="mt-2">→ 目标镜像</dt><dd className="break-all font-mono">{imageDiff.target}</dd>
        </dl>
      )}
      {children}
      <div className="mt-5 flex justify-end gap-2">
        <button type="button" autoFocus onClick={() => onDecision(false)} className="rounded-lg border px-4 py-2 text-sm">取消</button>
        <button type="button" onClick={() => onDecision(true)} className="rounded-lg bg-rose-700 px-4 py-2 text-sm font-semibold text-[#fff] hover:bg-rose-800">确认{title}</button>
      </div>
    </dialog>
  );
}

const ConfirmContext = createContext<(request: Confirmation) => Promise<boolean>>(async () => false);

export function ConfirmProvider({ children }: { children: ReactNode }) {
  const [request, setRequest] = useState<Confirmation | null>(null);
  const pending = useRef<((accepted: boolean) => void) | null>(null);
  const confirm = useCallback((next: Confirmation) => new Promise<boolean>((resolve) => {
    if (pending.current) {
      resolve(false);
      return;
    }
    pending.current = resolve;
    setRequest(next);
  }), []);

  return (
    <ConfirmContext.Provider value={confirm}>
      {children}
      {request && <ConfirmDialog {...request} onDecision={(accepted) => {
        const resolve = pending.current;
        pending.current = null;
        setRequest(null);
        resolve?.(accepted);
      }} />}
    </ConfirmContext.Provider>
  );
}

export function useConfirm() {
  return useContext(ConfirmContext);
}
