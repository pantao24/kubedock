"use client";

import { useState } from "react";
import { API_BASE } from "@/lib/types";
import Modal from "./ui/Modal";

export default function ChangePasswordModal({ onClose, onSaved }: { onClose: () => void; onSaved: () => void }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const field = "mb-3 mt-1 block w-full rounded-lg border border-slate-700 bg-slate-900 p-2";
  return (
    <Modal title="修改密码" busy={busy} onClose={onClose}>
      <form className="p-5 text-sm" onSubmit={async (event) => {
        event.preventDefault();
        if (busy) return;
        const data = new FormData(event.currentTarget);
        const newPassword = data.get("new_password");
        if (newPassword !== data.get("confirm")) {
          setError("两次输入的新密码不一致");
          return;
        }
        setBusy(true);
        setError("");
        try {
          const response = await fetch(`${API_BASE}/auth/change-password`, {
            method: "POST",
            credentials: "include",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ old_password: data.get("old_password"), new_password: newPassword }),
          });
          if (!response.ok) {
            const body = await response.json().catch(() => null);
            throw new Error(body?.error || `修改密码失败（HTTP ${response.status}）`);
          }
          onSaved();
        } catch (err) {
          setError(err instanceof Error ? err.message : "修改密码失败");
        } finally {
          setBusy(false);
        }
      }}>
        <label>当前密码<input className={field} name="old_password" type="password" autoComplete="current-password" required /></label>
        <label>新密码<input className={field} name="new_password" type="password" autoComplete="new-password" required /></label>
        <label>确认新密码<input className={field} name="confirm" type="password" autoComplete="new-password" required /></label>
        {error && <p role="alert" className="mb-3 text-rose-400">{error}</p>}
        <button disabled={busy} className="rounded-lg bg-sky-600 px-3 py-2 text-white disabled:opacity-50">保存密码</button>
      </form>
    </Modal>
  );
}
