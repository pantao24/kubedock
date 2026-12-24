"use client";

import { useState } from "react";
import { useGovernance } from "@/components/UserContext";
import { Heading, LoadState, fieldClass, panel, primaryClass, useWorkspaceData, useWorkspaceRequest } from "@/components/WorkspaceData";
import type { AuditLog, FreezeWindowState } from "@/lib/types";

type Freeze = FreezeWindowState & { whitelist?: string[]; history?: AuditLog[] };

export default function Page() {
  const { freeze, refreshGovernance, hasPermission } = useGovernance();
  const state = useWorkspaceData<Freeze & { freeze?: Freeze }>("itsm/freeze", "governance/freeze");
  const logs = useWorkspaceData<{ logs: AuditLog[] }>("audit-logs");
  const send = useWorkspaceRequest();
  const current: Freeze | null = state.data?.freeze || state.data || freeze;
  const [reason, setReason] = useState<string>();
  const [whitelist, setWhitelist] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const history = current?.history;
  const rules = current?.whitelist;
  async function save(enabled: boolean) {
    setBusy(true);
    setError("");
    try {
      await send(state.legacy ? "governance/freeze" : "itsm/freeze", "PUT", {
        enabled, reason: reason?.trim() || current?.reason || (enabled ? "" : "解除封网"),
        ...(rules && { whitelist: (whitelist ?? rules?.join("\n") ?? "").split("\n").map(x => x.trim()).filter(Boolean) }),
      });
      setReason(undefined);
      setWhitelist(undefined);
      state.reload();
      logs.reload();
      await refreshGovernance();
    } catch (error) { setError((error as Error).message); }
    finally { setBusy(false); }
  }
  return <div className="space-y-5">
    <Heading title="封网与变更窗口" />
    <LoadState error={state.error || error} missing={state.missing} loaded={!!state.data} />
    <section className={panel + " space-y-4"}>
      <h2 className="font-semibold">{current ? (current.enabled ? "生产封网生效中" : "生产变更正常开放") : "生产封网状态"}</h2>
      <p className="text-sm text-slate-400">紧急回滚与灰度止血始终放行。</p>
      <label className="block text-xs">封网原因<input className={fieldClass} value={reason ?? current?.reason ?? ""}
        disabled={!hasPermission("freeze:manage")} onChange={e => setReason(e.target.value)} /></label>
      {state.data && !rules && <p className="text-xs text-slate-400">当前服务版本仅支持全局封网。自定义白名单尚未开放。</p>}
      {rules && <label className="block text-xs">白名单规则（每行一条）
        <textarea className={fieldClass} rows={3} value={whitelist ?? rules?.join("\n") ?? ""}
          disabled={!hasPermission("freeze:manage")} onChange={e => setWhitelist(e.target.value)} />
      </label>}
      {hasPermission("freeze:manage") && <div className="flex gap-2">
        <button className={primaryClass} disabled={!state.data || busy || (!current?.enabled && !(reason ?? current?.reason)?.trim())}
          onClick={() => void save(!current?.enabled)}>{current?.enabled ? "解除封网" : "开启封网"}</button>
        {current?.enabled && rules && <button className={primaryClass} disabled={!state.data || busy}
          onClick={() => void save(true)}>保存规则</button>}
      </div>}
    </section>
    <section className={panel}>
      <h2 className="mb-3 font-semibold">近期变更记录</h2>
      <LoadState error={history ? undefined : logs.error} loaded={!!history || !!logs.data} />
      {(history || logs.data?.logs.filter(log => log.action.includes("freeze")) || []).slice(0, 15).map(log =>
        <p key={log.id} className="border-t border-slate-800 py-2 text-sm">{log.actor} · {log.detail}</p>)}
    </section>
  </div>;
}
