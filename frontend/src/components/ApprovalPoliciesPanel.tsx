"use client";

import { useCallback, useEffect, useState } from "react";
import { ClipboardCheck, Clock3, Pencil, Plus, ShieldAlert, Trash2 } from "lucide-react";
import { apiFetch, rbacRequest } from "@/lib/api";
import { API_BASE, type ApprovalPolicyRule, type PolicyInput, type TeamMember } from "@/lib/types";
import { RbacDialog, fieldClass, primaryClass, secondaryClass } from "./RbacDialog";
import { useGovernance } from "./UserContext";

const sources = {
  primary_owner: "应用主负责人",
  backup_owner: "备负责人",
  team_lead: "团队主管",
  platform_admin: "平台管理员",
};
const choices = {
  action: { "resource:scale": "生产扩缩容", "release:deploy": "生产发布" },
  env_tier: { prod: "生产", nonprod: "非生产", all: "全部环境" },
  app_tier: { all: "全部等级", P0: "P0", P1: "P1", P2: "P2" },
  min_decision: { approve: "必须审批", allow: "允许直通" },
  mode: { any: "或签", all: "会签" },
};
const labels = {
  action: "变更操作",
  env_tier: "环境范围",
  app_tier: "应用等级",
  min_decision: "最低要求",
  mode: "审批方式",
};
const flags = {
  forbid_self_approve: "禁止自审",
  block_during_freeze: "封网拦截",
  notify_enabled: "启用通知（仅保存配置）",
  enabled: "启用策略",
};
const blank: PolicyInput = {
  code: "",
  name: "",
  description: "",
  action: "resource:scale",
  env_tier: "prod",
  app_tier: "all",
  min_decision: "approve",
  mode: "any",
  approver_sources: ["primary_owner", "backup_owner"],
  explicit_approvers: [],
  forbid_self_approve: true,
  timeout_hours: 24,
  block_during_freeze: true,
  notify_enabled: false,
  enabled: true,
};
const denied = "仅具备审批策略管理权限（approval_policy:manage）的用户可配置。";

function inputOf(rule: ApprovalPolicyRule): PolicyInput {
  const input = { ...rule };
  return Object.fromEntries(Object.keys(blank).map((k) => [k, input[k as keyof PolicyInput]])) as PolicyInput;
}

export default function ApprovalPoliciesPanel() {
  const { hasPermission } = useGovernance();
  const manage = hasPermission("approval_policy:manage");
  const [endpoint, setEndpoint] = useState("itsm/policies");
  const [policies, setPolicies] = useState<ApprovalPolicyRule[] | null>(null);
  const [members, setMembers] = useState<TeamMember[]>([]);
  const [draft, setDraft] = useState<PolicyInput | null>(null);
  const [id, setID] = useState<number>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [forbidden, setForbidden] = useState(false);
  const load = useCallback(async () => {
    setError("");
    try {
      const [resp, people] = await Promise.all([
        (async () => {
          const response = await apiFetch(API_BASE + "/itsm/policies", { cache: "no-store" });
          if (![404, 405, 501].includes(response.status)) {
            setEndpoint("itsm/policies");
            return response;
          }
          setEndpoint("approval-policies");
          return apiFetch(API_BASE + "/approval-policies", { cache: "no-store" });
        })(),
        rbacRequest<{ members: TeamMember[] }>("members"),
      ]);
      if (resp.status === 403) {
        setForbidden(true);
        return;
      }
      if (!resp.ok) throw new Error("加载审批策略失败");
      const data: { policies: ApprovalPolicyRule[] } = await resp.json();
      setForbidden(false);
      setPolicies(data.policies);
      setMembers(people.members);
    } catch {
      setError("无法加载策略或成员，请刷新重试。");
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);
  const open = (p?: ApprovalPolicyRule) => {
    setError("");
    setNotice("");
    setID(p?.id);
    setDraft(p ? inputOf(p) : blank);
  };
  const update = (patch: Partial<PolicyInput>) => setDraft((prev) => prev && { ...prev, ...patch });
  async function persist(input: PolicyInput | null, policyID?: number) {
    if (!manage || busy) return;
    setNotice("");
    setError("");
    if (input) {
      if (!/^[a-z][a-z0-9_-]{1,31}$/.test(input.code) || !input.name.trim()) {
        setError(
          "请填写名称。代码须以小写字母开头，长度 2 至 32 位，仅可包含小写字母、数字、下划线和连字符。",
        );
        return;
      }
      if (!input.approver_sources.length && !input.explicit_approvers.length) {
        setError("请选择至少一类审批人或指定一名在职成员。");
        return;
      }
    }
    setBusy(true);
    try {
      await rbacRequest(
        policyID ? endpoint + "/" + policyID : endpoint,
        !input ? "DELETE" : policyID ? "PUT" : "POST",
        input ? { ...input, name: input.name.trim(), description: input.description.trim() } : undefined,
      );
      setDraft(null);
      setNotice(input ? "已保存审批策略「" + input.name + "」。" : "已删除审批策略。");
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : "操作失败，请重试。");
    } finally {
      setBusy(false);
    }
  }
  if (forbidden || !manage)
    return (
      <p className="flex items-center gap-2 rounded-xl border border-amber-500/30 bg-amber-500/10 p-4 text-sm text-amber-300">
        <ShieldAlert size={17} />
        {denied}
      </p>
    );
  return (
    <section className="space-y-4">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="font-semibold text-white">
            审批策略{" "}
            <span className="text-xs font-normal text-slate-400">
              {policies?.filter((p) => p.enabled).length ?? 0} 条生效中
            </span>
          </h2>
          <p className="mt-1 text-xs text-slate-400">
            强制审批优先。允许直通时，角色中要求审批的操作仍需签署。
          </p>
        </div>
        <button className={primaryClass} disabled={busy || !policies} onClick={() => open()}>
          <Plus size={15} />
          新建策略
        </button>
      </header>
      {error && !draft && (
        <p role="alert" className="text-xs text-rose-300">
          {error}{" "}
          <button onClick={load} className="underline">
            重新加载
          </button>
        </p>
      )}
      {notice && (
        <p role="status" className="text-xs text-emerald-300">
          {notice}
        </p>
      )}
      {!policies && !error && <p className="text-xs text-slate-400">正在加载审批策略…</p>}
      {policies?.length === 0 && (
        <p className="rounded-xl border border-dashed border-slate-700 py-10 text-center text-sm text-slate-400">
          暂无策略，要求审批的操作将无法执行。
        </p>
      )}
      <div className="grid gap-4 xl:grid-cols-2">
        {policies?.map((p) => (
          <article
            key={p.id}
            className="flex min-w-0 flex-col gap-3 rounded-2xl border border-slate-800 bg-[#0f1629] p-5 text-xs text-slate-300"
          >
            <header className="flex items-start gap-3">
              <span className="rounded-xl border border-sky-500/25 bg-sky-500/10 p-2.5 text-sky-300">
                <ClipboardCheck size={18} />
              </span>
              <div className="min-w-0 flex-1 break-words">
                <h3 className="text-sm font-semibold text-white">{p.name}</h3>
                <code className="text-[11px] text-slate-400">{p.code}</code>
              </div>
              <button
                type="button"
                role="switch"
                aria-checked={p.enabled}
                aria-label={"启用策略 " + p.name}
                disabled={busy}
                onClick={() => {
                  if (
                    window.confirm(
                      "确认" +
                        (p.enabled ? "停用" : "启用") +
                        "策略「" +
                        p.name +
                        "」？变更可能使待审工单失效。",
                    )
                  )
                    void persist({ ...inputOf(p), enabled: !p.enabled }, p.id);
                }}
                className="flex items-center gap-2"
              >
                {p.enabled ? "已启用" : "已停用"}
                <span className={`rounded-full w-8 p-0.5 ${p.enabled ? "bg-sky-500" : "bg-slate-600"}`}>
                  <span
                    className={`block h-3.5 w-3.5 rounded-full bg-white transition-transform ${p.enabled ? "translate-x-3.5" : ""}`}
                  />
                </span>
              </button>
            </header>
            {p.description && <p className="break-words leading-5 text-slate-400">{p.description}</p>}
            <div className="flex flex-wrap gap-1.5">
              <span className="rounded-md bg-sky-500/10 px-2 py-1 text-sky-300">
                {choices.action[p.action]} · {p.action}
              </span>
              {[
                choices.env_tier[p.env_tier],
                choices.app_tier[p.app_tier],
                choices.mode[p.mode] + " " + p.mode,
              ].map((label) => (
                <span key={label} className="rounded-md bg-slate-800 px-2 py-1">
                  {label}
                </span>
              ))}
              <span
                className={`rounded-md px-2 py-1 ${p.min_decision === "approve" ? "bg-amber-500/10 text-amber-300" : "bg-emerald-500/10 text-emerald-300"}`}
              >
                {choices.min_decision[p.min_decision]}
              </span>
            </div>
            <p className="flex-1 break-words leading-6">
              <span className="mr-3 text-slate-400">审批人</span>
              {[
                ...p.approver_sources.map((k) => sources[k]),
                ...p.explicit_approvers.map((u) => members.find((m) => m.username === u)?.display_name || u),
              ].join(" · ")}
            </p>
            <footer className="flex flex-wrap items-center gap-2 border-t border-slate-800 pt-3">
              <Clock3 size={14} />
              {p.timeout_hours} 小时 <span>{p.forbid_self_approve ? "禁止自审" : "允许自审"}</span>
              <span>{p.block_during_freeze ? "封网拦截" : "封网不拦截"}</span>
              <button disabled={busy} className={secondaryClass + " ml-auto"} onClick={() => open(p)}>
                <Pencil size={13} />
                编辑
              </button>
              <button
                disabled={busy}
                className="inline-flex items-center gap-1 rounded-lg p-2 text-rose-300 hover:bg-rose-500/10"
                onClick={() => {
                  if (window.confirm("确认删除策略「" + p.name + "」？此操作不可撤销。"))
                    void persist(null, p.id);
                }}
              >
                <Trash2 size={14} />
                删除
              </button>
            </footer>
          </article>
        ))}
      </div>
      {draft && (
        <RbacDialog
          wide
          title={id ? "编辑审批策略" : "新建审批策略"}
          busy={busy}
          error={error}
          onClose={() => {
            setDraft(null);
            setError("");
          }}
          onSubmit={() => persist(draft, id)}
          submit="保存策略"
        >
          <div className="grid gap-3 sm:grid-cols-2">
            <label>
              策略代码
              <input
                required
                maxLength={32}
                placeholder="如 prod_scale_p1"
                className={fieldClass}
                value={draft.code}
                onChange={(e) => update({ code: e.target.value })}
              />
            </label>
            <label>
              策略名称
              <input
                required
                className={fieldClass}
                value={draft.name}
                onChange={(e) => update({ name: e.target.value })}
              />
            </label>
            <label className="sm:col-span-2">
              策略说明
              <input
                className={fieldClass}
                value={draft.description}
                onChange={(e) => update({ description: e.target.value })}
              />
            </label>
            {(Object.keys(labels) as (keyof typeof labels)[]).map((k) => (
              <label key={k}>
                {labels[k]}
                <select
                  className={fieldClass}
                  value={draft[k]}
                  onChange={(e) => update({ [k]: e.target.value })}
                >
                  {Object.entries(choices[k]).map(([v, label]) => (
                    <option key={v} value={v}>
                      {label}
                    </option>
                  ))}
                </select>
              </label>
            ))}
            <label>
              审批时限（小时）
              <input
                type="number"
                min={1}
                max={8760}
                required
                className={fieldClass}
                value={draft.timeout_hours || ""}
                onChange={(e) => update({ timeout_hours: Number(e.target.value) })}
              />
            </label>
          </div>
          {draft.env_tier !== "prod" && (
            <p className="text-amber-300">目前仅支持生产审批，要求审批的非生产操作将被阻止。</p>
          )}
          <fieldset>
            <legend className="mb-2 font-semibold text-white">动态审批人</legend>
            <div className="flex flex-wrap gap-2">
              {(Object.keys(sources) as (keyof typeof sources)[]).map((k) => {
                const checked = draft.approver_sources.includes(k);
                return (
                  <button
                    key={k}
                    type="button"
                    aria-pressed={checked}
                    className={
                      checked
                        ? "rounded-lg border border-sky-500/40 bg-sky-500/15 px-3 py-1.5 text-sky-300"
                        : secondaryClass
                    }
                    onClick={() =>
                      update({
                        approver_sources: checked
                          ? draft.approver_sources.filter((v) => v !== k)
                          : [...draft.approver_sources, k],
                      })
                    }
                  >
                    {sources[k]}
                  </button>
                );
              })}
            </div>
          </fieldset>
          <fieldset>
            <legend className="mb-2 font-semibold text-white">指定审批人（可多选）</legend>
            <div className="grid max-h-36 gap-2 overflow-auto rounded-xl border border-slate-800 p-3 sm:grid-cols-2 lg:grid-cols-3">
              {Array.from(
                new Set([
                  ...members.filter((m) => m.status === "active").map((m) => m.username),
                  ...draft.explicit_approvers,
                ]),
              ).map((u) => {
                const person = members.find((m) => m.username === u && m.status === "active");
                return (
                  <label key={u} className="flex items-center gap-2">
                    <input
                      className="accent-sky-500"
                      type="checkbox"
                      checked={draft.explicit_approvers.includes(u)}
                      onChange={(e) =>
                        update({
                          explicit_approvers: e.target.checked
                            ? [...draft.explicit_approvers, u]
                            : draft.explicit_approvers.filter((v) => v !== u),
                        })
                      }
                    />
                    {person?.display_name || "已离职，请移除"} · {u}
                  </label>
                );
              })}
            </div>
          </fieldset>
          <div className="flex flex-wrap gap-4">
            {(Object.keys(flags) as (keyof typeof flags)[]).map((k) => (
              <label key={k} className="inline-flex items-center gap-2">
                <input
                  type="checkbox"
                  className="accent-sky-500"
                  checked={draft[k]}
                  onChange={(e) => update({ [k]: e.target.checked })}
                />
                {flags[k]}
              </label>
            ))}
          </div>
        </RbacDialog>
      )}
    </section>
  );
}
