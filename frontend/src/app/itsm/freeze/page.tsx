"use client";

import React, { useMemo, useState } from "react";
import Link from "next/link";
import {
  Calendar,
  ChevronLeft,
  ChevronRight,
  Clock,
  Edit3,
  List,
  Lock,
  Plus,
  RefreshCw,
  Rocket,
  ShieldAlert,
  Snowflake,
  Trash2,
  Unlock,
} from "lucide-react";
import Modal from "@/components/ui/Modal";
import StatusBadge from "@/components/ui/StatusBadge";
import { useConfirm } from "@/components/ui/ConfirmDialog";
import { useToast } from "@/components/ui/ToastProvider";
import { useGovernance } from "@/components/UserContext";
import {
  Heading,
  LoadState,
  fieldClass,
  primaryClass,
  secondaryClass,
  useWorkspaceData,
  useWorkspaceRequest,
} from "@/components/WorkspaceData";
import type { AuditLog, FreezeWindowState } from "@/lib/types";
import {
  CalendarEvent,
  ChangeCalendarResponse,
  TimedFreezeWindow,
  eventOverlapsDay,
  formatDateTime,
  getCalendarWeekDays,
  getMondayOfWeek,
  toLocalDateTimeInput,
} from "@/lib/itsmWorkflow";

type Freeze = FreezeWindowState & { whitelist?: string[]; history?: AuditLog[] };

const ENV_OPTIONS = ["prod", "staging", "qa", "dev"];
const WEEKDAY_LABELS = ["周一", "周二", "周三", "周四", "周五", "周六", "周日"];

const EVENT_TYPE_META: Record<
  string,
  { label: string; chipCls: string; badgeCls: string }
> = {
  freeze_window: {
    label: "定时封网",
    chipCls: "border-rose-500/35 bg-rose-500/12 text-rose-300",
    badgeCls: "border-rose-500/35 bg-rose-500/10 text-rose-300",
  },
  planned_workflow: {
    label: "计划变更工单",
    chipCls: "border-sky-500/35 bg-sky-500/12 text-sky-300 hover:border-sky-400",
    badgeCls: "border-sky-500/35 bg-sky-500/10 text-sky-300",
  },
  prod_release: {
    label: "生产发布",
    chipCls: "border-emerald-500/35 bg-emerald-500/12 text-emerald-300",
    badgeCls: "border-emerald-500/35 bg-emerald-500/10 text-emerald-300",
  },
};

function toDateParam(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

export default function FreezeCalendarPage() {
  const { freeze, refreshGovernance, hasPermission, currentUser } = useGovernance();
  const canManage =
    currentUser?.role === "platform_admin" || hasPermission("freeze:manage");
  const send = useWorkspaceRequest();
  const toast = useToast();
  const confirm = useConfirm();

  // Global freeze state
  const globalState = useWorkspaceData<Freeze & { freeze?: Freeze }>("itsm/freeze", "governance/freeze");
  const windowsState = useWorkspaceData<{ freeze_windows: TimedFreezeWindow[] }>("itsm/freeze-windows");
  const logsState = useWorkspaceData<{ logs: AuditLog[] }>("audit-logs");

  // Calendar range & filter state
  const [weekStart, setWeekStart] = useState<Date>(() => getMondayOfWeek(new Date()));
  const [calView, setCalView] = useState<"week" | "list">("week");
  const [typeFilter, setTypeFilter] = useState<string>("all");

  const weekDays = useMemo(() => getCalendarWeekDays(weekStart), [weekStart]);
  const calQuery = useMemo(() => {
    const startStr = toDateParam(weekDays[0]);
    const endStr = toDateParam(weekDays[6]);
    return `itsm/calendar?start=${encodeURIComponent(startStr)}&end=${encodeURIComponent(endStr)}`;
  }, [weekDays]);

  const calendarState = useWorkspaceData<ChangeCalendarResponse>(calQuery);

  // Global freeze form state
  const current: Freeze | null = globalState.data?.freeze || globalState.data || freeze;
  const [reason, setReason] = useState<string>();
  const [globalBusy, setGlobalBusy] = useState(false);

  // Timed freeze window create/edit modal state
  const [editingWin, setEditingWin] = useState<TimedFreezeWindow | "new" | null>(null);
  const [wName, setWName] = useState("");
  const [wEnvs, setWEnvs] = useState<string[]>(["prod"]);
  const [wStart, setWStart] = useState("");
  const [wEnd, setWEnd] = useState("");
  const [wReason, setWReason] = useState("");
  const [wEnabled, setWEnabled] = useState(true);
  const [wAllowRollback, setWAllowRollback] = useState(true);
  const [wBusy, setWBusy] = useState(false);
  const [wError, setWError] = useState("");

  const reloadAll = () => {
    globalState.reload();
    windowsState.reload();
    calendarState.reload();
    logsState.reload();
  };

  const handleToggleGlobalFreeze = async () => {
    const nextEnabled = !current?.enabled;
    const effectiveReason = reason?.trim() || current?.reason || (nextEnabled ? "" : "解除全局封网");
    if (nextEnabled && !effectiveReason) {
      toast("warning", "请填写开启全局封网的原因");
      return;
    }
    const ok = await confirm({
      title: nextEnabled ? "开启全局生产封网" : "解除全局生产封网",
      target: nextEnabled ? `原因：${effectiveReason}` : "恢复生产变更正常放行",
      warning: nextEnabled
        ? "开启后所有生产发布、K8s 变更及经过封网门禁节点的工单都将自动挂起，紧急回滚与灰度止血仍放行。"
        : "解除后已挂起的工单可在工单详情页一键点击「继续执行」。",
    });
    if (!ok) return;

    setGlobalBusy(true);
    try {
      await send(globalState.legacy ? "governance/freeze" : "itsm/freeze", "PUT", {
        enabled: nextEnabled,
        reason: effectiveReason,
      });
      toast("success", nextEnabled ? "全局生产封网已生效" : "已解除全局生产封网");
      setReason(undefined);
      reloadAll();
      await refreshGovernance();
    } catch (err) {
      toast("error", (err as Error).message);
    } finally {
      setGlobalBusy(false);
    }
  };

  const openCreateWindow = () => {
    const now = new Date();
    const start = new Date(now.getTime() + 60 * 60 * 1000);
    const end = new Date(start.getTime() + 24 * 60 * 60 * 1000);
    setEditingWin("new");
    setWName("");
    setWEnvs(["prod"]);
    setWStart(toLocalDateTimeInput(start.toISOString()));
    setWEnd(toLocalDateTimeInput(end.toISOString()));
    setWReason("");
    setWEnabled(true);
    setWAllowRollback(true);
    setWError("");
  };

  const openEditWindow = (win: TimedFreezeWindow) => {
    setEditingWin(win);
    setWName(win.name);
    setWEnvs(win.environments?.length ? win.environments : ["prod"]);
    setWStart(toLocalDateTimeInput(win.start_at));
    setWEnd(toLocalDateTimeInput(win.end_at));
    setWReason(win.reason || "");
    setWEnabled(win.enabled);
    setWAllowRollback(win.allow_emergency_rollback);
    setWError("");
  };

  const handleSaveWindow = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!wStart || !wEnd) {
      setWError("请选择完整的封网起止时间");
      return;
    }
    const startISO = new Date(wStart).toISOString();
    const endISO = new Date(wEnd).toISOString();
    if (Date.parse(endISO) <= Date.parse(startISO)) {
      setWError("结束时间必须晚于开始时间");
      return;
    }
    setWBusy(true);
    setWError("");
    try {
      const payload = {
        name: wName.trim(),
        reason: wReason.trim(),
        environments: wEnvs.length ? wEnvs : ["prod"],
        start_at: startISO,
        end_at: endISO,
        enabled: wEnabled,
        allow_emergency_rollback: wAllowRollback,
      };
      if (editingWin === "new") {
        await send("itsm/freeze-windows", "POST", payload);
        toast("success", `已创建定时封网窗口「${payload.name}」`);
      } else if (editingWin) {
        await send(`itsm/freeze-windows/${editingWin.id}`, "PUT", payload);
        toast("success", `已更新定时封网窗口「${payload.name}」`);
      }
      setEditingWin(null);
      windowsState.reload();
      calendarState.reload();
      logsState.reload();
    } catch (err) {
      setWError((err as Error).message);
    } finally {
      setWBusy(false);
    }
  };

  const handleDeleteWindow = async (win: TimedFreezeWindow) => {
    const ok = await confirm({
      title: "删除定时封网窗口",
      target: `${win.name} (${formatDateTime(win.start_at)} ~ ${formatDateTime(win.end_at)})`,
      warning: "删除后该时段将不再自动拦截经过封网门禁节点的变更工单。",
    });
    if (!ok) return;
    try {
      await send(`itsm/freeze-windows/${win.id}`, "DELETE");
      toast("success", `已删除定时封网窗口「${win.name}」`);
      windowsState.reload();
      calendarState.reload();
      logsState.reload();
    } catch (err) {
      toast("error", (err as Error).message);
    }
  };

  const windows = windowsState.data?.freeze_windows || [];
  const calendar = calendarState.data;
  const filteredEvents = useMemo(() => {
    const list = calendar?.events || [];
    if (typeFilter === "all") return list;
    return list.filter((ev) => ev.type === typeFilter);
  }, [calendar, typeFilter]);

  const todayKey = toDateParam(new Date());
  const freezeLogs = (
    current?.history ||
    logsState.data?.logs?.filter((log) => log.action.includes("freeze")) ||
    []
  ).slice(0, 10);

  return (
    <div className="space-y-5">
      <Heading
        title="变更日历与封网窗口"
        subtitle="统筹一键紧急全局封网、定时封网窗口与全平台变更日历，联动流程引擎「封网门禁（FreezeGate）」实现自动化变更管控。"
      >
        <div className="flex flex-wrap items-center gap-2">
          <button type="button" onClick={reloadAll} className={secondaryClass}>
            <RefreshCw className="h-3.5 w-3.5" aria-hidden="true" />
            刷新状态
          </button>
          {canManage && (
            <button type="button" onClick={openCreateWindow} className={primaryClass}>
              <Plus className="h-3.5 w-3.5" aria-hidden="true" />
              新建定时封网窗口
            </button>
          )}
        </div>
      </Heading>

      <LoadState error={globalState.error} loaded={!!globalState.data} />

      {/* 1. One-Click Global Emergency Freeze Banner Card */}
      <section
        className={`kd-surface rounded-xl p-5 ${
          current?.enabled ? "border-rose-500/45 bg-rose-500/[0.04]" : ""
        }`}
      >
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="flex items-start gap-3">
            <div
              className={`flex h-10 w-10 shrink-0 items-center justify-center rounded-xl border ${
                current?.enabled
                  ? "border-rose-500/35 bg-rose-500/15 text-rose-400"
                  : "border-emerald-500/30 bg-emerald-500/10 text-emerald-400"
              }`}
            >
              {current?.enabled ? (
                <Lock className="h-5 w-5" aria-hidden="true" />
              ) : (
                <Unlock className="h-5 w-5" aria-hidden="true" />
              )}
            </div>
            <div>
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="text-sm font-semibold text-white">
                  {current?.enabled ? "一键紧急全局封网 · 生效中" : "一键紧急全局封网 · 正常开放"}
                </h2>
                <span
                  className={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-medium ${
                    current?.enabled
                      ? "border-rose-500/35 bg-rose-500/15 text-rose-300"
                      : "border-emerald-500/30 bg-emerald-500/10 text-emerald-300"
                  }`}
                >
                  <span
                    className={`h-1.5 w-1.5 rounded-full bg-current ${
                      current?.enabled ? "animate-pulse" : ""
                    }`}
                  />
                  {current?.enabled ? "生产变更已拦截" : "允许正常发布与变更"}
                </span>
              </div>
              <p className="mt-1 text-xs text-slate-400">
                紧急回滚与灰度止血始终放行。全局封网开启后，所有经过「封网门禁」节点的流程工单将自动挂起。
              </p>
            </div>
          </div>

          {canManage && (
            <div className="flex w-full flex-wrap items-center gap-2 sm:w-auto">
              <input
                aria-label="全局封网原因"
                placeholder="填写封网/解封原因（如 双11核心保障封网）…"
                value={reason ?? current?.reason ?? ""}
                onChange={(e) => setReason(e.target.value)}
                className="h-8 min-w-[240px] flex-1 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs text-white placeholder:text-slate-500 outline-none focus:border-sky-500"
              />
              <button
                type="button"
                disabled={globalBusy || !globalState.data}
                onClick={() => void handleToggleGlobalFreeze()}
                className={`inline-flex h-8 items-center gap-1.5 rounded-lg px-3.5 text-xs font-semibold text-white transition disabled:opacity-50 ${
                  current?.enabled
                    ? "bg-emerald-500 hover:bg-emerald-400"
                    : "bg-rose-600 hover:bg-rose-500"
                }`}
              >
                {current?.enabled ? (
                  <>
                    <Unlock className="h-3.5 w-3.5" aria-hidden="true" />
                    解除全局封网
                  </>
                ) : (
                  <>
                    <Lock className="h-3.5 w-3.5" aria-hidden="true" />
                    开启紧急封网
                  </>
                )}
              </button>
            </div>
          )}
        </div>
      </section>

      {/* 2. Change Calendar Section */}
      <section className="kd-surface space-y-4 rounded-xl p-5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 className="flex items-center gap-2 text-sm font-semibold tracking-tight text-white">
              <Calendar className="h-4 w-4 text-sky-400" aria-hidden="true" />
              变更日历（{toDateParam(weekDays[0])} ~ {toDateParam(weekDays[6])}）
            </h2>
            <p className="mt-0.5 text-xs text-slate-400">
              叠加呈现定时封网窗口、带计划时间窗口的工单变更与已发生的生产发布记录。
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {/* Week Navigator */}
            <div className="inline-flex items-center rounded-lg border border-slate-800 bg-slate-900/70 p-0.5">
              <button
                type="button"
                aria-label="上一周"
                onClick={() => {
                  const prev = new Date(weekStart);
                  prev.setDate(prev.getDate() - 7);
                  setWeekStart(prev);
                }}
                className="inline-flex h-7 w-7 items-center justify-center rounded-md text-slate-300 hover:bg-slate-800 hover:text-white"
              >
                <ChevronLeft className="h-4 w-4" aria-hidden="true" />
              </button>
              <button
                type="button"
                onClick={() => setWeekStart(getMondayOfWeek(new Date()))}
                className="h-7 px-2.5 text-xs font-medium text-slate-300 hover:text-white"
              >
                本周
              </button>
              <button
                type="button"
                aria-label="下一周"
                onClick={() => {
                  const next = new Date(weekStart);
                  next.setDate(next.getDate() + 7);
                  setWeekStart(next);
                }}
                className="inline-flex h-7 w-7 items-center justify-center rounded-md text-slate-300 hover:bg-slate-800 hover:text-white"
              >
                <ChevronRight className="h-4 w-4" aria-hidden="true" />
              </button>
            </div>

            {/* Week / List View Switcher */}
            <div className="inline-flex items-center gap-0.5 rounded-lg border border-slate-800 bg-slate-900/70 p-0.5">
              <button
                type="button"
                onClick={() => setCalView("week")}
                className={`inline-flex h-7 items-center gap-1 rounded-md px-2.5 text-xs font-medium transition ${
                  calView === "week" ? "bg-slate-800 text-white" : "text-slate-400 hover:text-white"
                }`}
              >
                <Calendar className="h-3.5 w-3.5" aria-hidden="true" />
                周视图
              </button>
              <button
                type="button"
                onClick={() => setCalView("list")}
                className={`inline-flex h-7 items-center gap-1 rounded-md px-2.5 text-xs font-medium transition ${
                  calView === "list" ? "bg-slate-800 text-white" : "text-slate-400 hover:text-white"
                }`}
              >
                <List className="h-3.5 w-3.5" aria-hidden="true" />
                时间轴列表
              </button>
            </div>
          </div>
        </div>

        {/* Summary KPI Strip + Type Filter */}
        <div className="flex flex-wrap items-center justify-between gap-3 border-y border-slate-800 py-3">
          <div className="flex flex-wrap items-center gap-4 text-xs">
            <span className="text-slate-400">
              本周总计{" "}
              <strong className="kd-num font-mono text-white">
                {calendar?.summary?.total ?? 0}
              </strong>
            </span>
            <span className="inline-flex items-center gap-1.5 text-rose-300">
              <Snowflake className="h-3.5 w-3.5" aria-hidden="true" />
              定时封网{" "}
              <strong className="kd-num font-mono">
                {calendar?.summary?.freeze_window_count ?? 0}
              </strong>
            </span>
            <span className="inline-flex items-center gap-1.5 text-sky-300">
              <Clock className="h-3.5 w-3.5" aria-hidden="true" />
              计划变更{" "}
              <strong className="kd-num font-mono">
                {calendar?.summary?.planned_workflow_count ?? 0}
              </strong>
            </span>
            <span className="inline-flex items-center gap-1.5 text-emerald-300">
              <Rocket className="h-3.5 w-3.5" aria-hidden="true" />
              生产发布{" "}
              <strong className="kd-num font-mono">
                {calendar?.summary?.prod_release_count ?? 0}
              </strong>
            </span>
          </div>

          <div className="flex flex-wrap items-center gap-1">
            {[
              ["all", "全部"],
              ["freeze_window", "封网窗口"],
              ["planned_workflow", "计划变更"],
              ["prod_release", "生产发布"],
            ].map(([k, label]) => (
              <button
                key={k}
                type="button"
                onClick={() => setTypeFilter(k)}
                className={`rounded-md border px-2.5 py-1 text-[11px] font-medium transition ${
                  typeFilter === k
                    ? "border-sky-500/40 bg-sky-500/15 text-sky-300"
                    : "border-slate-800 bg-slate-900/60 text-slate-400 hover:text-white"
                }`}
              >
                {label}
              </button>
            ))}
          </div>
        </div>

        <LoadState error={calendarState.error} loaded={!!calendarState.data} />

        {calendarState.data && calView === "week" ? (
          <div className="grid gap-2.5 md:grid-cols-7">
            {weekDays.map((day, idx) => {
              const key = toDateParam(day);
              const isToday = key === todayKey;
              const dayEvents = filteredEvents.filter((ev) => eventOverlapsDay(ev, day));
              const hasFreeze = dayEvents.some((ev) => ev.type === "freeze_window");

              return (
                <div
                  key={key}
                  className={`flex min-h-[176px] flex-col rounded-xl border p-2.5 ${
                    isToday
                      ? "border-sky-500/50 bg-sky-500/[0.05]"
                      : hasFreeze
                      ? "border-rose-500/30 bg-rose-500/[0.03]"
                      : "border-slate-800 bg-slate-900/30"
                  }`}
                >
                  <div className="mb-2 flex items-center justify-between border-b border-slate-800/80 pb-1.5">
                    <span className="text-[11px] font-medium text-slate-400">
                      {WEEKDAY_LABELS[idx]}
                    </span>
                    <span
                      className={`rounded px-1.5 py-0.5 font-mono text-[11px] font-semibold ${
                        isToday ? "bg-sky-500 text-white" : "text-slate-200"
                      }`}
                    >
                      {day.getMonth() + 1}/{day.getDate()}
                    </span>
                  </div>

                  <div className="flex-1 space-y-1.5">
                    {dayEvents.length === 0 ? (
                      <p className="pt-4 text-center text-[10px] text-slate-500">无变更安排</p>
                    ) : (
                      dayEvents.map((ev) => <CalendarEventPill key={`${key}-${ev.id}`} event={ev} />)
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        ) : calendarState.data ? (
          filteredEvents.length === 0 ? (
            <div className="py-10 text-center text-xs text-slate-400">
              当前周期内暂无匹配的变更或封网事件。
            </div>
          ) : (
            <div className="overflow-x-auto rounded-xl border border-slate-800">
              <table className="w-full text-left text-xs">
                <thead>
                  <tr className="border-b border-slate-800 bg-slate-900/40 text-[11px] text-slate-400">
                    <th className="px-3.5 py-2.5">类型</th>
                    <th className="px-3.5 py-2.5">事件标题</th>
                    <th className="px-3.5 py-2.5">环境</th>
                    <th className="px-3.5 py-2.5">时间范围</th>
                    <th className="px-3.5 py-2.5">负责人/发起人</th>
                    <th className="px-3.5 py-2.5">状态</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-800">
                  {filteredEvents.map((ev) => {
                    const meta = EVENT_TYPE_META[ev.type] || EVENT_TYPE_META.planned_workflow;
                    const ticketId =
                      ev.type === "planned_workflow" && ev.meta?.instance_id
                        ? String(ev.meta.instance_id)
                        : null;
                    return (
                      <tr key={ev.id} className="hover:bg-slate-800/30">
                        <td className="px-3.5 py-2.5">
                          <span className={`rounded border px-2 py-0.5 text-[10px] font-medium ${meta.badgeCls}`}>
                            {meta.label}
                          </span>
                        </td>
                        <td className="px-3.5 py-2.5 font-medium text-white">
                          {ticketId ? (
                            <Link
                              href={`/itsm/tickets/${ticketId}`}
                              className="text-sky-400 hover:text-sky-300"
                            >
                              {ev.title}
                            </Link>
                          ) : (
                            ev.title
                          )}
                          {ev.description && (
                            <div className="mt-0.5 text-[11px] font-normal text-slate-400">
                              {ev.description}
                            </div>
                          )}
                        </td>
                        <td className="px-3.5 py-2.5 font-mono text-slate-300">
                          {ev.environment || "—"}
                        </td>
                        <td className="px-3.5 py-2.5 font-mono text-[11px] text-slate-300">
                          {formatDateTime(ev.start_at)} ~ {formatDateTime(ev.end_at)}
                        </td>
                        <td className="px-3.5 py-2.5 text-slate-300">{ev.actor || "—"}</td>
                        <td className="px-3.5 py-2.5">
                          <StatusBadge status={ev.status} />
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )
        ) : null}
      </section>

      {/* 3. Timed Freeze Windows Management CRUD */}
      <section className="kd-surface overflow-hidden rounded-xl">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-800 px-5 py-3.5">
          <div>
            <h2 className="text-sm font-semibold tracking-tight text-white">
              定时封网窗口管理 ({windows.length})
            </h2>
            <p className="mt-0.5 text-xs text-slate-400">
              针对大促、节假日或核心发布窗口预设环境级自动封网时段，到达起止时间自动生效与解除。
            </p>
          </div>
          {canManage && (
            <button type="button" onClick={openCreateWindow} className={secondaryClass}>
              <Plus className="h-3.5 w-3.5" aria-hidden="true" />
              添加窗口
            </button>
          )}
        </div>

        <LoadState error={windowsState.error} loaded={!!windowsState.data} />

        {windowsState.data && windows.length === 0 && (
          <div className="py-10 text-center text-xs text-slate-400">
            暂未配置定时封网窗口，点击上方「新建定时封网窗口」预设保障期封网计划。
          </div>
        )}

        {windows.length > 0 && (
          <div className="divide-y divide-slate-800">
            {windows.map((win) => (
              <div
                key={win.id}
                className="flex flex-wrap items-center justify-between gap-4 px-5 py-4 transition hover:bg-slate-800/25"
              >
                <div className="min-w-0 space-y-1.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-[13px] font-semibold text-white">{win.name}</span>
                    {win.active_now ? (
                      <span className="inline-flex items-center gap-1 rounded-full border border-rose-500/35 bg-rose-500/15 px-2 py-0.5 text-[10px] font-semibold text-rose-300">
                        <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-rose-400" />
                        当前生效中
                      </span>
                    ) : win.enabled ? (
                      <span className="rounded-full border border-sky-500/30 bg-sky-500/10 px-2 py-0.5 text-[10px] font-medium text-sky-300">
                        已排期
                      </span>
                    ) : (
                      <span className="rounded-full border border-slate-700 bg-slate-800 px-2 py-0.5 text-[10px] text-slate-400">
                        已停用
                      </span>
                    )}
                    {win.allow_emergency_rollback && (
                      <span className="inline-flex items-center gap-1 rounded border border-emerald-500/25 bg-emerald-500/10 px-1.5 py-0.5 text-[10px] text-emerald-300">
                        <ShieldAlert className="h-3 w-3" aria-hidden="true" />
                        紧急回滚放行
                      </span>
                    )}
                  </div>
                  <div className="flex flex-wrap items-center gap-3 text-xs text-slate-400">
                    <span className="font-mono text-[11px] text-slate-200">
                      {formatDateTime(win.start_at)} ~ {formatDateTime(win.end_at)}
                    </span>
                    <div className="flex items-center gap-1">
                      {(win.environments || []).map((env) => (
                        <span
                          key={env}
                          className="rounded border border-slate-700 bg-slate-900 px-1.5 py-0.5 font-mono text-[10px] text-slate-300"
                        >
                          {env}
                        </span>
                      ))}
                    </div>
                    {win.reason && <span className="truncate text-slate-400">原因：{win.reason}</span>}
                  </div>
                </div>

                {canManage && (
                  <div className="flex items-center gap-1.5">
                    <button
                      type="button"
                      onClick={() => openEditWindow(win)}
                      className="inline-flex h-7 items-center gap-1 rounded-md border border-slate-700 px-2.5 text-[11px] text-slate-300 hover:bg-slate-800 hover:text-white"
                    >
                      <Edit3 className="h-3 w-3" aria-hidden="true" />
                      编辑
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleDeleteWindow(win)}
                      className="inline-flex h-7 items-center gap-1 rounded-md border border-rose-500/30 bg-rose-500/10 px-2.5 text-[11px] text-rose-300 hover:bg-rose-500/20"
                    >
                      <Trash2 className="h-3 w-3" aria-hidden="true" />
                      删除
                    </button>
                  </div>
                )}
              </div>
            ))}
          </div>
        )}
      </section>

      {/* 4. Recent Freeze Audit Records */}
      <section className="kd-surface rounded-xl p-5">
        <h2 className="mb-3 text-sm font-semibold tracking-tight text-white">近期封网操作审计</h2>
        {freezeLogs.length === 0 ? (
          <p className="text-xs text-slate-400">暂无近期封网审计记录。</p>
        ) : (
          <div className="divide-y divide-slate-800 text-xs">
            {freezeLogs.map((log) => (
              <div key={log.id} className="flex flex-wrap items-center justify-between gap-2 py-2.5">
                <div className="text-slate-300">
                  <strong className="font-medium text-white">{log.actor}</strong> · {log.detail}
                </div>
                <span className="font-mono text-[11px] text-slate-500">
                  {formatDateTime(log.created_at)}
                </span>
              </div>
            ))}
          </div>
        )}
      </section>

      {/* Create / Edit Timed Freeze Window Modal */}
      {editingWin && (
        <Modal
          title={editingWin === "new" ? "新建定时封网窗口" : "编辑定时封网窗口"}
          description="配置环境级定时封网时段，封网生效期间经过封网门禁节点的变更单将自动挂起。"
          size="lg"
          busy={wBusy}
          onClose={() => setEditingWin(null)}
        >
          <form onSubmit={handleSaveWindow} className="space-y-4 p-5 text-xs">
            <label className="block font-medium text-slate-400">
              窗口名称 <span className="text-rose-400">*</span>
              <input
                required
                className={fieldClass}
                placeholder="例如：春节核心业务封网保障期"
                value={wName}
                onChange={(e) => setWName(e.target.value)}
              />
            </label>

            <div>
              <span className="font-medium text-slate-400">受影响环境</span>
              <div className="mt-1.5 flex flex-wrap gap-2">
                {ENV_OPTIONS.map((env) => {
                  const selected = wEnvs.includes(env);
                  return (
                    <button
                      key={env}
                      type="button"
                      onClick={() =>
                        setWEnvs((prev) =>
                          prev.includes(env)
                            ? prev.length > 1
                              ? prev.filter((e) => e !== env)
                              : prev
                            : [...prev, env],
                        )
                      }
                      className={`rounded-lg border px-3 py-1.5 font-mono text-xs font-medium transition ${
                        selected
                          ? "border-sky-500/45 bg-sky-500/15 text-sky-300"
                          : "border-slate-800 bg-slate-900/60 text-slate-400 hover:text-white"
                      }`}
                    >
                      {env}
                    </button>
                  );
                })}
              </div>
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <label className="block font-medium text-slate-400">
                开始时间 <span className="text-rose-400">*</span>
                <input
                  required
                  type="datetime-local"
                  className={`${fieldClass} font-mono`}
                  value={wStart}
                  onChange={(e) => setWStart(e.target.value)}
                />
              </label>
              <label className="block font-medium text-slate-400">
                结束时间 <span className="text-rose-400">*</span>
                <input
                  required
                  type="datetime-local"
                  className={`${fieldClass} font-mono`}
                  value={wEnd}
                  onChange={(e) => setWEnd(e.target.value)}
                />
              </label>
            </div>

            <label className="block font-medium text-slate-400">
              封网原因与说明
              <textarea
                rows={2}
                className={fieldClass}
                placeholder="说明保障范围、豁免联系人或注意事项…"
                value={wReason}
                onChange={(e) => setWReason(e.target.value)}
              />
            </label>

            <div className="flex flex-wrap gap-5 pt-1 text-slate-300">
              <label className="inline-flex items-center gap-2">
                <input
                  type="checkbox"
                  checked={wEnabled}
                  onChange={(e) => setWEnabled(e.target.checked)}
                  className="h-3.5 w-3.5 accent-blue-600"
                />
                启用该封网窗口
              </label>
              <label className="inline-flex items-center gap-2">
                <input
                  type="checkbox"
                  checked={wAllowRollback}
                  onChange={(e) => setWAllowRollback(e.target.checked)}
                  className="h-3.5 w-3.5 accent-blue-600"
                />
                允许紧急回滚白名单放行
              </label>
            </div>

            {wError && (
              <p role="alert" className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-rose-300">
                {wError}
              </p>
            )}

            <div className="flex justify-end gap-2 border-t border-slate-800 pt-4">
              <button type="button" disabled={wBusy} onClick={() => setEditingWin(null)} className={secondaryClass}>
                取消
              </button>
              <button type="submit" disabled={wBusy} className={primaryClass}>
                {wBusy ? "保存中…" : editingWin === "new" ? "创建窗口" : "保存修改"}
              </button>
            </div>
          </form>
        </Modal>
      )}
    </div>
  );
}

function CalendarEventPill({ event }: { event: CalendarEvent }) {
  const meta = EVENT_TYPE_META[event.type] || EVENT_TYPE_META.planned_workflow;
  const ticketId =
    event.type === "planned_workflow" && event.meta?.instance_id
      ? String(event.meta.instance_id)
      : null;

  const content = (
    <div
      title={`${meta.label}：${event.title} (${formatDateTime(event.start_at)} ~ ${formatDateTime(event.end_at)})`}
      className={`rounded-lg border px-2 py-1.5 text-[11px] transition ${meta.chipCls}`}
    >
      <div className="truncate font-medium">{event.title}</div>
      <div className="mt-0.5 flex items-center justify-between gap-1 font-mono text-[10px] opacity-80">
        <span>{event.environment || meta.label}</span>
        <span>{formatDateTime(event.start_at).slice(11, 16)}</span>
      </div>
    </div>
  );

  if (ticketId) {
    return (
      <Link href={`/itsm/tickets/${ticketId}`} className="block">
        {content}
      </Link>
    );
  }
  return content;
}
