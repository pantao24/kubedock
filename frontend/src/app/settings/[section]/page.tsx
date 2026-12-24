"use client";

import { apiFetch } from "@/lib/api";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import {
  AlertCircle,
  Bell,
  CheckCircle2,
  GitBranch,
  GitFork,
  Layers,
  Package,
  Plus,
  Send,
  Server,
  ShieldCheck,
  Trash2,
  Wifi,
} from "lucide-react";
import {
  API_BASE,
  ClusterConfig,
  EnvironmentTemplate,
  GitCredential,
  NotificationChannel,
  RegistryConfig,
  RegistryTagInfo,
  STRATEGY_META,
  Strategy,
  TestResult,
} from "@/lib/types";
import { useGovernance } from "@/components/UserContext";

const TABS = [
  { id: "environments", label: "标准环境目录 (SRE)", icon: Layers },
  { id: "clusters", label: "K8s 集群管理", icon: Server },
  { id: "registries", label: "镜像仓库 (OCI V2)", icon: Package },
  { id: "git", label: "Git 凭据与 Webhook", icon: GitBranch },
  { id: "notifications", label: "消息通知渠道", icon: Bell },
];

export default function SettingsSectionPage() {
  const params = useParams<{ section: string }>();
  const section = params?.section || "environments";
  const { actorHeaders, currentUser, demoAuthEnabled } = useGovernance();

  const [envCatalog, setEnvCatalog] = useState<EnvironmentTemplate[]>([]);
  const [clusters, setClusters] = useState<ClusterConfig[]>([]);
  const [registries, setRegistries] = useState<RegistryConfig[]>([]);
  const [gitCreds, setGitCreds] = useState<GitCredential[]>([]);
  const [notifications, setNotifications] = useState<NotificationChannel[]>([]);

  const [testBanner, setTestBanner] = useState<TestResult | null>(null);
  const [errorBanner, setErrorBanner] = useState("");
  const [showForm, setShowForm] = useState(false);

  // Add SRE Standard Environment Form
  const [eCode, setECode] = useState("perf");
  const [eName, setEName] = useState("压测环境");
  const [eDesc, setEDesc] = useState("大促全链路性能压测专用环境，隔离于测试与生产集群");
  const [eCluster, setECluster] = useState("k8s-dev-cluster");
  const [eNsPattern, setENsPattern] = useState("perf");
  const [eStrategy, setEStrategy] = useState<Strategy>("rolling");
  const [eApprove, setEApprove] = useState(false);
  const [eSwimlane, setESwimlane] = useState(false);
  const [eMaxReplicas, setEMaxReplicas] = useState(10);
  const [eMaxCPU, setEMaxCPU] = useState("2000m");
  const [eMaxMem, setEMaxMem] = useState("4Gi");

  // Real OCI V2 Tag Browser state
  const [browseRegId, setBrowseRegId] = useState<number | null>(null);
  const [browseRepo, setBrowseRepo] = useState<string>("library/nginx");
  const [browseTags, setBrowseTags] = useState<RegistryTagInfo[]>([]);
  const [browseLoading, setBrowseLoading] = useState(false);
  const [browseError, setBrowseError] = useState("");

  // Add Cluster Form
  const [cName, setCName] = useState("k8s-staging-cluster");
  const [cEnv, setCEnv] = useState("staging");
  const [cServer, setCServer] = useState("");
  const [cKubeconfig, setCKubeconfig] = useState("");

  // Add Registry Form
  const [rName, setRName] = useState("阿里云 ACR 杭州仓");
  const [rVendor, setRVendor] = useState("aliyun_acr");
  const [rEndpoint, setREndpoint] = useState("https://registry.cn-hangzhou.aliyuncs.com");
  const [rNamespace, setRNamespace] = useState("my-company");
  const [rUser, setRUser] = useState("deploy-bot");
  const [rPass, setRPass] = useState("");

  // Add Git Form
  const [gName, setGName] = useState("自建 GitLab 凭据");
  const [gProvider, setGProvider] = useState("gitlab");
  const [gBaseURL, setGBaseURL] = useState("https://gitlab.company.internal");
  const [gUser, setGUser] = useState("ci-runner");
  const [gToken, setGToken] = useState("");

  // Add Notification Form
  const [nName, setNName] = useState("生产发布值班群 · 钉钉");
  const [nChannel, setNChannel] = useState("dingtalk");
  const [nWebhook, setNWebhook] = useState("https://oapi.dingtalk.com/robot/send?access_token=demo");

  const loadAll = useCallback(async () => {
    try {
      const [eRes, cRes, rRes, gRes, nRes] = await Promise.all([
        apiFetch(`${API_BASE}/environments/catalog`).then((r) => r.json()),
        apiFetch(`${API_BASE}/clusters`).then((r) => r.json()),
        apiFetch(`${API_BASE}/registries`).then((r) => r.json()),
        apiFetch(`${API_BASE}/git-credentials`).then((r) => r.json()),
        apiFetch(`${API_BASE}/notifications`).then((r) => r.json()),
      ]);
      setEnvCatalog(eRes.environments || []);
      setClusters(cRes.clusters || []);
      setRegistries(rRes.registries || []);
      setGitCreds(gRes.credentials || []);
      setNotifications(nRes.channels || []);
    } catch {
      // ignore
    }
  }, []);

  useEffect(() => {
    loadAll();
    setShowForm(false);
    setTestBanner(null);
    setErrorBanner("");
  }, [section, loadAll]);

  const handleTest = async (url: string) => {
    setTestBanner(null);
    const res = await apiFetch(url, { method: "POST" });
    const data = await res.json().catch(() => ({}));
    if (res.ok) { setTestBanner(data); await loadAll(); }
    else setErrorBanner(data.error || "测试失败，请核对权限。");
  };

  const handleBrowseTags = async (regId: number, repoName: string) => {
    setBrowseLoading(true);
    setBrowseError("");
    setBrowseTags([]);
    try {
      const res = await apiFetch(
        `${API_BASE}/registries/${regId}/tags?repo=${encodeURIComponent(repoName)}&limit=10`
      );
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setBrowseError(data.error || "查询镜像 Tag 失败");
      } else {
        setBrowseTags(data.tags || []);
      }
    } finally {
      setBrowseLoading(false);
    }
  };

  const handleDelete = async (url: string) => {
    setErrorBanner("");
    const res = await apiFetch(url, { method: "DELETE", headers: actorHeaders() });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      setErrorBanner(data.error || "删除操作被拒绝");
      return;
    }
    await loadAll();
  };

  const handleCreateEnvTemplate = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrorBanner("");
    const res = await apiFetch(`${API_BASE}/environments/catalog`, {
      method: "POST",
      headers: { "Content-Type": "application/json", ...actorHeaders() },
      body: JSON.stringify({
        code: eCode,
        name: eName,
        description: eDesc,
        cluster: eCluster,
        namespace_pattern: eNsPattern,
        default_strategy: eStrategy,
        require_approve: eApprove,
        allow_swimlane: eSwimlane,
        max_replicas: eMaxReplicas,
        max_cpu_limit: eMaxCPU,
        max_memory_limit: eMaxMem,
      }),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      setErrorBanner(data.error || "新增环境模板失败");
      return;
    }
    setShowForm(false);
    await loadAll();
  };

  const handleCreateCluster = async (e: React.FormEvent) => {
    e.preventDefault();
    const res = await apiFetch(`${API_BASE}/clusters`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        name: cName,
        environment: cEnv,
        api_server: cServer,
        kubeconfig: cKubeconfig || (demoAuthEnabled ? "demo-kubeconfig-content" : ""),
      }),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      setErrorBanner(data.error || "保存失败，请核对配置和权限。");
      return;
    }
    setShowForm(false);
    setCKubeconfig("");
    await loadAll();
  };

  const handleCreateRegistry = async (e: React.FormEvent) => {
    e.preventDefault();
    const res = await apiFetch(`${API_BASE}/registries`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        name: rName,
        vendor: rVendor,
        endpoint: rEndpoint,
        namespace: rNamespace,
        username: rUser,
        password: rPass || (demoAuthEnabled ? "demo-secret-password" : ""),
      }),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      setErrorBanner(data.error || "保存失败，请核对配置和权限。");
      return;
    }
    setShowForm(false);
    setRPass("");
    await loadAll();
  };

  const handleCreateGit = async (e: React.FormEvent) => {
    e.preventDefault();
    const res = await apiFetch(`${API_BASE}/git-credentials`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        name: gName,
        provider: gProvider,
        base_url: gBaseURL,
        username: gUser,
        token: gToken || (demoAuthEnabled ? "demo-pat-token" : ""),
      }),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      setErrorBanner(data.error || "保存失败，请核对配置和权限。");
      return;
    }
    setShowForm(false);
    setGToken("");
    await loadAll();
  };

  const handleCreateNotify = async (e: React.FormEvent) => {
    e.preventDefault();
    const res = await apiFetch(`${API_BASE}/notifications`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        name: nName,
        channel: nChannel,
        webhook_url: nWebhook,
        events: ["approval_required", "deploy_succeeded", "deploy_failed"],
      }),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      setErrorBanner(data.error || "保存失败，请核对配置和权限。");
      return;
    }
    setShowForm(false);
    await loadAll();
  };

  if (!demoAuthEnabled && currentUser?.role !== "platform_admin" && section !== "environments") {
    return <p role="alert" className="p-4 text-sm text-amber-300">仅平台管理员可以查看此配置。</p>;
  }

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-white">基础设施与平台设置</h1>
          <p className="mt-1 text-xs text-slate-400">
            平台管理员可维护集群、镜像仓库、Git 凭据与通知渠道。仓库密码与通知地址以密文保存到数据库快照。
          </p>
        </div>
        <button
          onClick={() => setShowForm((v) => !v)}
          className="inline-flex items-center gap-1.5 rounded-xl bg-sky-500 px-4 py-2 text-xs font-semibold text-white hover:bg-sky-400"
        >
          <Plus className="h-4 w-4" />
          {section === "environments"
            ? "新增标准环境"
            : section === "clusters"
            ? "接入 K8s 集群"
            : section === "registries"
            ? "添加镜像仓库"
            : section === "git"
            ? "添加 Git 凭据"
            : "添加通知机器人"}
        </button>
      </div>

      {/* Section Tabs */}
      <div className="flex gap-1.5 overflow-x-auto border-b border-slate-800 pb-3">
        {TABS.map((t) => {
          const Icon = t.icon;
          const active = section === t.id;
          return (
            <Link
              key={t.id}
              href={`/settings/${t.id}`}
              className={`inline-flex shrink-0 items-center gap-1.5 rounded-lg px-3.5 py-2 text-xs font-medium transition ${
                active
                  ? "bg-sky-500/15 text-sky-300 ring-1 ring-sky-500/30"
                  : "text-slate-400 hover:bg-slate-800/60 hover:text-white"
              }`}
            >
              <Icon className="h-3.5 w-3.5" />
              {t.label}
            </Link>
          );
        })}
      </div>

      {/* Connectivity Test Result Banner */}
      {testBanner && (
        <div className="rounded-2xl border border-emerald-500/40 bg-emerald-500/10 p-4 text-xs">
          <div className="flex items-center justify-between font-semibold text-emerald-300">
            <span className="inline-flex items-center gap-1.5">
              <CheckCircle2 className="h-4 w-4" />
              {testBanner.message}
            </span>
            <span className="font-mono text-emerald-400">{testBanner.latency_ms} ms</span>
          </div>
          <div className="mt-2 space-y-1 font-mono text-[11px] text-slate-300">
            {testBanner.details.map((d, i) => (
              <div key={i}>• {d}</div>
            ))}
          </div>
        </div>
      )}

      {errorBanner && (
        <div className="flex items-center gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-4 py-3 text-xs text-rose-200">
          <AlertCircle className="h-4 w-4 shrink-0" />
          {errorBanner}
        </div>
      )}

      {/* --- SRE GLOBAL ENVIRONMENT CATALOG --- */}
      {section === "environments" && (
        <div className="space-y-4">
          <div className="flex items-start gap-2.5 rounded-xl border border-sky-500/30 bg-sky-500/10 px-4 py-3 text-xs leading-5 text-sky-200">
            <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0 text-sky-400" aria-hidden="true" />
            <div>
              <strong>运维/研发职责分离</strong>：全公司标准环境由 <strong>运维（Platform Admin）</strong> 在此统一维护集群绑定、Namespace 规范、审批红线与资源上限；<strong>研发</strong>在新建和管理应用时，只需一键勾选“启用哪些环境”，无需关心底层集群且无法绕过安全护栏。
            </div>
          </div>

          {showForm && (
            <form
              onSubmit={handleCreateEnvTemplate}
              className="grid gap-4 rounded-2xl border border-sky-500/40 bg-[#0f1629] p-5 sm:grid-cols-2"
            >
              <div>
                <label className="mb-1 block text-xs text-slate-300">环境英文标识</label>
                <input
                  value={eCode}
                  onChange={(e) => {
                    const clean = e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, "");
                    setECode(clean);
                    if (clean) setENsPattern(clean);
                  }}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-sky-300"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">环境中文名称</label>
                <input
                  value={eName}
                  onChange={(e) => setEName(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">绑定 K8s 集群</label>
                <select
                  value={eCluster}
                  onChange={(e) => setECluster(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                >
                  {clusters.map((c) => (
                    <option key={c.id} value={c.name}>
                      {c.name} ({c.k8s_version})
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">
                  K8s 命名空间（Namespace，通常直接填环境名）
                </label>
                <input
                  value={eNsPattern}
                  onChange={(e) => setENsPattern(e.target.value)}
                  placeholder="例如 perf（如需按项目拆分也可选填 perf-{project}）"
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">默认发布策略</label>
                <select
                  value={eStrategy}
                  onChange={(e) => setEStrategy(e.target.value as Strategy)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                >
                  {(Object.keys(STRATEGY_META) as Strategy[]).map((st) => (
                    <option key={st} value={st}>
                      {STRATEGY_META[st].name}
                    </option>
                  ))}
                </select>
              </div>
              <div className="grid grid-cols-3 gap-2">
                <div>
                  <label className="mb-1 block text-[11px] text-slate-400">最大副本</label>
                  <input
                    type="number"
                    value={eMaxReplicas}
                    onChange={(e) => setEMaxReplicas(Number(e.target.value) || 10)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-2 font-mono text-xs text-white"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-[11px] text-slate-400">CPU 上限</label>
                  <input
                    value={eMaxCPU}
                    onChange={(e) => setEMaxCPU(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-2 font-mono text-xs text-white"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-[11px] text-slate-400">内存上限</label>
                  <input
                    value={eMaxMem}
                    onChange={(e) => setEMaxMem(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-2 font-mono text-xs text-white"
                  />
                </div>
              </div>
              <div className="sm:col-span-2">
                <label className="mb-1 block text-xs text-slate-300">环境用途说明</label>
                <input
                  value={eDesc}
                  onChange={(e) => setEDesc(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                />
              </div>
              <div className="flex flex-wrap items-center gap-6 sm:col-span-2">
                <label className="inline-flex cursor-pointer items-center gap-2 text-xs text-slate-300">
                  <input
                    type="checkbox"
                    checked={eApprove}
                    onChange={(e) => setEApprove(e.target.checked)}
                    className="h-4 w-4 accent-sky-500"
                  />
                  强制生产级审批卡点
                </label>
                <label className="inline-flex cursor-pointer items-center gap-2 text-xs text-slate-300">
                  <input
                    type="checkbox"
                    checked={eSwimlane}
                    onChange={(e) => setESwimlane(e.target.checked)}
                    className="h-4 w-4 accent-emerald-500"
                  />
                  允许研发开启多需求「特性泳道 (Swimlane)」
                </label>
              </div>
              <div className="flex justify-end gap-2 sm:col-span-2">
                <button
                  type="button"
                  onClick={() => setShowForm(false)}
                  className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300"
                >
                  取消
                </button>
                <button
                  type="submit"
                  className="rounded-lg bg-emerald-500 px-4 py-1.5 text-xs font-semibold text-slate-950"
                >
                  保存至全局环境目录
                </button>
              </div>
            </form>
          )}

          <div className="grid gap-4 md:grid-cols-2">
            {envCatalog.map((tpl) => (
              <div
                key={tpl.code}
                className="flex flex-col justify-between rounded-2xl border border-slate-800 bg-[#0f1629] p-5"
              >
                <div>
                  <div className="flex items-start justify-between gap-2">
                    <div>
                      <div className="flex items-center gap-2">
                        <span className="text-base font-semibold text-white">{tpl.name}</span>
                        <span className="rounded bg-slate-800 px-2 py-0.5 font-mono text-xs text-sky-300">
                          {tpl.code}
                        </span>
                      </div>
                      <p className="mt-1.5 text-xs leading-5 text-slate-400">{tpl.description}</p>
                    </div>
                    {!tpl.is_protected && (
                      <button aria-label="移除环境模板"
                        onClick={() =>
                          handleDelete(`${API_BASE}/environments/catalog/${tpl.code}`)
                        }
                        className="rounded-lg p-1.5 text-slate-500 hover:bg-slate-800 hover:text-rose-400"
                        title="移除环境模板"
                      >
                        <Trash2 className="h-4 w-4" />
                      </button>
                    )}
                  </div>

                  <div className="mt-4 grid grid-cols-2 gap-2.5 rounded-xl border border-slate-800/90 bg-slate-900/60 p-3 text-xs">
                    <div>
                      <div className="text-[10px] text-slate-500">绑定 K8s 集群</div>
                      <div className="mt-0.5 font-mono text-slate-200">{tpl.cluster}</div>
                    </div>
                    <div>
                      <div className="text-[10px] text-slate-500">K8s 命名空间</div>
                      <div className="mt-0.5 font-mono text-emerald-300">
                        {tpl.namespace_pattern}
                      </div>
                    </div>
                    <div>
                      <div className="text-[10px] text-slate-500">默认发布策略</div>
                      <div className="mt-0.5 text-slate-200">
                        {STRATEGY_META[tpl.default_strategy]?.short || tpl.default_strategy}
                      </div>
                    </div>
                    <div>
                      <div className="text-[10px] text-slate-500">单 Pod 资源护栏</div>
                      <div className="mt-0.5 font-mono text-slate-200">
                        ≤ {tpl.max_cpu_limit} / {tpl.max_memory_limit} · 最多 {tpl.max_replicas} 副本
                      </div>
                    </div>
                  </div>
                </div>

                <div className="mt-3.5 flex flex-wrap items-center gap-2 text-[11px]">
                  <span
                    className={`rounded-full px-2.5 py-0.5 ${
                      tpl.require_approve
                        ? "bg-amber-500/15 text-amber-300"
                        : "bg-slate-800 text-slate-400"
                    }`}
                  >
                    {tpl.require_approve ? "强制审批放行" : "免审批快速迭代"}
                  </span>
                  {tpl.allow_swimlane && (
                    <span className="inline-flex items-center gap-1 rounded-full bg-emerald-500/15 px-2.5 py-0.5 text-emerald-300">
                      <GitFork className="h-3 w-3" />
                      支持研发特性泳道
                    </span>
                  )}
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* --- CLUSTERS --- */}
      {section === "clusters" && (
        <div className="space-y-4">
          {showForm && (
            <form
              onSubmit={handleCreateCluster}
              className="grid gap-4 rounded-2xl border border-sky-500/40 bg-[#0f1629] p-5 sm:grid-cols-2"
            >
              <div>
                <label className="mb-1 block text-xs text-slate-300">集群名称</label>
                <input
                  value={cName}
                  onChange={(e) => setCName(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">环境用途</label>
                <select
                  value={cEnv}
                  onChange={(e) => setCEnv(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                >
                  <option value="dev">开发集群 (dev)</option>
                  <option value="staging">预发集群 (staging)</option>
                  <option value="prod">生产集群 (prod)</option>
                </select>
              </div>
              <div className="sm:col-span-2">
                <label className="mb-1 block text-xs text-slate-300">K8s API Server 地址</label>
                <input
                  placeholder="留空时读取 kubeconfig 当前上下文"
                  value={cServer}
                  onChange={(e) => setCServer(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                />
              </div>
              <div className="sm:col-span-2">
                <label className="mb-1 block text-xs text-slate-300">
                  Kubeconfig（AES-256 加密存储，保存后永远脱敏不回显明文）
                </label>
                <textarea
                  rows={3}
                  value={cKubeconfig}
                  onChange={(e) => setCKubeconfig(e.target.value)}
                  placeholder="粘贴 kubeconfig YAML，或在 Mock 模式下留空直接体验"
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                />
              </div>
              <div className="flex justify-end gap-2 sm:col-span-2">
                <button
                  type="button"
                  onClick={() => setShowForm(false)}
                  className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300"
                >
                  取消
                </button>
                <button
                  type="submit"
                  className="rounded-lg bg-emerald-500 px-4 py-1.5 text-xs font-semibold text-slate-950"
                >
                  保存并接入集群
                </button>
              </div>
            </form>
          )}

          <div className="grid gap-4 md:grid-cols-2">
            {clusters.map((c) => (
              <div
                key={c.id}
                className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5"
              >
                <div className="flex items-start justify-between">
                  <div>
                    <div className="flex items-center gap-2">
                      <span className="text-base font-semibold text-white">{c.name}</span>
                      <span className="rounded bg-slate-800 px-2 py-0.5 text-[11px] uppercase text-sky-300">
                        {c.environment}
                      </span>
                    </div>
                    <div className="mt-1 font-mono text-xs text-slate-400">{c.api_server}</div>
                  </div>
                  <span className={`rounded-full px-2.5 py-0.5 text-xs ${c.status === "connected" ? "bg-emerald-500/15 text-emerald-300" : "bg-amber-500/15 text-amber-300"}`}>
                    {c.status === "connected" ? "已连通" : c.status === "warning" ? "连接失败" : "未验证"}
                  </span>
                </div>
                <div className="mt-3 space-y-1 text-xs text-slate-400">
                  <div>
                    版本：{c.k8s_version || "未知"} · 节点数：{c.node_count || "未知"}
                  </div>
                  <div className="font-mono text-[11px] text-slate-500">凭据：{c.auth_masked}</div>
                </div>
                <div className="mt-4 flex items-center justify-between border-t border-slate-800 pt-3">
                  <div className="flex items-center gap-2">
                    <Link
                      href={`/clusters/${c.id}`}
                      className="inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-3 py-1.5 text-xs font-medium text-white hover:bg-sky-400"
                    >
                      进入集群控制台 →
                    </Link>
                    <button
                      onClick={() => handleTest(`${API_BASE}/clusters/${c.id}/test`)}
                      className="inline-flex items-center gap-1.5 rounded-lg border border-sky-500/40 bg-sky-500/10 px-3 py-1.5 text-xs text-sky-300 hover:bg-sky-500/20"
                    >
                      <Wifi className="h-3.5 w-3.5" />
                      连通测试
                    </button>
                  </div>
                  <button aria-label="删除集群"
                    onClick={() => handleDelete(`${API_BASE}/clusters/${c.id}`)}
                    className="rounded-lg p-1.5 text-slate-500 hover:bg-slate-800 hover:text-rose-400"
                  >
                    <Trash2 className="h-4 w-4" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* --- REGISTRIES --- */}
      {section === "registries" && (
        <div className="space-y-4">
          {showForm && (
            <form
              onSubmit={handleCreateRegistry}
              className="grid gap-4 rounded-2xl border border-sky-500/40 bg-[#0f1629] p-5 sm:grid-cols-2"
            >
              <div>
                <label className="mb-1 block text-xs text-slate-300">仓库名称</label>
                <input
                  value={rName}
                  onChange={(e) => setRName(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">厂商适配器（底层统一 OCI V2）</label>
                <select
                  value={rVendor}
                  onChange={(e) => setRVendor(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                >
                  <option value="ghcr">GitHub Container Registry (GHCR)</option>
                  <option value="harbor">Harbor 自建镜像仓库</option>
                  <option value="dockerhub">Docker Hub</option>
                  <option value="aliyun_acr">阿里云容器镜像服务 (ACR)</option>
                  <option value="tencent_tcr">腾讯云容器镜像服务 (TCR)</option>
                  <option value="generic">通用标准 OCI V2 仓库</option>
                </select>
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">仓库地址 (Endpoint)</label>
                <input
                  value={rEndpoint}
                  onChange={(e) => setREndpoint(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">默认命名空间 / 项目</label>
                <input
                  value={rNamespace}
                  onChange={(e) => setRNamespace(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">用户名</label>
                <input
                  value={rUser}
                  onChange={(e) => setRUser(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">密码 / Access Token</label>
                <input
                  type="password"
                  value={rPass}
                  onChange={(e) => setRPass(e.target.value)}
                  placeholder="加密保存，不落明文日志"
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                />
              </div>
              <div className="flex justify-end gap-2 sm:col-span-2">
                <button
                  type="button"
                  onClick={() => setShowForm(false)}
                  className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300"
                >
                  取消
                </button>
                <button
                  type="submit"
                  className="rounded-lg bg-emerald-500 px-4 py-1.5 text-xs font-semibold text-slate-950"
                >
                  保存镜像仓库
                </button>
              </div>
            </form>
          )}

          <div className="grid gap-4 md:grid-cols-2">
            {registries.map((r) => (
              <div
                key={r.id}
                className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5"
              >
                <div className="flex items-start justify-between">
                  <div>
                    <div className="flex items-center gap-2">
                      <span className="text-base font-semibold text-white">{r.name}</span>
                      <span className="rounded bg-indigo-500/15 px-2 py-0.5 font-mono text-[11px] text-indigo-300">
                        {r.vendor}
                      </span>
                    </div>
                    <div className="mt-1 font-mono text-xs text-emerald-300">
                      {r.endpoint}/{r.namespace}
                    </div>
                  </div>
                  <span className="inline-flex items-center gap-1 rounded-full bg-emerald-500/15 px-2.5 py-0.5 text-[11px] text-emerald-300">
                    <ShieldCheck className="h-3 w-3" /> OCI V2
                  </span>
                </div>
                <div className="mt-3 font-mono text-xs text-slate-400">
                  账号：{r.username} · 密钥：{r.password_mask}
                </div>
                <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-slate-800 pt-3">
                  <div className="flex flex-wrap items-center gap-2">
                    <button
                      onClick={() => handleTest(`${API_BASE}/registries/${r.id}/test`)}
                      className="inline-flex items-center gap-1.5 rounded-lg border border-sky-500/40 bg-sky-500/10 px-3 py-1.5 text-xs text-sky-300 hover:bg-sky-500/20"
                    >
                      <Wifi className="h-3.5 w-3.5" />
                      真实 /v2/ 连通测试
                    </button>
                    <button
                      onClick={() => {
                        setBrowseRegId(browseRegId === r.id ? null : r.id);
                        setBrowseRepo(
                          r.vendor === "dockerhub"
                            ? "library/nginx"
                            : r.namespace
                            ? `${r.namespace}/order-api`
                            : "demo-app"
                        );
                        setBrowseTags([]);
                        setBrowseError("");
                      }}
                      className="inline-flex items-center gap-1.5 rounded-lg border border-emerald-500/40 bg-emerald-500/10 px-3 py-1.5 text-xs text-emerald-300 hover:bg-emerald-500/20"
                    >
                      <Package className="h-3.5 w-3.5" />
                      浏览镜像 Tag
                    </button>
                  </div>
                  <button aria-label="删除镜像仓库"
                    onClick={() => handleDelete(`${API_BASE}/registries/${r.id}`)}
                    className="rounded-lg p-1.5 text-slate-500 hover:bg-slate-800 hover:text-rose-400"
                  >
                    <Trash2 className="h-4 w-4" />
                  </button>
                </div>

                {browseRegId === r.id && (
                  <div className="mt-3 space-y-2.5 rounded-xl border border-slate-800 bg-slate-900/60 p-3.5 text-xs">
                    <div className="flex gap-2">
                      <input
                        value={browseRepo}
                        onChange={(e) => setBrowseRepo(e.target.value)}
                        placeholder="输入镜像名，如 demo-app 或 library/nginx"
                        className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 font-mono text-xs text-white"
                      />
                      <button
                        onClick={() => handleBrowseTags(r.id, browseRepo)}
                        disabled={browseLoading}
                        className="rounded-lg bg-sky-500 px-3 py-1.5 text-xs font-semibold text-white hover:bg-sky-400 disabled:opacity-50"
                      >
                        {browseLoading ? "查询中..." : "拉取真实 Tag"}
                      </button>
                    </div>
                    {browseError && (
                      <div className="text-[11px] text-rose-300">{browseError}</div>
                    )}
                    {browseTags.length > 0 && (
                      <div className="max-h-48 space-y-1.5 overflow-y-auto">
                        {browseTags.map((t) => (
                          <div
                            key={t.tag}
                            className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-950/70 px-3 py-2 font-mono text-[11px]"
                          >
                            <span className="font-semibold text-emerald-300">{t.tag}</span>
                            <span className="truncate text-slate-400">
                              {t.digest ? t.digest.slice(0, 19) : "-"} ·{" "}
                              {t.size_bytes > 0
                                ? `${(t.size_bytes / 1024 / 1024).toFixed(1)} MB`
                                : "-"}
                            </span>
                            {t.platforms?.length > 0 && (
                              <span className="text-sky-300">{t.platforms.join(", ")}</span>
                            )}
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                )}
              </div>
            ))}
          </div>
        </div>
      )}

      {/* --- GIT CREDENTIALS --- */}
      {section === "git" && (
        <div className="space-y-4">
          {showForm && (
            <form
              onSubmit={handleCreateGit}
              className="grid gap-4 rounded-2xl border border-sky-500/40 bg-[#0f1629] p-5 sm:grid-cols-2"
            >
              <div>
                <label className="mb-1 block text-xs text-slate-300">凭据名称</label>
                <input
                  value={gName}
                  onChange={(e) => setGName(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">Git 平台</label>
                <select
                  value={gProvider}
                  onChange={(e) => setGProvider(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                >
                  <option value="github">GitHub</option>
                  <option value="gitlab">GitLab (云端 / 自建)</option>
                  <option value="gitea">Gitea / Forgejo</option>
                </select>
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">平台地址</label>
                <input
                  value={gBaseURL}
                  onChange={(e) => setGBaseURL(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">Personal Access Token</label>
                <input
                  type="password"
                  value={gToken}
                  onChange={(e) => setGToken(e.target.value)}
                  placeholder="用于拉取私有仓库代码与自动注册 Webhook"
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                />
              </div>
              <div className="flex justify-end gap-2 sm:col-span-2">
                <button
                  type="button"
                  onClick={() => setShowForm(false)}
                  className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300"
                >
                  取消
                </button>
                <button
                  type="submit"
                  className="rounded-lg bg-emerald-500 px-4 py-1.5 text-xs font-semibold text-slate-950"
                >
                  保存 Git 凭据
                </button>
              </div>
            </form>
          )}

          <div className="grid gap-4 md:grid-cols-2">
            {gitCreds.map((g) => (
              <div
                key={g.id}
                className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5"
              >
                <div className="flex items-start justify-between">
                  <div>
                    <div className="flex items-center gap-2">
                      <span className="text-base font-semibold text-white">{g.name}</span>
                      <span className="rounded bg-slate-800 px-2 py-0.5 font-mono text-[11px] uppercase text-sky-300">
                        {g.provider}
                      </span>
                    </div>
                    <div className="mt-1 font-mono text-xs text-slate-400">{g.base_url}</div>
                  </div>
                  <button aria-label="删除 Git 凭据"
                    onClick={() => handleDelete(`${API_BASE}/git-credentials/${g.id}`)}
                    className="rounded-lg p-1.5 text-slate-500 hover:bg-slate-800 hover:text-rose-400"
                  >
                    <Trash2 className="h-4 w-4" />
                  </button>
                </div>
                <div className="mt-3 space-y-1 font-mono text-xs text-slate-400">
                  <div>Token：{g.token_masked}</div>
                  <div className="text-[11px] text-emerald-300">Webhook 接收地址：{g.webhook_url}</div>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* --- NOTIFICATIONS --- */}
      {section === "notifications" && (
        <div className="space-y-4">
          {showForm && (
            <form
              onSubmit={handleCreateNotify}
              className="grid gap-4 rounded-2xl border border-sky-500/40 bg-[#0f1629] p-5 sm:grid-cols-2"
            >
              <div>
                <label className="mb-1 block text-xs text-slate-300">机器人名称</label>
                <input
                  value={nName}
                  onChange={(e) => setNName(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">通知渠道</label>
                <select
                  value={nChannel}
                  onChange={(e) => setNChannel(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                >
                  <option value="feishu">飞书机器人 (Feishu)</option>
                  <option value="dingtalk">钉钉机器人 (DingTalk)</option>
                  <option value="wecom">企业微信机器人 (WeCom)</option>
                  <option value="slack">Slack Webhook</option>
                </select>
              </div>
              <div className="sm:col-span-2">
                <label className="mb-1 block text-xs text-slate-300">Webhook URL</label>
                <input
                  value={nWebhook}
                  onChange={(e) => setNWebhook(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                />
              </div>
              <div className="flex justify-end gap-2 sm:col-span-2">
                <button
                  type="button"
                  onClick={() => setShowForm(false)}
                  className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300"
                >
                  取消
                </button>
                <button
                  type="submit"
                  className="rounded-lg bg-emerald-500 px-4 py-1.5 text-xs font-semibold text-slate-950"
                >
                  保存通知渠道
                </button>
              </div>
            </form>
          )}

          <div className="grid gap-4 md:grid-cols-2">
            {notifications.map((n) => (
              <div
                key={n.id}
                className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5"
              >
                <div className="flex items-start justify-between">
                  <div>
                    <div className="flex items-center gap-2">
                      <span className="text-base font-semibold text-white">{n.name}</span>
                      <span className="rounded bg-amber-500/15 px-2 py-0.5 font-mono text-[11px] uppercase text-amber-300">
                        {n.channel}
                      </span>
                    </div>
                    <div className="mt-1 font-mono text-[11px] text-slate-500">
                      {n.webhook_url}
                    </div>
                  </div>
                </div>
                <div className="mt-3 flex flex-wrap gap-1.5">
                  {n.events.map((ev) => (
                    <span
                      key={ev}
                      className="rounded bg-slate-800 px-2 py-0.5 text-[11px] text-slate-300"
                    >
                      {ev === "approval_required"
                        ? "生产审批提醒"
                        : ev === "deploy_succeeded"
                        ? "发布成功通知"
                        : "失败告警"}
                    </span>
                  ))}
                </div>
                <div className="mt-4 flex items-center justify-between border-t border-slate-800 pt-3">
                  <button
                    onClick={() => handleTest(`${API_BASE}/notifications/${n.id}/test`)}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-sky-500/40 bg-sky-500/10 px-3 py-1.5 text-xs text-sky-300 hover:bg-sky-500/20"
                  >
                    <Send className="h-3.5 w-3.5" />
                    发送测试消息
                  </button>
                  <button aria-label="删除通知渠道"
                    onClick={() => handleDelete(`${API_BASE}/notifications/${n.id}`)}
                    className="rounded-lg p-1.5 text-slate-500 hover:bg-slate-800 hover:text-rose-400"
                  >
                    <Trash2 className="h-4 w-4" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
