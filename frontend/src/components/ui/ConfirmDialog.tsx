"use client";

import Modal from "./Modal";

export default function ConfirmDialog({ title, busy, error, onConfirm, onClose }: {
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
