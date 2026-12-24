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
  Copy,
  Cpu,
  Gauge,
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

interface EnvResourceDraft {
  replicas: number;
  strategy: Strategy;
  cpu_request: string;
  cpu_limit: string;
  memory_request: string;
  memory_limit: string;
  enable_ingress: boolean;
  ingress_host: string;
  ingress_tls: boolean;
}

function defaultEnvDraft(envCode: string, appCode: string, stack: string): EnvResourceDraft {
  const hostSlug = appCode || "my-app";
  if (envCode === "prod") {
    const isJava = stack === "java";
    const isStatic = stack === "static";
    return {
      replicas: 2,
      strategy: "blue_green",
      cpu_request: isJava ? "1000m" : isStatic ? "250m" : "500m",
      cpu_limit: isJava ? "2000m" : isStatic ? "500m" : "1000m",
      memory_request: isJava ? "1Gi" : isStatic ? "256Mi" : "512Mi",
      memory_limit: isJava ? "2Gi" : isStatic ? "512Mi" : "1Gi",
      enable_ingress: true,
      ingress_host: `${hostSlug}.acme.dev`,
      ingress_tls: true,
    };
  }
  if (envCode === "staging") {
    return {
      replicas: 2,
      strategy: "blue_green",
      cpu_request: "500m",
      cpu_limit: "1000m",
      memory_request: "512Mi",
      memory_limit: "1Gi",
      enable_ingress: true,
      ingress_host: `${hostSlug}.staging.local`,
      ingress_tls: false,
    };
  }
  return {
    replicas: 1,
    strategy: "rolling",
    cpu_request: "250m",
    cpu_limit: "500m",
    memory_request: "256Mi",
    memory_limit: "512Mi",
    enable_ingress: envCode === "dev",
    ingress_host: `${hostSlug}.${envCode}.local`,
    ingress_tls: false,
  };
}

export default function CreateAppModal({ open, onClose, onCreated }: Props) {
  const [step, setStep] = useState<1 | 2 | 3 | 4>(1);
  const [stacks, setStacks] = useState<StackTemplateMeta[]>([]);
  const [projects, setProjects] = useState<Project[]>([]);
  const [teams, setTeams] = useState<Team[]>([]);
  const [members, setMembers] = useState<TeamMember[]>([]);
  const [envCatalog, setEnvCatalog] = useState<EnvironmentTemplate[]>([]);
  const [enabledEnvs, setEnabledEnvs] = useState<string[]>(["dev", "qa", "prod"]);
  const [activeEnvTab, setActiveEnvTab] = useState<string>("dev");

  // Step 1: Ownership & Repo
  const [name, setName] = useState("");
  const [code, setCode] = useState("");
  const [projectCode, setProjectCode] = useState("");
  const [primaryTeamId, setPrimaryTeamId] = useState("");
  const [collabTeamIds, setCollabTeamIds] = useState<string[]>([]);
  const [primaryOwner, setPrimaryOwner] = useState("");
  const [backupOwner, setBackupOwner] = useState("");
  const [tier, setTier] = useState("P1");
  const [repoURL, setRepoURL] = useState("");
  const [defaultBranch, setDefaultBranch] = useState("main");
  const [registryType, setRegistryType] = useState(REGISTRY_OPTIONS[0].value);
  const [imageRepo, setImageRepo] = useState("");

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

  // Step 3: Shared Port/Health + Per-Environment CPU / Memory / Replicas / Strategy / Ingress
  const [containerPort, setContainerPort] = useState<number>(8080);
  const [healthPath, setHealthPath] = useState("/healthz");
  const [envConfigs, setEnvConfigs] = useState<Record<string, EnvResourceDraft>>(() => ({
    dev: defaultEnvDraft("dev", "user-center", "go"),
    qa: defaultEnvDraft("qa", "user-center", "go"),
    staging: defaultEnvDraft("staging", "user-center", "go"),
    prod: defaultEnvDraft("prod", "user-center", "go"),
  }));

  // Step 4: Pipeline Preset
  const [pipelinePreset, setPipelinePreset] = useState<"standard" | "fast">("standard");
  const [copiedAllHint, setCopiedAllHint] = useState("");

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
        if (d.projects?.length) {
          setProjects(d.projects);
          setProjectCode((prev) => prev || d.projects[0].code);
        }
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

  const getEnvConfig = (envCode: string): EnvResourceDraft =>
    envConfigs[envCode] || defaultEnvDraft(envCode, code, dfConfig.stack);

  const updateEnvConfig = (envCode: string, patch: Partial<EnvResourceDraft>) => {
    setEnvConfigs((prev) => ({
      ...prev,
      [envCode]: {
        ...(prev[envCode] || defaultEnvDraft(envCode, code, dfConfig.stack)),
        ...patch,
      },
    }));
  };

  const handleToggleEnv = (envCode: string) => {
    setEnabledEnvs((prev) => {
      if (prev.includes(envCode)) {
        if (prev.length <= 1) return prev;
        const next = prev.filter((c) => c !== envCode);
        if (activeEnvTab === envCode) setActiveEnvTab(next[0]);
        return next;
      }
      if (!envConfigs[envCode]) {
        setEnvConfigs((cur) => ({
          ...cur,
          [envCode]: defaultEnvDraft(envCode, code, dfConfig.stack),
        }));
      }
      setActiveEnvTab(envCode);
      return [...prev, envCode];
    });
  };

  const handleCopyActiveToAll = () => {
    const src = getEnvConfig(activeEnvTab);
    setEnvConfigs((prev) => {
      const next = { ...prev };
      for (const ec of enabledEnvs) {
        if (ec === activeEnvTab) continue;
        const existing = prev[ec] || defaultEnvDraft(ec, code, dfConfig.stack);
        next[ec] = {
          ...existing,
          cpu_request: src.cpu_request,
          cpu_limit: src.cpu_limit,
          memory_request: src.memory_request,
          memory_limit: src.memory_limit,
          replicas: src.replicas,
        };
      }
      return next;
    });
    setCopiedAllHint(`已将 ${activeEnvTab} 的 CPU/内存/副本复制到全部已选环境`);
    setTimeout(() => setCopiedAllHint(""), 2200);
  };

  const handleCodeChange = (val: string) => {
    const clean = val.toLowerCase().replace(/[^a-z0-9-]/g, "");
    setCode(clean);
    const reg = REGISTRY_OPTIONS.find((r) => r.value === registryType) || REGISTRY_OPTIONS[0];
    if (clean) {
      setRepoURL(`https://github.com/acme/${clean}.git`);
      setImageRepo(`${reg.prefix}/${clean}`);
      setEnvConfigs((prev) => {
        const next: Record<string, EnvResourceDraft> = {};
        for (const [k, v] of Object.entries(prev)) {
          next[k] = {
            ...v,
            ingress_host: k === "prod" ? `${clean}.acme.dev` : `${clean}.${k}.local`,
          };
        }
        return next;
      });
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
    // Smartly adjust prod preset for Java (heavier) or Static (lighter) without forcing dev to be heavy
    if (meta.id === "java") {
      updateEnvConfig("prod", {
        cpu_request: "1000m",
        cpu_limit: "2000m",
        memory_request: "1Gi",
        memory_limit: "2Gi",
      });
    } else if (meta.id === "static") {
      updateEnvConfig("prod", {
        cpu_request: "250m",
        cpu_limit: "500m",
        memory_request: "256Mi",
        memory_limit: "512Mi",
      });
    }
  };

  const goToStep = (next: 1 | 2 | 3 | 4) => {
    if (next > 1 && (!name.trim() || !code.trim() || !repoURL.trim())) {
      setError("请填写应用名称、应用标识和 Git 仓库地址。");
      return;
    }
    setError("");
    setStep(next);
  };

  const handleSubmit = async () => {
    setSubmitting(true);
    setError("");
    try {
      const owner = primaryOwner || members.find((m) => m.team_id === primaryTeamId && (m.status || "active") === "active")?.display_name
        || members.find((m) => (m.status || "active") === "active")?.display_name || "";
      const owners = [owner, backupOwner].filter(
        (v, idx, arr) => Boolean(v) && arr.indexOf(v) === idx
      );
      const selectedEnvConfigs: Record<string, EnvResourceDraft> = {};
      for (const ec of enabledEnvs) {
        selectedEnvConfigs[ec] = getEnvConfig(ec);
      }
      const devCfg = getEnvConfig("dev");
      const prodCfg = getEnvConfig("prod");

      const res = await apiFetch(`${API_BASE}/apps`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          code,
          name: name.trim(),
          project_code: projectCode,
          primary_team_id: primaryTeamId,
          collab_team_ids: collabTeamIds.filter((id) => id !== primaryTeamId),
          primary_owner: owner,
          backup_owner: backupOwner,
          tier,
          owners,
          repo_url: repoURL.trim(),
          default_branch: defaultBranch,
          image_repository: imageRepo,
          registry_type: registryType,
          dockerfile: { ...dfConfig, port: containerPort },
          pipeline_preset: pipelinePreset,
          enabled_envs: enabledEnvs,
          env_configs: selectedEnvConfigs,
          dev_strategy: devCfg.strategy,
          prod_strategy: prodCfg.strategy,
          dev_replicas: devCfg.replicas,
          prod_replicas: prodCfg.replicas,
          container_port: containerPort,
          health_path: healthPath,
          cpu_request: prodCfg.cpu_request,
          cpu_limit: prodCfg.cpu_limit,
          memory_request: prodCfg.memory_request,
          memory_limit: prodCfg.memory_limit,
          enable_ingress: prodCfg.enable_ingress,
          ingress_host: prodCfg.ingress_host,
          ingress_tls: prodCfg.ingress_tls,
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

  const focusedEnvCode = enabledEnvs.includes(activeEnvTab) ? activeEnvTab : enabledEnvs[0] || "dev";
  const focusedEnvCfg = getEnvConfig(focusedEnvCode);
  const focusedEnvTpl = envCatalog.find((e) => e.code === focusedEnvCode);
  const focusedTotalCPULim = parseMilliCPU(focusedEnvCfg.cpu_limit) * focusedEnvCfg.replicas;
  const focusedTotalMemLim = parseMiMemory(focusedEnvCfg.memory_limit) * focusedEnvCfg.replicas;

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
              onClick={() => goToStep(s.num as 1 | 2 | 3 | 4)}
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
                  placeholder="例如：用户中心服务"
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
              <div className="sm:col-span-2">
                <label className="mb-1.5 block text-xs font-medium text-slate-300">
                  Git 代码仓库地址
                </label>
                <input
                  value={repoURL}
                  placeholder="https://github.com/acme/user-center.git"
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
              <details className="sm:col-span-2">
                <summary className="cursor-pointer text-sm text-slate-300">团队归属与治理（可选）</summary>
                <div className="mt-3 grid gap-4 sm:grid-cols-2">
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
                        <option value="">主：自动选择</option>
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
                </div>
              </details>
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

          {/* STEP 3: Select SRE Standard Environments + Per-Environment Resources */}
          {step === 3 && (
            <div className="space-y-4">
              {/* Shared Port & Health Path */}
              <div className="grid gap-3 rounded-xl border border-slate-800 bg-slate-900/40 p-3.5 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block text-xs text-slate-300">
                    应用容器监听端口（各环境共用）
                  </label>
                  <input
                    type="number"
                    min={1}
                    max={65535}
                    value={containerPort}
                    onChange={(e) => setContainerPort(Number(e.target.value) || 8080)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 font-mono text-xs text-white"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-slate-300">
                    HTTP 健康检查路径（各环境共用）
                  </label>
                  <input
                    value={healthPath}
                    onChange={(e) => setHealthPath(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 font-mono text-xs text-white"
                    placeholder="/healthz"
                  />
                </div>
              </div>

              {/* Opt-in Standard Environments managed by SRE */}
              {envCatalog.length > 0 && (
                <div>
                  <div className="mb-2 flex items-center justify-between text-xs">
                    <span className="font-medium text-slate-300">
                      1. 勾选启用的标准环境（已按环境特性自动配好默认规格，可逐个微调）
                    </span>
                    <span className="text-[11px] text-slate-500">
                      已选 {enabledEnvs.length} 个环境
                    </span>
                  </div>
                  <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                    {envCatalog.map((tpl) => {
                      const checked = enabledEnvs.includes(tpl.code);
                      const cfg = getEnvConfig(tpl.code);
                      return (
                        <button
                          key={tpl.code}
                          type="button"
                          onClick={() => handleToggleEnv(tpl.code)}
                          className={`rounded-xl border p-2.5 text-left transition ${
                            checked
                              ? "border-sky-500 bg-sky-500/15"
                              : "border-slate-800 bg-slate-900/50 opacity-70 hover:opacity-100"
                          }`}
                        >
                          <div className="flex items-center justify-between">
                            <span className="text-xs font-semibold text-white">{tpl.name}</span>
                            <span className="font-mono text-[10px] text-sky-300">
                              {checked ? "✓" : "+"} {tpl.code}
                            </span>
                          </div>
                          <div className="mt-1 font-mono text-[10px] text-slate-400">
                            {checked
                              ? `${cfg.replicas}副本 · ${cfg.cpu_limit} / ${cfg.memory_limit}`
                              : tpl.cluster}
                          </div>
                        </button>
                      );
                    })}
                  </div>
                </div>
              )}

              {/* Per-Environment Tab Bar + Editor */}
              <div className="rounded-xl border border-slate-800 bg-slate-900/40 p-4 space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-800 pb-3">
                  <div className="flex flex-wrap items-center gap-1.5">
                    {enabledEnvs.map((ec) => {
                      const tpl = envCatalog.find((e) => e.code === ec);
                      const active = focusedEnvCode === ec;
                      return (
                        <button
                          key={ec}
                          type="button"
                          onClick={() => setActiveEnvTab(ec)}
                          className={`rounded-lg px-3 py-1.5 text-xs font-medium transition ${
                            active
                              ? "bg-sky-500 text-white"
                              : "border border-slate-800 bg-slate-900 text-slate-400 hover:text-white"
                          }`}
                        >
                          {tpl?.name || ec} ({ec})
                        </button>
                      );
                    })}
                  </div>
                  {enabledEnvs.length > 1 && (
                    <button
                      type="button"
                      onClick={handleCopyActiveToAll}
                      className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1 text-[11px] text-slate-300 hover:border-sky-500 hover:text-white"
                    >
                      <Copy className="h-3 w-3" />
                      将此环境规格复制到全部已选环境
                    </button>
                  )}
                </div>

                {copiedAllHint && (
                  <div className="rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-1.5 text-xs text-emerald-300">
                    ✓ {copiedAllHint}
                  </div>
                )}

                {/* Quick Tier Presets for focused env */}
                <div>
                  <div className="mb-2 flex flex-wrap items-center justify-between gap-2 text-xs">
                    <span className="inline-flex items-center gap-1.5 font-medium text-slate-300">
                      <Cpu className="h-3.5 w-3.5 text-sky-400" />
                      {focusedEnvTpl?.name || focusedEnvCode} 单 Pod 规格档位
                    </span>
                    {focusedEnvTpl && (
                      <span className="font-mono text-[11px] text-slate-400">
                        运维上限：≤ {focusedEnvTpl.max_cpu_limit} / {focusedEnvTpl.max_memory_limit} · 最多 {focusedEnvTpl.max_replicas} 副本
                      </span>
                    )}
                  </div>
                  <div className="grid gap-2 sm:grid-cols-3">
                    {RESOURCE_PRESETS.map((preset) => {
                      const active =
                        focusedEnvCfg.cpu_limit === preset.cpu_limit &&
                        focusedEnvCfg.memory_limit === preset.memory_limit;
                      return (
                        <button
                          key={preset.id}
                          type="button"
                          onClick={() =>
                            updateEnvConfig(focusedEnvCode, {
                              cpu_request: preset.cpu_request,
                              cpu_limit: preset.cpu_limit,
                              memory_request: preset.memory_request,
                              memory_limit: preset.memory_limit,
                            })
                          }
                          className={`rounded-lg border p-2.5 text-left transition ${
                            active
                              ? "border-sky-500 bg-sky-500/15"
                              : "border-slate-800 bg-slate-900/60 hover:border-slate-700"
                          }`}
                        >
                          <div className="text-xs font-semibold text-white">{preset.label}</div>
                          <div className="mt-0.5 font-mono text-[11px] text-emerald-300">
                            {preset.cpu_request}~{preset.cpu_limit} · {preset.memory_request}~
                            {preset.memory_limit}
                          </div>
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Exact CPU / Memory / Replicas / Strategy for focused env */}
                <div className="grid gap-3 sm:grid-cols-4">
                  <div>
                    <label className="mb-1 block text-[11px] text-slate-400">CPU 保障</label>
                    <input
                      value={focusedEnvCfg.cpu_request}
                      onChange={(e) =>
                        updateEnvConfig(focusedEnvCode, { cpu_request: e.target.value })
                      }
                      className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-xs text-white"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-[11px] text-slate-400">CPU 上限</label>
                    <input
                      value={focusedEnvCfg.cpu_limit}
                      onChange={(e) =>
                        updateEnvConfig(focusedEnvCode, { cpu_limit: e.target.value })
                      }
                      className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-xs text-white"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-[11px] text-slate-400">内存保障</label>
                    <input
                      value={focusedEnvCfg.memory_request}
                      onChange={(e) =>
                        updateEnvConfig(focusedEnvCode, { memory_request: e.target.value })
                      }
                      className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-xs text-white"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-[11px] text-slate-400">内存上限</label>
                    <input
                      value={focusedEnvCfg.memory_limit}
                      onChange={(e) =>
                        updateEnvConfig(focusedEnvCode, { memory_limit: e.target.value })
                      }
                      className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-xs text-white"
                    />
                  </div>
                </div>

                <div className="grid gap-3 sm:grid-cols-2">
                  <div>
                    <label className="mb-1 block text-[11px] text-slate-400">
                      {focusedEnvTpl?.name || focusedEnvCode} 副本数 (Replicas)
                    </label>
                    <input
                      type="number"
                      min={1}
                      max={focusedEnvTpl?.max_replicas || 50}
                      value={focusedEnvCfg.replicas}
                      onChange={(e) =>
                        updateEnvConfig(focusedEnvCode, {
                          replicas: Math.max(1, Number(e.target.value) || 1),
                        })
                      }
                      className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-xs text-white"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-[11px] text-slate-400">
                      {focusedEnvTpl?.name || focusedEnvCode} 发布策略
                    </label>
                    <select
                      value={focusedEnvCfg.strategy}
                      onChange={(e) =>
                        updateEnvConfig(focusedEnvCode, { strategy: e.target.value as Strategy })
                      }
                      className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-white"
                    >
                      <option value="rolling">滚动发布 (Rolling)</option>
                      <option value="blue_green">蓝绿发布 (Blue-Green · 秒级切流)</option>
                      <option value="canary">金丝雀发布 (Canary · 灰度放量)</option>
                    </select>
                  </div>
                </div>

                {/* Per-Environment Ingress */}
                <div className="rounded-lg border border-slate-800 bg-slate-950/60 p-3">
                  <div className="flex items-center justify-between">
                    <span className="inline-flex items-center gap-1.5 text-xs text-slate-300">
                      <Globe className="h-3.5 w-3.5 text-sky-400" />
                      {focusedEnvTpl?.name || focusedEnvCode} 域名访问 (Ingress)
                    </span>
                    <label className="inline-flex cursor-pointer items-center gap-1.5 text-xs text-slate-300">
                      <input
                        type="checkbox"
                        checked={focusedEnvCfg.enable_ingress}
                        onChange={(e) =>
                          updateEnvConfig(focusedEnvCode, { enable_ingress: e.target.checked })
                        }
                        className="h-3.5 w-3.5 accent-sky-500"
                      />
                      开启域名
                    </label>
                  </div>
                  {focusedEnvCfg.enable_ingress && (
                    <div className="mt-2.5 flex flex-wrap items-center gap-3">
                      <input
                        value={focusedEnvCfg.ingress_host}
                        onChange={(e) =>
                          updateEnvConfig(focusedEnvCode, { ingress_host: e.target.value })
                        }
                        className="flex-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-xs text-white"
                      />
                      <label className="inline-flex cursor-pointer items-center gap-1.5 text-xs text-slate-300">
                        <input
                          type="checkbox"
                          checked={focusedEnvCfg.ingress_tls}
                          onChange={(e) =>
                            updateEnvConfig(focusedEnvCode, { ingress_tls: e.target.checked })
                          }
                          className="h-3.5 w-3.5 accent-sky-500"
                        />
                        HTTPS (TLS)
                      </label>
                    </div>
                  )}
                </div>

                {/* Live Quota Estimator for focused env */}
                <div className="flex items-start gap-2 rounded-lg border border-sky-500/30 bg-sky-500/10 px-3.5 py-2 text-xs text-sky-200">
                  <Gauge className="mt-0.5 h-3.5 w-3.5 shrink-0 text-sky-400" aria-hidden="true" />
                  <div>
                    <strong>{focusedEnvTpl?.name || focusedEnvCode} 预计总配额</strong>：
                    {focusedEnvCfg.replicas} 副本 × (CPU <span className="font-mono">{focusedEnvCfg.cpu_limit}</span> / 内存{" "}
                    <span className="font-mono">{focusedEnvCfg.memory_limit}</span>) = 最高{" "}
                    <strong className="font-mono">{formatTotalCPU(focusedTotalCPULim)}</strong> CPU、
                    <strong className="font-mono">{formatTotalMem(focusedTotalMemLim)}</strong> 内存
                    {focusedEnvCfg.strategy === "blue_green" ? "（蓝绿切流瞬间临时占用双倍资源）" : ""}
                  </div>
                </div>
              </div>
            </div>
          )}

          {/* STEP 4: Pipeline Preset & Final Per-Env Review */}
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

              {/* Final Review Summary Card with Per-Environment Breakdown */}
              <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-4 text-xs space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="font-semibold text-white">创建前各环境差异化配置总览</span>
                  <span className="text-slate-400">
                    端口 <span className="font-mono text-slate-200">{containerPort}</span> · 探针{" "}
                    <span className="font-mono text-slate-200">{healthPath}</span>
                  </span>
                </div>
                <div className="grid gap-2 text-slate-300 sm:grid-cols-2">
                  <div>
                    应用：<span className="font-semibold text-white">{name}</span>（
                    <span className="font-mono text-sky-300">{code}</span> · {tier}）
                  </div>
                  <div>
                    归属小组与负责人：
                    {teams.find((t) => t.id === primaryTeamId)?.name || primaryTeamId}
                    {collabTeamIds.length > 0 ? ` (+${collabTeamIds.length} 协责组)` : ""} · 主：
                    {primaryOwner || "自动选择"}
                    {backupOwner ? ` / 备：${backupOwner}` : ""}
                  </div>
                </div>
                <div className="overflow-x-auto rounded-lg border border-slate-800">
                  <table className="w-full text-left text-[11px]">
                    <thead className="bg-slate-950/60 text-slate-400">
                      <tr>
                        <th className="px-3 py-2">环境</th>
                        <th className="px-3 py-2">副本</th>
                        <th className="px-3 py-2">CPU (保/限)</th>
                        <th className="px-3 py-2">内存 (保/限)</th>
                        <th className="px-3 py-2">策略</th>
                        <th className="px-3 py-2">域名</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-slate-800/80">
                      {enabledEnvs.map((ec) => {
                        const cfg = getEnvConfig(ec);
                        const tpl = envCatalog.find((e) => e.code === ec);
                        return (
                          <tr key={ec}>
                            <td className="px-3 py-2 font-medium text-white">
                              {tpl?.name || ec} <span className="font-mono text-slate-400">({ec})</span>
                            </td>
                            <td className="px-3 py-2 font-mono text-slate-200">{cfg.replicas}</td>
                            <td className="px-3 py-2 font-mono text-emerald-300">
                              {cfg.cpu_request} / {cfg.cpu_limit}
                            </td>
                            <td className="px-3 py-2 font-mono text-emerald-300">
                              {cfg.memory_request} / {cfg.memory_limit}
                            </td>
                            <td className="px-3 py-2 text-slate-300">{cfg.strategy}</td>
                            <td className="px-3 py-2 font-mono text-slate-400">
                              {cfg.enable_ingress
                                ? `${cfg.ingress_tls ? "https://" : "http://"}${cfg.ingress_host}`
                                : "仅集群内访问"}
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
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
              onClick={() => goToStep((step + 1) as 2 | 3 | 4)}
              className="inline-flex items-center gap-1.5 rounded-lg bg-sky-500 px-5 py-2 text-xs font-semibold text-white hover:bg-sky-400"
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
