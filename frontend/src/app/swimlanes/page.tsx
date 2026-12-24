"use client";
import { useConfirm } from "@/components/ui/ConfirmDialog";

import { useToast } from "@/components/ui/Toast";
import type { LaneRouting } from "@/lib/types";
import { apiFetch, rbacRequest } from "@/lib/api";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import {
  AlertCircle,
  ArrowRight,
  Check,
  Clock,
  Copy,
  GitBranch,
  GitFork,
  Globe,
  Layers,
  Loader2,
  Plus,
  Rocket,
  Trash2,
} from "lucide-react";
import {
  API_BASE,
  AppSummary,
  EnvironmentTemplate,
  Swimlane,
} from "@/lib/types";
import { useGovernance } from "@/components/UserContext";

function RoutingBadge({ routing }: { routing: LaneRouting }) {
  const ingress = routing.routing_mode === "ingress_header";
  return (
    <span title={routing.routing_note} className={`inline-block rounded px-2 py-0.5 text-[11px] ${ingress ? "bg-emerald-500/15 text-emerald-300" : "bg-slate-800 text-slate-300"}`}>
      {ingress ? "Ingress Header 染色已生效" : routing.routing_mode === "service_only" ? "仅 Service 内网" : "路由状态未知"}
      {routing.ingress_name && ` · ${routing.ingress_name}`}
    </span>
  );
}

function remainingTTL(expiresAt: string, now: number) {
  const remaining = Date.parse(expiresAt) - now;
  if (!Number.isFinite(remaining)) return "有效期未知";
  if (remaining <= 0) return "已到期";
  const minutes = Math.ceil(remaining / 60000);
  return `剩余 ${Math.floor(minutes / 1440)} 天 ${Math.floor(minutes / 60) % 24} 小时 ${minutes % 60} 分`;
}

export default function SwimlanesPage() {
  const confirm = useConfirm();
  const { actorHeaders, runtimeStatus, refreshGovernance } = useGovernance();

  const { toast, notify } = useToast();
  const [now, setNow] = useState(() => Date.now());
  const [extending, setExtending] = useState(false);
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, []);
  const [swimlanes, setSwimlanes] = useState<Swimlane[]>([]);
  const [apps, setApps] = useState<AppSummary[]>([]);
  const [allowedEnvs, setAllowedEnvs] = useState<EnvironmentTemplate[]>([]);
  const [selectedCode, setSelectedCode] = useState<string>("");

  const [showCreate, setShowCreate] = useState(false);
  const [newCode, setNewCode] = useState("");
  const [newName, setNewName] = useState("");
  const [newDesc, setNewDesc] = useState("");
  const [newBaseEnv, setNewBaseEnv] = useState("dev");
  const [newTTL, setNewTTL] = useState(7);

  // Deploy incremental service to selected lane
  const [depAppCode, setDepAppCode] = useState("");
  const [depBranch, setDepBranch] = useState("");
  const [depImage, setDepImage] = useState("");
  const [depLiveK8s, setDepLiveK8s] = useState(false);
  const [deploying, setDeploying] = useState(false);

  const [copiedHeader, setCopiedHeader] = useState(false);
  const [feedback, setFeedback] = useState<{ type: "ok" | "err"; text: string } | null>(null);

  async function extendLane(code: string) {
    setExtending(true);
    try {
      await rbacRequest<Swimlane>(`swimlanes/${encodeURIComponent(code)}/extend`, "POST", { extend_days: 7 });
      notify("泳道已续期 7 天");
      await loadAll();
    } catch (err) {
      notify(err instanceof Error ? err.message : "续期失败", "error");
    } finally {
      setExtending(false);
    }
  }

  const loadAll = useCallback(async () => {
    try {
      const [lRes, aRes, eRes] = await Promise.all([
        apiFetch(`${API_BASE}/swimlanes`).then((r) => r.json()),
        apiFetch(`${API_BASE}/apps`).then((r) => r.json()),
        apiFetch(`${API_BASE}/environments/catalog`).then((r) => r.json()),
      ]);
      const lanes: Swimlane[] = lRes.swimlanes || [];
      setSwimlanes(lanes);
      const appList: AppSummary[] = aRes.apps || [];
      setApps(appList);
      if (appList[0]) {
        setDepAppCode((prev) => prev || appList[0].code);
      }
      const envList: EnvironmentTemplate[] = (eRes.environments || []).filter(
        (e: EnvironmentTemplate) => e.allow_swimlane
      );
      setAllowedEnvs(envList);
      if (envList[0]) {
        setNewBaseEnv((prev) => (envList.some((e) => e.code === prev) ? prev : envList[0].code));
      }
      setSelectedCode((prev) =>
        lanes.some((l) => l.code === prev) ? prev : lanes[0]?.code || ""
      );
    } catch {
      // ignore
    }
  }, []);

  useEffect(() => {
    loadAll();
  }, [loadAll]);

  const activeLane =
    swimlanes.find((l) => l.code === selectedCode) || swimlanes[0] || null;

  const handleCreateLane = async (e: React.FormEvent) => {
    e.preventDefault();
    setFeedback(null);
    const res = await apiFetch(`${API_BASE}/swimlanes`, {
      method: "POST",
      headers: { "Content-Type": "application/json", ...actorHeaders() },
      body: JSON.stringify({
        code: newCode,
        name: newName,
        description: newDesc,
        base_env: newBaseEnv,
        ttl_days: newTTL,
      }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setFeedback({ type: "err", text: data.error || "创建特性泳道失败" });
      return;
    }
    setShowCreate(false);
    setSelectedCode(data.code);
    setFeedback({ type: "ok", text: `特性泳道「${data.name} (${data.code})」已就绪！` });
    await Promise.all([loadAll(), refreshGovernance()]);
  };

  const handleDeployToLane = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!activeLane) return;
    setDeploying(true);
    setFeedback(null);
    try {
      const res = await apiFetch(
        `${API_BASE}/swimlanes/${encodeURIComponent(activeLane.code)}/deploy`,
        {
          method: "POST",
          headers: { "Content-Type": "application/json", ...actorHeaders() },
          body: JSON.stringify({
            app_code: depAppCode,
            branch: depBranch,
            image: depImage,
            live_k8s: depLiveK8s,
          }),
        }
      );
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setFeedback({ type: "err", text: data.error || "部署至泳道失败" });
        return;
      }
      setFeedback({
        type: "ok",
        text: `已将 ${depAppCode} 部署至泳道 ${activeLane.code}（${depLiveK8s ? "真实 K8s Pod 已拉起" : "路由已更新"}）`,
      });
      await Promise.all([loadAll(), refreshGovernance()]);
    } finally {
      setDeploying(false);
    }
  };

  const handleDeleteLane = async (laneCode: string, target: string) => {
    if (!await confirm({ title: "销毁泳道", target, warning: "此操作将销毁该泳道及其关联的环境。" })) return;
    setFeedback(null);
    const res = await apiFetch(`${API_BASE}/swimlanes/${encodeURIComponent(laneCode)}`, {
      method: "DELETE",
      headers: actorHeaders(),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      setFeedback({ type: "err", text: data.error || "销毁泳道失败" });
      return;
    }
    setFeedback({ type: "ok", text: `已销毁泳道 ${laneCode} 并回收其全部增量实例` });
    await Promise.all([loadAll(), refreshGovernance()]);
  };

  const handleCopyHeader = async () => {
    if (!activeLane) return;
    await navigator.clipboard.writeText(`${activeLane.header_key}: ${activeLane.header_value}`);
    setCopiedHeader(true);
    setTimeout(() => setCopiedHeader(false), 1600);
  };

  return (
    <div className="space-y-5">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-white">
            研发特性泳道 (Swimlanes)
          </h1>
          <p className="mt-1 text-xs text-slate-400">
            多需求并行开发互不覆盖：只部署改动的那 1–2 个服务，未改动服务自动复用共享基线（base），省 99% 测试集群算力。
          </p>
        </div>
        <button
          onClick={() => setShowCreate((v) => !v)}
          className="inline-flex items-center gap-1.5 rounded-xl bg-sky-500 px-4 py-2 text-xs font-semibold text-white hover:bg-sky-400"
        >
          <Plus className="h-4 w-4" />
          新建特性泳道
        </button>
      </div>

      {feedback && (
        <div
          className={`flex items-center gap-2 rounded-xl border px-4 py-3 text-xs ${
            feedback.type === "ok"
              ? "border-emerald-500/40 bg-emerald-500/10 text-emerald-300"
              : "border-rose-500/40 bg-rose-500/10 text-rose-200"
          }`}
        >
          <AlertCircle className="h-4 w-4 shrink-0" />
          {feedback.text}
        </div>
      )}

      {/* Create Swimlane Form */}
      {showCreate && (
        <form
          onSubmit={handleCreateLane}
          className="grid gap-4 rounded-2xl border border-sky-500/40 bg-[#0f1629] p-5 sm:grid-cols-2"
        >
          <div>
            <label className="mb-1 block text-xs text-slate-300">
              泳道英文标识（自动带 lane- 前缀）
            </label>
            <input
              value={newCode}
              onChange={(e) => setNewCode(e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, ""))}
              className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-sky-300"
              placeholder="例如：promo"
            />
          </div>
          <div>
            <label className="mb-1 block text-xs text-slate-300">需求名称</label>
            <input
              value={newName}
              placeholder="双12满减促销需求"
              onChange={(e) => setNewName(e.target.value)}
              className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
            />
          </div>
          <div>
            <label className="mb-1 block text-xs text-slate-300">
              归属基准环境（仅运维开放泳道的环境可选）
            </label>
            <select
              value={newBaseEnv}
              onChange={(e) => setNewBaseEnv(e.target.value)}
              className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
            >
              {allowedEnvs.map((e) => (
                <option key={e.code} value={e.code}>
                  {e.name} ({e.code} · {e.cluster})
                </option>
              ))}
            </select>
          </div>
          <div>
            <label className="mb-1 block text-xs text-slate-300">
              自动回收 TTL（到期自动销毁防僵尸容器）
            </label>
            <select
              value={newTTL}
              onChange={(e) => setNewTTL(Number(e.target.value))}
              className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
            >
              <option value={3}>3 天后自动回收</option>
              <option value={7}>7 天后自动回收（推荐）</option>
              <option value={14}>14 天后自动回收</option>
            </select>
          </div>
          <div className="sm:col-span-2">
            <label className="mb-1 block text-xs text-slate-300">需求说明</label>
            <input
              value={newDesc}
              placeholder="并行修改订单计价与前端展示，不影响其他团队联调"
              onChange={(e) => setNewDesc(e.target.value)}
              className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
            />
          </div>
          <div className="flex justify-end gap-2 sm:col-span-2">
            <button
              type="button"
              onClick={() => setShowCreate(false)}
              className="rounded-lg border border-slate-700 px-4 py-1.5 text-xs text-slate-300"
            >
              取消
            </button>
            <button
              type="submit"
              className="rounded-lg bg-emerald-500 px-4 py-1.5 text-xs font-semibold text-slate-950"
            >
              创建特性泳道
            </button>
          </div>
        </form>
      )}

      {/* Main Split: Left Lane List + Right Lane Routing & Incremental Deploy */}
      <div className="grid gap-5 lg:grid-cols-12">
        {/* Left: Swimlanes List */}
        <div className="space-y-2.5 lg:col-span-4">
          <div className="flex items-center justify-between px-1 text-xs font-semibold text-slate-400">
            <span>活跃特性泳道 ({swimlanes.length})</span>
            <span className="font-normal text-[11px]">共享 base 基线</span>
          </div>

          {swimlanes.length === 0 ? (
            <div className="rounded-2xl border border-dashed border-slate-800 bg-[#0f1629] py-12 text-center text-xs text-slate-500">
              暂无特性泳道，点击右上角「新建特性泳道」开始并行开发。
            </div>
          ) : (
            swimlanes.map((lane) => {
              const selected = activeLane?.code === lane.code;
              return (
                <button
                  key={lane.code}
                  onClick={() => setSelectedCode(lane.code)}
                  className={`w-full rounded-2xl border p-4 text-left transition ${
                    selected
                      ? "border-sky-500 bg-sky-500/10"
                      : "border-slate-800 bg-[#0f1629] hover:border-slate-700"
                  }`}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-sm font-semibold text-white">{lane.name}</span>
                    <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-sky-300">
                      {lane.base_env}
                    </span>
                  </div>
                  <div className="mt-1 font-mono text-xs text-emerald-300">{lane.code}</div>
                  <div className="mt-2.5 flex items-center justify-between text-[11px] text-slate-400">
                    <span>
                      已部署 <strong className="text-white">{lane.services.length}</strong> 个增量服务
                    </span>
                    <span className="inline-flex items-center gap-1">
                      <Clock className="h-3 w-3" />
                      {remainingTTL(lane.expires_at, now)} · {lane.owner}
                    </span>
                  </div>
                  <RoutingBadge routing={lane.routing_mode ? lane : (
                    lane.services.find((service) => service.routing_mode === "ingress_header") ??
                    lane.services.find((service) => service.routing_mode === "service_only") ?? lane
                  )} />
                </button>
              );
            })
          )}
        </div>

        {/* Right: Active Swimlane Detail + Visual Routing Topology */}
        <div className="space-y-5 lg:col-span-8">
          {toast}
          {activeLane && <button type="button" disabled={extending} onClick={() => extendLane(activeLane.code)}
            className="rounded-lg bg-sky-600 px-3 py-2 text-xs text-white disabled:opacity-50">
            续期 +7 天
          </button>}
          {!activeLane ? (
            <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-12 text-center text-xs text-slate-400">
              请从左侧选择一条特性泳道查看流量染色路由。
            </div>
          ) : (
            <>
              {/* Lane Summary & Header Staining */}
              <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div>
                    <div className="flex flex-wrap items-center gap-2">
                      <GitFork className="h-4 w-4 text-emerald-400" />
                      <h2 className="text-lg font-semibold text-white">{activeLane.name}</h2>
                      <span className="rounded bg-emerald-500/15 px-2 py-0.5 font-mono text-xs text-emerald-300">
                        {activeLane.code}
                      </span>
                      <span className="rounded bg-slate-800 px-2 py-0.5 text-xs text-slate-300">
                        基线：{activeLane.base_env}
                      </span>
                    </div>
                    <p className="mt-1.5 text-xs text-slate-400">{activeLane.description}</p>
                  </div>
                  <button
                    onClick={() => handleDeleteLane(activeLane.code, activeLane.name)}
                    className="inline-flex items-center gap-1 rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-1.5 text-xs font-medium text-rose-300 hover:bg-rose-500/20"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                    一键销毁泳道
                  </button>
                </div>

                {/* Staining Entrypoint Bar */}
                <div className="mt-4 grid gap-3 rounded-xl border border-slate-800 bg-slate-900/60 p-3.5 text-xs sm:grid-cols-2">
                  <div className="flex items-center justify-between gap-2">
                    <div>
                      <div className="text-[10px] text-slate-500">方式 1 · 请求头染色（全链路透传）</div>
                      <div className="mt-0.5 font-mono text-sky-300">
                        {activeLane.header_key}: {activeLane.header_value}
                      </div>
                    </div>
                    <button
                      onClick={handleCopyHeader}
                      className="rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-[11px] text-slate-300 hover:text-white"
                    >
                      {copiedHeader ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
                    </button>
                  </div>
                  <div>
                    <div className="text-[10px] text-slate-500">方式 2 · 专属泳道测试域名</div>
                    <div className="mt-0.5 inline-flex items-center gap-1 font-mono text-emerald-300">
                      <Globe className="h-3.5 w-3.5" />
                      https://{activeLane.preview_host}
                    </div>
                  </div>
                </div>
              </div>

              {/* Visual Traffic Routing Topology (Lane Hit vs Base Fallback) */}
              <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
                <div className="mb-4 flex items-center justify-between">
                  <div className="flex items-center gap-2 text-sm font-semibold text-white">
                    <Layers className="h-4 w-4 text-sky-400" />
                    流量染色路由拓扑（命中泳道 vs 自动回落基线）
                  </div>
                  <span className="text-[11px] text-slate-400">
                    仅 {activeLane.services.length}/{apps.length} 个服务需额外副本
                  </span>
                </div>

                <div className="flex flex-wrap items-center gap-3">
                  {/* Entry Node */}
                  <div className="rounded-xl border border-sky-500/40 bg-sky-500/10 px-3.5 py-3 text-xs">
                    <div className="font-semibold text-sky-300">染色测试流量</div>
                    <div className="mt-1 font-mono text-[10px] text-slate-300">
                      {activeLane.header_key}: {activeLane.header_value}
                    </div>
                  </div>

                  <ArrowRight className="h-4 w-4 shrink-0 text-slate-500" />

                  {/* All Apps Routing Matrix */}
                  <div className="grid flex-1 gap-2.5 sm:grid-cols-3">
                    {apps.map((app) => {
                      const laneSvc = activeLane.services.find((s) => s.app_code === app.code);
                      return (
                        <div
                          key={app.code}
                          className={`rounded-xl border p-3 text-xs ${
                            laneSvc
                              ? "border-emerald-500/50 bg-emerald-500/10"
                              : "border-slate-800 bg-slate-900/50"
                          }`}
                        >
                          <div className="flex items-center justify-between gap-1">
                            <Link
                              href={`/apps/${app.code}`}
                              className="font-semibold text-white hover:text-sky-300"
                            >
                              {app.name}
                            </Link>
                            <span
                              className={`rounded px-1.5 py-0.5 text-[10px] font-medium ${
                                laneSvc
                                  ? "bg-emerald-500/20 text-emerald-300"
                                  : "bg-slate-800 text-slate-400"
                              }`}
                            >
                              {laneSvc ? <RoutingBadge routing={laneSvc} /> : "回落 base"}
                            </span>
                          </div>
                          {laneSvc ? (
                            <div className="mt-1.5 space-y-0.5 font-mono text-[10px]">
                              <div className="truncate text-emerald-300">
                                {laneSvc.workload_name}
                              </div>
                              <div className="flex items-center gap-1 text-slate-400">
                                <GitBranch className="h-3 w-3" /> {laneSvc.branch}
                              </div>
                            </div>
                          ) : (
                            <div className="mt-1.5 text-[11px] text-slate-500">
                              未改动 · 自动路由至共享 {activeLane.base_env} 基线实例
                            </div>
                          )}
                        </div>
                      );
                    })}
                  </div>
                </div>
              </div>

              {/* Incremental Deploy Form */}
              <form
                onSubmit={handleDeployToLane}
                className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5"
              >
                <div className="mb-3 text-sm font-semibold text-white">
                  向泳道「{activeLane.code}」部署增量服务
                </div>
                <div className="grid gap-3 sm:grid-cols-3">
                  <div>
                    <label className="mb-1 block text-[11px] text-slate-400">选择改动的应用</label>
                    <select
                      value={depAppCode}
                      onChange={(e) => setDepAppCode(e.target.value)}
                      className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                    >
                      {apps.map((a) => (
                        <option key={a.code} value={a.code}>
                          {a.name} ({a.code})
                        </option>
                      ))}
                    </select>
                  </div>
                  <div>
                    <label className="mb-1 block text-[11px] text-slate-400">特性分支</label>
                    <input
                      value={depBranch}
                      placeholder="feat/promo"
                      onChange={(e) => setDepBranch(e.target.value)}
                      className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-[11px] text-slate-400">目标镜像</label>
                    <input
                      value={depImage}
                      placeholder="nginx:1.27-alpine"
                      onChange={(e) => setDepImage(e.target.value)}
                      className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-emerald-300"
                    />
                  </div>
                </div>

                <div className="mt-3.5 flex flex-wrap items-center justify-between gap-3">
                  <label className="inline-flex cursor-pointer items-center gap-2 text-xs text-slate-300">
                    <input
                      type="checkbox"
                      disabled={!runtimeStatus?.k8s_connected}
                      checked={depLiveK8s}
                      onChange={(e) => setDepLiveK8s(e.target.checked)}
                      className="h-4 w-4 accent-emerald-500"
                    />
                    同时在目标 K8s 集群拉起真实独立 Deployment（{depAppCode}-{activeLane.code}）
                  </label>

                  <button
                    type="submit"
                    disabled={deploying}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-emerald-400 disabled:opacity-50"
                  >
                    {deploying ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Rocket className="h-3.5 w-3.5" />
                    )}
                    {deploying ? "正在部署..." : "部署到此泳道"}
                  </button>
                </div>
              </form>
            </>
          )}
        </div>
      </div>
    </div>
  );
}
