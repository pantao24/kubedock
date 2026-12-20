"use client";

import { apiFetch } from "@/lib/api";

import React, { useEffect, useState } from "react";
import {
  X,
  ChevronRight,
  ChevronLeft,
  Sparkles,
  FileCode2,
  Rocket,
  Check,
  AlertCircle,
  Cpu,
  Globe,
} from "lucide-react";
import {
  API_BASE,
  AppSummary,
  DockerfileConfig,
  EnvironmentTemplate,
  Project,
  RenderedDockerfile,
  StackTemplateMeta,
  Strategy,
  Team,
  TeamMember,
} from "@/lib/types";

interface Props {
  open: boolean;
  onClose: () => void;
  onCreated: (app: AppSummary) => void;
}

const REGISTRY_OPTIONS = [
  { label: "本地 OCI 仓库 (localhost:5001)", value: "generic (OCI V2)", prefix: "localhost:5001" },
  { label: "GitHub Container Registry (GHCR)", value: "ghcr (OCI V2)", prefix: "ghcr.io/acme" },
  { label: "Harbor 自建镜像仓库", value: "harbor (OCI V2)", prefix: "harbor.internal/apps" },
  { label: "Docker Hub", value: "dockerhub (OCI V2)", prefix: "docker.io/acme" },
  { label: "阿里云容器镜像服务 (ACR)", value: "aliyun-acr (OCI V2)", prefix: "registry.cn-hangzhou.aliyuncs.com/acme" },
  { label: "腾讯云容器镜像服务 (TCR)", value: "tencent-tcr (OCI V2)", prefix: "ccr.ccs.tencentyun.com/acme" },
];

const RESOURCE_PRESETS = [
  {
    id: "micro",
    label: "微型规格",
    desc: "适合工具 / 静态前端 / 轻量 API",
    cpu_request: "250m",
    cpu_limit: "500m",
    memory_request: "256Mi",
    memory_limit: "512Mi",
  },
  {
    id: "standard",
    label: "标准规格（推荐）",
    desc: "适合常规 Go / Node / Python 微服务",
    cpu_request: "500m",
    cpu_limit: "1000m",
    memory_request: "512Mi",
    memory_limit: "1Gi",
  },
  {
    id: "high",
    label: "高配规格",
    desc: "适合 Java Spring Boot / 高并发核心服务",
    cpu_request: "1000m",
    cpu_limit: "2000m",
    memory_request: "1Gi",
    memory_limit: "2Gi",
  },
];

function parseMilliCPU(v: string): number {
  const s = v.trim().toLowerCase();
  if (s.endsWith("m")) return parseFloat(s.slice(0, -1)) || 0;
  return (parseFloat(s) || 0) * 1000;
}

function parseMiMemory(v: string): number {
  const s = v.trim();
  if (s.endsWith("Gi")) return (parseFloat(s.slice(0, -2)) || 0) * 1024;
  if (s.endsWith("Mi")) return parseFloat(s.slice(0, -2)) || 0;
  return parseFloat(s) || 0;
}

function formatTotalCPU(milli: number): string {
  if (milli >= 1000) return `${(milli / 1000).toFixed(milli % 1000 === 0 ? 0 : 1)} Core`;
  return `${Math.round(milli)}m`;
}

function formatTotalMem(mi: number): string {
  if (mi >= 1024) return `${(mi / 1024).toFixed(mi % 1024 === 0 ? 0 : 1)} Gi`;
  return `${Math.round(mi)} Mi`;
}

export default function CreateAppModal({ open, onClose, onCreated }: Props) {
  const [step, setStep] = useState<1 | 2 | 3 | 4>(1);
  const [stacks, setStacks] = useState<StackTemplateMeta[]>([]);
  const [projects, setProjects] = useState<Project[]>([]);
  const [teams, setTeams] = useState<Team[]>([]);
  const [members, setMembers] = useState<TeamMember[]>([]);
  const [envCatalog, setEnvCatalog] = useState<EnvironmentTemplate[]>([]);
  const [enabledEnvs, setEnabledEnvs] = useState<string[]>(["dev", "qa", "prod"]);

  // Step 1: Ownership & Repo
  const [name, setName] = useState("用户中心服务");
  const [code, setCode] = useState("user-center");
  const [projectCode, setProjectCode] = useState("trade-center");
  const [primaryTeamId, setPrimaryTeamId] = useState("team-trade");
  const [collabTeamIds, setCollabTeamIds] = useState<string[]>([]);
  const [primaryOwner, setPrimaryOwner] = useState("李敏");
  const [backupOwner, setBackupOwner] = useState("张伟");
  const [tier, setTier] = useState("P1");
  const [repoURL, setRepoURL] = useState("https://github.com/acme/user-center.git");
  const [defaultBranch, setDefaultBranch] = useState("main");
  const [registryType, setRegistryType] = useState(REGISTRY_OPTIONS[0].value);
  const [imageRepo, setImageRepo] = useState("localhost:5001/user-center");

  // Step 2: Dockerfile
  const [dfConfig, setDfConfig] = useState<DockerfileConfig>({
    mode: "template",
    dockerfile_path: "./Dockerfile",
    stack: "go",
    runtime_version: "1.24",
    port: 8080,
    build_command: 'CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server',
    start_command: "/app/server",
    work_dir: "/src",
  });
  const [dfPreview, setDfPreview] = useState<RenderedDockerfile | null>(null);

  // Step 3: K8s CPU / Memory / Replicas / Network
  const [devReplicas, setDevReplicas] = useState<number>(1);
  const [prodReplicas, setProdReplicas] = useState<number>(2);
  const [cpuRequest, setCpuRequest] = useState("500m");
  const [cpuLimit, setCpuLimit] = useState("1000m");
  const [memoryRequest, setMemoryRequest] = useState("512Mi");
  const [memoryLimit, setMemoryLimit] = useState("1Gi");
  const [containerPort, setContainerPort] = useState<number>(8080);
  const [healthPath, setHealthPath] = useState("/healthz");
  const [enableIngress, setEnableIngress] = useState<boolean>(false);
  const [ingressHost, setIngressHost] = useState<string>("user-center.acme.dev");
  const [ingressTLS, setIngressTLS] = useState<boolean>(true);

  // Step 4: Pipeline & Strategy
  const [pipelinePreset, setPipelinePreset] = useState<"standard" | "fast">("standard");
  const [devStrategy, setDevStrategy] = useState<Strategy>("rolling");
  const [prodStrategy, setProdStrategy] = useState<Strategy>("blue_green");

  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!open) return;
    apiFetch(`${API_BASE}/templates/dockerfile`)
      .then((r) => r.json())
      .then((d) => {
        if (d.stacks?.length) setStacks(d.stacks);
      })
      .catch(() => {});
    apiFetch(`${API_BASE}/projects`)
      .then((r) => r.json())
      .then((d) => {
        if (d.projects?.length) setProjects(d.projects);
      })
      .catch(() => {});
    apiFetch(`${API_BASE}/environments/catalog`)
      .then((r) => r.json())
      .then((d) => {
        if (d.environments?.length) setEnvCatalog(d.environments);
      })
      .catch(() => {});
    apiFetch(`${API_BASE}/teams`)
      .then((r) => r.json())
      .then((d) => {
        if (d.teams?.length) {
          setTeams(d.teams);
          setPrimaryTeamId((prev) => prev || d.teams[0].id);
        }
      })
      .catch(() => {});
    apiFetch(`${API_BASE}/members`)
      .then((r) => r.json())
      .then((d) => {
        if (d.members?.length) setMembers(d.members);
      })
      .catch(() => {});
  }, [open]);

  useEffect(() => {
    if (!open || dfConfig.mode !== "template") return;
    const timer = setTimeout(() => {
      apiFetch(`${API_BASE}/templates/dockerfile/render`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(dfConfig),
      })
        .then((r) => r.json())
        .then((d) => {
          if (d.content) setDfPreview(d);
        })
        .catch(() => {});
    }, 150);
    return () => clearTimeout(timer);
  }, [open, dfConfig]);

  if (!open) return null;

  const handleCodeChange = (val: string) => {
    const clean = val.toLowerCase().replace(/[^a-z0-9-]/g, "");
    setCode(clean);
    const reg = REGISTRY_OPTIONS.find((r) => r.value === registryType) || REGISTRY_OPTIONS[0];
    if (clean) {
      setRepoURL(`https://github.com/acme/${clean}.git`);
      setImageRepo(`${reg.prefix}/${clean}`);
      setIngressHost(`${clean}.acme.dev`);
    }
  };

  const handleRegistryChange = (val: string) => {
    setRegistryType(val);
    const reg = REGISTRY_OPTIONS.find((r) => r.value === val) || REGISTRY_OPTIONS[0];
    if (code) {
      setImageRepo(`${reg.prefix}/${code}`);
    }
  };

  const handleSelectStack = (meta: StackTemplateMeta) => {
    setDfConfig({ ...meta.defaults, mode: "template" });
    setContainerPort(meta.defaults.port || 8080);
    if (meta.id === "java") {
      setCpuRequest("1000m");
      setCpuLimit("2000m");
      setMemoryRequest("1Gi");
      setMemoryLimit("2Gi");
    } else if (meta.id === "static") {
      setCpuRequest("250m");
      setCpuLimit("500m");
      setMemoryRequest("256Mi");
      setMemoryLimit("512Mi");
    }
  };

  const handleSubmit = async () => {
    setSubmitting(true);
    setError("");
    try {
      const owners = [primaryOwner, backupOwner].filter(
        (v, idx, arr) => Boolean(v) && arr.indexOf(v) === idx
      );
      const res = await apiFetch(`${API_BASE}/apps`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          code,
          name,
          project_code: projectCode,
          primary_team_id: primaryTeamId,
          collab_team_ids: collabTeamIds.filter((id) => id !== primaryTeamId),
          primary_owner: primaryOwner,
          backup_owner: backupOwner,
          tier,
          owners,
          repo_url: repoURL,
          default_branch: defaultBranch,
          image_repository: imageRepo,
          registry_type: registryType,
          dockerfile: { ...dfConfig, port: containerPort },
          pipeline_preset: pipelinePreset,
          enabled_envs: enabledEnvs,
          dev_strategy: devStrategy,
          prod_strategy: prodStrategy,
          dev_replicas: devReplicas,
          prod_replicas: prodReplicas,
          container_port: containerPort,
          health_path: healthPath,
          cpu_request: cpuRequest,
          cpu_limit: cpuLimit,
          memory_request: memoryRequest,
          memory_limit: memoryLimit,
          enable_ingress: enableIngress,
          ingress_host: ingressHost,
          ingress_tls: ingressTLS,
        }),
      });
      const data = await res.json();
      if (!res.ok) {
        setError(data.error || "创建失败");
        return;
      }
      onCreated(data);
      setStep(1);
      onClose();
    } catch {
      setError("请求后端失败，请确认本地后端 (:8080) 正在运行");
    } finally {
      setSubmitting(false);
    }
  };

  const prodTotalCPULim = parseMilliCPU(cpuLimit) * prodReplicas;
  const prodTotalMemLim = parseMiMemory(memoryLimit) * prodReplicas;

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm">
      <div className="flex max-h-[92vh] w-full max-w-4xl flex-col overflow-hidden rounded-2xl border border-slate-700/80 bg-[#0d1425] shadow-2xl">
        {/* Header */}
        <div className="flex items-center justify-between border-b border-slate-800 px-6 py-4">
          <div className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-sky-500/20 text-sky-400">
              <Sparkles className="h-4 w-4" />
            </div>
            <div>
              <h2 className="text-base font-semibold text-white">新建 K8s 应用向导</h2>
              <p className="text-xs text-slate-400">
                4 步配齐归属项目、Dockerfile、CPU/内存/副本配额与 CI/CD 流水线，告别手写 YAML
              </p>
            </div>
          </div>
          <button
            onClick={onClose}
            className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-800 hover:text-white"
          >
            <X className="h-5 w-5" />
          </button>
        </div>

        {/* 4-Step Indicator */}
        <div className="grid grid-cols-2 gap-1 border-b border-slate-800 bg-slate-900/50 px-6 py-3 text-xs sm:grid-cols-4">
          {[
            { num: 1, label: "1. 归属与仓库" },
            { num: 2, label: "2. Dockerfile" },
            { num: 3, label: "3. CPU/内存/副本" },
            { num: 4, label: "4. 流水线与策略" },
          ].map((s) => (
            <button
              key={s.num}
              onClick={() => setStep(s.num as 1 | 2 | 3 | 4)}
              className={`flex items-center gap-2 rounded-lg px-3 py-1.5 font-medium transition ${
                step === s.num
                  ? "bg-sky-500/15 text-sky-300"
                  : step > s.num
                  ? "text-emerald-400"
                  : "text-slate-500"
              }`}
            >
              {step > s.num ? (
                <Check className="h-3.5 w-3.5" />
              ) : (
                <span className="h-1.5 w-1.5 rounded-full bg-current" />
              )}
              {s.label}
            </button>
          ))}
        </div>

        {/* Body */}
        <div className="flex-1 overflow-y-auto p-6">
          {error && (
            <div className="mb-4 flex items-center gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-4 py-3 text-xs text-rose-200">
              <AlertCircle className="h-4 w-4 shrink-0" />
              {error}
            </div>
          )}

          {/* STEP 1 */}
          {step === 1 && (
            <div className="grid gap-4 sm:grid-cols-2">
              <div>
                <label className="mb-1.5 block text-xs font-medium text-slate-300">
                  应用名称（中文展示名）
                </label>
                <input
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-sm text-white focus:border-sky-500 focus:outline-none"
                  placeholder="例如：支付网关服务"
                />
              </div>
              <div>
                <label className="mb-1.5 block text-xs font-medium text-slate-300">
                  应用标识（英文小写 + 中划线，用作 K8s Deployment 名）
                </label>
                <input
                  value={code}
                  onChange={(e) => handleCodeChange(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-sm text-sky-300 focus:border-sky-500 focus:outline-none"
                  placeholder="例如：payment-gateway"
                />
              </div>
              <div>
                <label className="mb-1.5 block text-xs font-medium text-slate-300">
                  所属业务线 / 项目空间
                </label>
                <select
                  value={projectCode}
                  onChange={(e) => setProjectCode(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-sm text-white focus:border-sky-500 focus:outline-none"
                >
                  {projects.map((p) => (
                    <option key={p.code} value={p.code}>
                      {p.name} ({p.code})
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label className="mb-1.5 block text-xs font-medium text-slate-300">
                  服务重要等级（决定默认生产审批严格度）
                </label>
                <select
                  value={tier}
                  onChange={(e) => setTier(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-sm text-white focus:border-sky-500 focus:outline-none"
                >
                  <option value="P0">P0 核心链路（默认双人会签 + 禁止自审）</option>
                  <option value="P1">P1 常规业务（默认单人或签）</option>
                  <option value="P2">P2 边缘工具（默认或签）</option>
                </select>
              </div>
              <div>
                <label className="mb-1.5 block text-xs font-medium text-slate-300">
                  主责小组（绑定不变团队 ID，更名/合并自动联动）
                </label>
                <select
                  value={primaryTeamId}
                  onChange={(e) => {
                    const next = e.target.value;
                    setPrimaryTeamId(next);
                    setCollabTeamIds((prev) => prev.filter((id) => id !== next));
                  }}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-sm text-white focus:border-sky-500 focus:outline-none"
                >
                  {teams.map((t) => (
                    <option key={t.id} value={t.id}>
                      [{t.department}] {t.name} ({t.id})
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label className="mb-1.5 block text-xs font-medium text-slate-300">
                  主负责人 / 备份负责人（离职自动触发孤儿雷达）
                </label>
                <div className="grid grid-cols-2 gap-2">
                  <select
                    value={primaryOwner}
                    onChange={(e) => setPrimaryOwner(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-2 text-xs text-white focus:border-sky-500 focus:outline-none"
                  >
                    {members
                      .filter((m) => (m.status || "active") === "active")
                      .map((m) => (
                        <option key={m.id} value={m.display_name}>
                          主：{m.display_name}
                        </option>
                      ))}
                  </select>
                  <select
                    value={backupOwner}
                    onChange={(e) => setBackupOwner(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-2 text-xs text-white focus:border-sky-500 focus:outline-none"
                  >
                    <option value="">备：暂不指定</option>
                    {members
                      .filter((m) => (m.status || "active") === "active")
                      .map((m) => (
                        <option key={m.id} value={m.display_name}>
                          备：{m.display_name}
                        </option>
                      ))}
                  </select>
                </div>
              </div>
              {teams.length > 1 && (
                <div className="sm:col-span-2">
                  <label className="mb-1.5 block text-xs font-medium text-slate-300">
                    协责小组（可选：多组共同维护此服务时勾选，协责组研发也可参与联调）
                  </label>
                  <div className="flex flex-wrap gap-2">
                    {teams
                      .filter((t) => t.id !== primaryTeamId)
                      .map((t) => {
                        const checked = collabTeamIds.includes(t.id);
                        return (
                          <button
                            key={t.id}
                            type="button"
                            onClick={() =>
                              setCollabTeamIds((prev) =>
                                prev.includes(t.id)
                                  ? prev.filter((id) => id !== t.id)
                                  : [...prev, t.id]
                              )
                            }
                            className={`rounded-lg border px-2.5 py-1 text-xs transition ${
                              checked
                                ? "border-indigo-500 bg-indigo-500/20 text-indigo-200"
                                : "border-slate-700 bg-slate-900 text-slate-400 hover:border-slate-500"
                            }`}
                          >
                            {checked ? "✓ " : "+ "}
                            {t.department} · {t.name}
                          </button>
                        );
                      })}
                  </div>
                </div>
              )}
              <div className="sm:col-span-2">
                <label className="mb-1.5 block text-xs font-medium text-slate-300">
                  Git 代码仓库地址
                </label>
                <input
                  value={repoURL}
                  onChange={(e) => setRepoURL(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-sm text-white focus:border-sky-500 focus:outline-none"
                />
              </div>
              <div>
                <label className="mb-1.5 block text-xs font-medium text-slate-300">
                  默认构建分支
                </label>
                <input
                  value={defaultBranch}
                  onChange={(e) => setDefaultBranch(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-sm text-white focus:border-sky-500 focus:outline-none"
                />
              </div>
              <div>
                <label className="mb-1.5 block text-xs font-medium text-slate-300">
                  镜像仓库厂商（底层统一 OCI V2 协议）
                </label>
                <select
                  value={registryType}
                  onChange={(e) => handleRegistryChange(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-sm text-white focus:border-sky-500 focus:outline-none"
                >
                  {REGISTRY_OPTIONS.map((opt) => (
                    <option key={opt.value} value={opt.value}>
                      {opt.label}
                    </option>
                  ))}
                </select>
              </div>
              <div className="sm:col-span-2">
                <label className="mb-1.5 block text-xs font-medium text-slate-300">
                  目标镜像仓库路径（构建后将推送至此，不含 Tag）
                </label>
                <input
                  value={imageRepo}
                  onChange={(e) => setImageRepo(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-sm text-emerald-300 focus:border-sky-500 focus:outline-none"
                />
              </div>
            </div>
          )}

          {/* STEP 2 */}
          {step === 2 && (
            <div className="space-y-4">
              <div className="grid grid-cols-2 gap-3">
                <button
                  onClick={() => setDfConfig((p) => ({ ...p, mode: "template" }))}
                  className={`rounded-xl border p-3.5 text-left transition ${
                    dfConfig.mode === "template"
                      ? "border-sky-500 bg-sky-500/10"
                      : "border-slate-800 bg-slate-900/50 hover:border-slate-700"
                  }`}
                >
                  <div className="text-sm font-semibold text-white">
                    使用 KubeDock 最佳实践模板自动生成（推荐）
                  </div>
                  <div className="mt-1 text-xs text-slate-400">
                    无需手写 Dockerfile，自动生成多阶段编译 + 非 root 极简安全镜像
                  </div>
                </button>
                <button
                  onClick={() => setDfConfig((p) => ({ ...p, mode: "repo" }))}
                  className={`rounded-xl border p-3.5 text-left transition ${
                    dfConfig.mode === "repo"
                      ? "border-sky-500 bg-sky-500/10"
                      : "border-slate-800 bg-slate-900/50 hover:border-slate-700"
                  }`}
                >
                  <div className="text-sm font-semibold text-white">
                    使用代码仓库自带的 Dockerfile
                  </div>
                  <div className="mt-1 text-xs text-slate-400">
                    适合已有规范 Dockerfile 的项目，指定仓库相对路径即可
                  </div>
                </button>
              </div>

              {dfConfig.mode === "repo" ? (
                <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4">
                  <label className="mb-1.5 block text-xs font-medium text-slate-300">
                    仓库内 Dockerfile 路径
                  </label>
                  <input
                    value={dfConfig.dockerfile_path}
                    onChange={(e) =>
                      setDfConfig((p) => ({ ...p, dockerfile_path: e.target.value }))
                    }
                    className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-sm text-white"
                    placeholder="./Dockerfile"
                  />
                </div>
              ) : (
                <div className="grid gap-4 lg:grid-cols-2">
                  <div className="space-y-3">
                    <div className="grid grid-cols-2 gap-2">
                      {stacks.map((s) => (
                        <button
                          key={s.id}
                          onClick={() => handleSelectStack(s)}
                          className={`rounded-xl border p-2.5 text-left transition ${
                            dfConfig.stack === s.id
                              ? "border-sky-500 bg-sky-500/15"
                              : "border-slate-800 bg-slate-900/60 hover:border-slate-700"
                          }`}
                        >
                          <div className="text-xs font-semibold text-white">{s.name}</div>
                          <div className="mt-0.5 line-clamp-1 text-[11px] text-slate-400">
                            {s.subtitle}
                          </div>
                        </button>
                      ))}
                    </div>
                    <div className="grid grid-cols-2 gap-3">
                      <div>
                        <label className="mb-1 block text-xs text-slate-400">运行版本</label>
                        <input
                          value={dfConfig.runtime_version}
                          onChange={(e) =>
                            setDfConfig((p) => ({ ...p, runtime_version: e.target.value }))
                          }
                          className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-xs text-white"
                        />
                      </div>
                      <div>
                        <label className="mb-1 block text-xs text-slate-400">服务监听端口</label>
                        <input
                          type="number"
                          value={containerPort}
                          onChange={(e) => {
                            const p = Number(e.target.value) || 8080;
                            setContainerPort(p);
                            setDfConfig((prev) => ({ ...prev, port: p }));
                          }}
                          className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-xs text-white"
                        />
                      </div>
                    </div>
                  </div>
                  <div className="rounded-xl border border-slate-800 bg-[#070b14] p-3">
                    <div className="mb-2 flex items-center justify-between text-xs">
                      <span className="inline-flex items-center gap-1.5 font-medium text-sky-300">
                        <FileCode2 className="h-3.5 w-3.5" /> 实时生成预览
                      </span>
                      {dfPreview && (
                        <span className="rounded bg-emerald-500/15 px-2 py-0.5 text-[11px] text-emerald-300">
                          预计镜像体积 {dfPreview.estimated_image_size}
                        </span>
                      )}
                    </div>
                    <pre className="h-48 overflow-auto font-mono text-[11px] leading-5 text-slate-300">
                      {dfPreview?.content || "正在渲染 Dockerfile..."}
                    </pre>
                  </div>
                </div>
              )}
            </div>
          )}

          {/* STEP 3: Select SRE Standard Environments + K8s Resources */}
          {step === 3 && (
            <div className="space-y-5">
              {/* Opt-in Standard Environments managed by SRE */}
              {envCatalog.length > 0 && (
                <div>
                  <div className="mb-2 flex items-center justify-between text-xs">
                    <span className="font-medium text-slate-300">
                      0. 勾选需要部署的标准环境（由运维预配集群、Namespace 与审批红线）
                    </span>
                    <span className="text-[11px] text-slate-500">
                      已选 {enabledEnvs.length} 个环境
                    </span>
                  </div>
                  <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                    {envCatalog.map((tpl) => {
                      const checked = enabledEnvs.includes(tpl.code);
                      return (
                        <button
                          key={tpl.code}
                          type="button"
                          onClick={() =>
                            setEnabledEnvs((prev) =>
                              prev.includes(tpl.code)
                                ? prev.length > 1
                                  ? prev.filter((c) => c !== tpl.code)
                                  : prev
                                : [...prev, tpl.code]
                            )
                          }
                          className={`rounded-xl border p-2.5 text-left transition ${
                            checked
                              ? "border-sky-500 bg-sky-500/15"
                              : "border-slate-800 bg-slate-900/50 opacity-75 hover:opacity-100"
                          }`}
                        >
                          <div className="flex items-center justify-between">
                            <span className="text-xs font-semibold text-white">{tpl.name}</span>
                            <span className="font-mono text-[10px] text-sky-300">
                              {checked ? "✓" : "+"} {tpl.code}
                            </span>
                          </div>
                          <div className="mt-1 truncate font-mono text-[10px] text-slate-400">
                            {tpl.cluster}
                          </div>
                        </button>
                      );
                    })}
                  </div>
                </div>
              )}

              {/* Resource Tier Presets */}
              <div>
                <div className="mb-2 flex items-center gap-1.5 text-xs font-medium text-slate-300">
                  <Cpu className="h-3.5 w-3.5 text-sky-400" />
                  1. 单 Pod 容器规格档位（选预设后也可在下方精确微调）
                </div>
                <div className="grid gap-2.5 sm:grid-cols-3">
                  {RESOURCE_PRESETS.map((preset) => {
                    const active =
                      cpuLimit === preset.cpu_limit && memoryLimit === preset.memory_limit;
                    return (
                      <button
                        key={preset.id}
                        type="button"
                        onClick={() => {
                          setCpuRequest(preset.cpu_request);
                          setCpuLimit(preset.cpu_limit);
                          setMemoryRequest(preset.memory_request);
                          setMemoryLimit(preset.memory_limit);
                        }}
                        className={`rounded-xl border p-3 text-left transition ${
                          active
                            ? "border-sky-500 bg-sky-500/15"
                            : "border-slate-800 bg-slate-900/60 hover:border-slate-700"
                        }`}
                      >
                        <div className="text-xs font-semibold text-white">{preset.label}</div>
                        <div className="mt-1 font-mono text-[11px] text-emerald-300">
                          CPU {preset.cpu_request}~{preset.cpu_limit} · 内存 {preset.memory_request}~
                          {preset.memory_limit}
                        </div>
                        <div className="mt-1 text-[11px] text-slate-400">{preset.desc}</div>
                      </button>
                    );
                  })}
                </div>
              </div>

              {/* Exact CPU/Memory + Replicas */}
              <div className="grid gap-3 sm:grid-cols-4">
                <div>
                  <label className="mb-1 block text-xs text-slate-300">CPU 保障 (Request)</label>
                  <input
                    value={cpuRequest}
                    onChange={(e) => setCpuRequest(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                    placeholder="500m"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-slate-300">CPU 上限 (Limit)</label>
                  <input
                    value={cpuLimit}
                    onChange={(e) => setCpuLimit(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                    placeholder="1000m"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-slate-300">内存保障 (Request)</label>
                  <input
                    value={memoryRequest}
                    onChange={(e) => setMemoryRequest(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                    placeholder="512Mi"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-slate-300">内存上限 (Limit)</label>
                  <input
                    value={memoryLimit}
                    onChange={(e) => setMemoryLimit(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                    placeholder="1Gi"
                  />
                </div>
              </div>

              {/* Dev & Prod Replicas + Live Quota Estimator */}
              <div className="grid gap-4 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block text-xs text-slate-300">
                    开发环境副本数 (Dev Replicas)
                  </label>
                  <input
                    type="number"
                    min={1}
                    max={50}
                    value={devReplicas}
                    onChange={(e) => setDevReplicas(Math.max(1, Number(e.target.value) || 1))}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-slate-300">
                    生产环境副本数 (Prod Replicas · 建议 ≥ 2 高可用)
                  </label>
                  <input
                    type="number"
                    min={1}
                    max={50}
                    value={prodReplicas}
                    onChange={(e) => setProdReplicas(Math.max(1, Number(e.target.value) || 1))}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                  />
                </div>
              </div>

              <div className="rounded-xl border border-sky-500/30 bg-sky-500/10 px-4 py-2.5 text-xs text-sky-200">
                📊 <strong>生产环境预计总资源配额</strong>：{prodReplicas} 副本 × (上限 CPU{" "}
                <span className="font-mono">{cpuLimit}</span> / 内存{" "}
                <span className="font-mono">{memoryLimit}</span>) = 最高占用{" "}
                <strong className="font-mono">{formatTotalCPU(prodTotalCPULim)}</strong> CPU、
                <strong className="font-mono">{formatTotalMem(prodTotalMemLim)}</strong> 内存
                （蓝绿发布切换瞬间会临时占用双倍资源，请确保集群余量充足）。
              </div>

              {/* Port, Health & Ingress */}
              <div className="grid gap-4 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block text-xs text-slate-300">容器监听端口</label>
                  <input
                    type="number"
                    min={1}
                    max={65535}
                    value={containerPort}
                    onChange={(e) => setContainerPort(Number(e.target.value) || 8080)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-slate-300">
                    HTTP 健康检查路径（自动生成就绪/存活探针）
                  </label>
                  <input
                    value={healthPath}
                    onChange={(e) => setHealthPath(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                    placeholder="/healthz"
                  />
                </div>
              </div>

              <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4">
                <div className="flex items-center justify-between">
                  <span className="inline-flex items-center gap-1.5 text-xs font-medium text-slate-300">
                    <Globe className="h-3.5 w-3.5 text-sky-400" />
                    自动生成外网域名访问（K8s Ingress）
                  </span>
                  <label className="inline-flex cursor-pointer items-center gap-2 text-xs text-slate-300">
                    <input
                      type="checkbox"
                      checked={enableIngress}
                      onChange={(e) => setEnableIngress(e.target.checked)}
                      className="h-4 w-4 accent-sky-500"
                    />
                    开启域名访问
                  </label>
                </div>
                {enableIngress && (
                  <div className="mt-3 flex flex-wrap items-center gap-3">
                    <input
                      value={ingressHost}
                      onChange={(e) => setIngressHost(e.target.value)}
                      className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 font-mono text-xs text-white"
                      placeholder="例如：user-center.acme.dev"
                    />
                    <label className="inline-flex cursor-pointer items-center gap-1.5 text-xs text-slate-300">
                      <input
                        type="checkbox"
                        checked={ingressTLS}
                        onChange={(e) => setIngressTLS(e.target.checked)}
                        className="h-4 w-4 accent-sky-500"
                      />
                      启用 HTTPS (TLS)
                    </label>
                  </div>
                )}
              </div>
            </div>
          )}

          {/* STEP 4: Pipeline Preset & Final Review */}
          {step === 4 && (
            <div className="space-y-5">
              <div>
                <div className="mb-2 text-xs font-medium text-slate-300">
                  初始 DAG 流水线模板（创建后随时可在「可视化流水线编排」自由调整）
                </div>
                <div className="grid gap-3 sm:grid-cols-2">
                  <button
                    onClick={() => setPipelinePreset("standard")}
                    className={`rounded-xl border p-4 text-left transition ${
                      pipelinePreset === "standard"
                        ? "border-sky-500 bg-sky-500/10"
                        : "border-slate-800 bg-slate-900/50"
                    }`}
                  >
                    <div className="text-sm font-semibold text-white">
                      标准企业级 CI/CD（推荐）
                    </div>
                    <div className="mt-1.5 text-xs leading-5 text-slate-400">
                      拉取代码 → [单元测试 ∥ 代码检查] → Kaniko 推镜像 → 发 Dev → 人工审批卡点 → 发 Prod
                    </div>
                  </button>
                  <button
                    onClick={() => setPipelinePreset("fast")}
                    className={`rounded-xl border p-4 text-left transition ${
                      pipelinePreset === "fast"
                        ? "border-sky-500 bg-sky-500/10"
                        : "border-slate-800 bg-slate-900/50"
                    }`}
                  >
                    <div className="text-sm font-semibold text-white">
                      极速构建直发模式
                    </div>
                    <div className="mt-1.5 text-xs leading-5 text-slate-400">
                      拉取代码 → Kaniko 推镜像 → 自动部署开发环境（适合原型或高频迭代服务）
                    </div>
                  </button>
                </div>
              </div>

              <div className="grid gap-4 sm:grid-cols-2">
                <div>
                  <label className="mb-1.5 block text-xs font-medium text-slate-300">
                    开发环境发布策略
                  </label>
                  <select
                    value={devStrategy}
                    onChange={(e) => setDevStrategy(e.target.value as Strategy)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-sm text-white"
                  >
                    <option value="rolling">滚动发布 (Rolling · 推荐开发环境)</option>
                    <option value="blue_green">蓝绿发布 (Blue-Green)</option>
                    <option value="canary">金丝雀发布 (Canary)</option>
                  </select>
                </div>
                <div>
                  <label className="mb-1.5 block text-xs font-medium text-slate-300">
                    生产环境发布策略
                  </label>
                  <select
                    value={prodStrategy}
                    onChange={(e) => setProdStrategy(e.target.value as Strategy)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-sm text-white"
                  >
                    <option value="blue_green">蓝绿发布 (Blue-Green · 毫秒切流/回滚)</option>
                    <option value="canary">金丝雀发布 (Canary · 灰度渐进放量)</option>
                    <option value="rolling">滚动发布 (Rolling · 平滑逐批替换)</option>
                  </select>
                </div>
              </div>

              {/* Final Review Summary Card */}
              <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-4 text-xs">
                <div className="mb-2 font-semibold text-white">创建前配置总览确认</div>
                <div className="grid gap-2 text-slate-300 sm:grid-cols-2">
                  <div>
                    应用：<span className="font-semibold text-white">{name}</span>（
                    <span className="font-mono text-sky-300">{code}</span> · {tier}）
                  </div>
                  <div>
                    归属小组与负责人：
                    {teams.find((t) => t.id === primaryTeamId)?.name || primaryTeamId}
                    {collabTeamIds.length > 0 ? ` (+${collabTeamIds.length} 协责组)` : ""} · 主：
                    {primaryOwner || "张伟"}
                    {backupOwner ? ` / 备：${backupOwner}` : ""}
                  </div>
                  <div>
                    单 Pod 配额：<span className="font-mono text-emerald-300">CPU {cpuRequest}~{cpuLimit} / 内存 {memoryRequest}~{memoryLimit}</span>
                  </div>
                  <div>
                    副本与端口：Dev {devReplicas} 副本 / Prod {prodReplicas} 副本 · 端口 {containerPort}（探针 {healthPath}）
                  </div>
                </div>
              </div>
            </div>
          )}
        </div>

        {/* Footer */}
        <div className="flex items-center justify-between border-t border-slate-800 px-6 py-4">
          <button
            onClick={() => (step > 1 ? setStep((step - 1) as 1 | 2 | 3) : onClose())}
            className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 px-4 py-2 text-xs font-medium text-slate-300 hover:bg-slate-800"
          >
            <ChevronLeft className="h-4 w-4" />
            {step === 1 ? "取消" : "上一步"}
          </button>

          {step < 4 ? (
            <button
              onClick={() => setStep((step + 1) as 2 | 3 | 4)}
              className="inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-5 py-2 text-xs font-semibold text-slate-950 hover:bg-sky-400"
            >
              下一步
              <ChevronRight className="h-4 w-4" />
            </button>
          ) : (
            <button
              onClick={handleSubmit}
              disabled={submitting}
              className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-500 px-5 py-2 text-xs font-semibold text-slate-950 hover:bg-emerald-400 disabled:opacity-50"
            >
              <Rocket className="h-4 w-4" />
              {submitting ? "创建中..." : "立即创建应用"}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}
