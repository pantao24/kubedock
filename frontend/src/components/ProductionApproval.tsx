"use client";

import Link from "next/link";
import { useState } from "react";
import { createProductionChange } from "@/lib/api";
import type { ProductionChangeInput } from "@/lib/types";
import Modal from "./ui/Modal";

const changeLabels = {
  prod_exec: "生产终端放行",
  prod_edit_compute: "生产容器配额",
  prod_edit_env: "生产环境变量",
  prod_configmap_write: "生产 ConfigMap",
};

export function useToast() {
  const [requestId, setRequestId] = useState<number>();
  return {
    notify: setRequestId,
    toast: requestId !== undefined && (
      <div role="status" className="rounded-lg border border-emerald-500/30 px-3 py-2 text-xs text-emerald-400">
        已提交审批工单 #{requestId}。 <Link href="/approvals" className="underline">查看审批</Link>
      </div>
    ),
  };
}

export default function ProductionApproval({ input, onClose, onSubmitted }: {
  input: ProductionChangeInput;
  onClose: () => void;
  onSubmitted: (id: number) => void;
}) {
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  return (
    <Modal title="生产变更需要审批" description={`${changeLabels[input.kind]} · ${input.namespace}/${input.resource_name}${input.container ? " · " + input.container : ""}`} busy={busy} onClose={onClose}>
      <form className="space-y-3 p-5 text-sm" onSubmit={async (event) => {
        event.preventDefault();
        if (busy || !reason.trim()) return;
        setBusy(true);
        setError("");
        try {
          const result = await createProductionChange({ ...input, reason: reason.trim() });
          onSubmitted(result.id);
        } catch (err) {
          setError(err instanceof Error ? err.message : "提交审批失败");
        } finally {
          setBusy(false);
        }
      }}>
        <label className="block">
          变更原因
          <input required value={reason} onChange={(event) => setReason(event.target.value)} className="mt-1 block w-full rounded-lg border border-slate-700 bg-slate-900 p-2" />
        </label>
        {error && <p role="alert" className="text-rose-400">{error}</p>}
        <button type="submit" disabled={busy || !reason.trim()} className="rounded-lg bg-sky-600 px-3 py-2 text-white disabled:opacity-50">
          {busy ? "提交中…" : "提交审批"}
        </button>
      </form>
    </Modal>
  );
}
