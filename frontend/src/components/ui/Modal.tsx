"use client";

import { X } from "lucide-react";
import { useEffect, useId, useRef, type ReactNode } from "react";

const sizes = {
  sm: "max-w-md",
  md: "max-w-lg",
  lg: "max-w-xl",
  xl: "max-w-2xl",
  "2xl": "max-w-5xl",
} as const;

interface Props {
  title: ReactNode;
  description?: ReactNode;
  icon?: ReactNode;
  size?: keyof typeof sizes;
  busy?: boolean;
  onClose: () => void;
  children: ReactNode;
}

export default function Modal({ title, description, icon, size = "md", busy, onClose, children }: Props) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const descriptionId = useId();

  useEffect(() => {
    const dialog = ref.current!;
    const opener = document.activeElement;
    dialog.showModal();
    return () => {
      dialog.close();
      if (opener instanceof HTMLElement && opener.isConnected) opener.focus({ preventScroll: true });
    };
  }, []);

  return (
    <dialog
      ref={ref}
      aria-labelledby={titleId}
      aria-describedby={description ? descriptionId : undefined}
      onCancel={(event) => {
        event.preventDefault();
        if (!busy) onClose();
      }}
      className={`m-auto max-h-[90dvh] w-[calc(100%-2rem)] overflow-auto rounded-2xl border border-slate-700/80 bg-[#0d1425] text-slate-200 shadow-2xl backdrop:bg-[var(--kd-modal-backdrop)] backdrop:backdrop-blur-xs ${sizes[size]}`}
    >
      <div className="flex max-h-[90dvh] min-h-0 flex-col">
        <header className="flex shrink-0 items-start justify-between gap-3 border-b border-slate-800 px-5 py-4">
          <div className="flex items-start gap-2.5">
            {icon && <span className="mt-0.5 shrink-0" aria-hidden="true">{icon}</span>}
            <div>
              <h2 id={titleId} className="text-[15px] font-semibold tracking-tight text-white">{title}</h2>
              {description && <p id={descriptionId} className="mt-0.5 text-xs text-slate-400">{description}</p>}
            </div>
          </div>
          <button
            type="button"
            aria-label="关闭弹窗"
            disabled={busy}
            onClick={onClose}
            className="inline-flex h-7 w-7 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-800 hover:text-white disabled:opacity-50"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </button>
        </header>
        {children}
      </div>
    </dialog>
  );
}
