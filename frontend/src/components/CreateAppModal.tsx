"use client";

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
} from "lucide-react";
import {
  API_BASE,
  AppSummary,
  DockerfileConfig,
  Project,
  RenderedDockerfile,
  StackTemplateMeta,
  Strategy,
} from "@/lib/types";

interface Props {
  open: boolean;
  onClose: () => void;
  onCreated: (app: AppSummary) => void;
}

const REGISTRY_OPTIONS = [
  { label: "GitHub Container Registry (GHCR)", value: "ghcr (OCI V2)", prefix: "ghcr.io/acme" },
  { label: "Harbor 自建镜像仓库", value: "harbor (OCI V2)", prefix: "harbor.internal/apps" },
  { label: "Docker Hub", value: "dockerhub (OCI V2)", prefix: "docker.io/acme" },
  { label: "阿里云容器镜像服务 (ACR)", value: "aliyun-acr (OCI V2)", prefix: "registry.cn-hangzhou.aliyuncs.com/acme" },
  { label: "腾讯云容器镜像服务 (TCR)", value: "tencent-tcr (OCI V2)", prefix: "ccr.ccs.tencentyun.com/acme" },
];

export default function CreateAppModal({ open, onClose, onCreated }: Props) {
  const [step, setStep] = useState<1 | 2 | 3>(1);
  const [stacks, setStacks] = useState<StackTemplateMeta[]>([]);
  const [projects, setProjects] = useState<Project[]>([]);

  // Step 1
  const [name, setName] = useState("用户中心服务");
  const [code, setCode] = useState("user-center");
  const [projectCode, setProjectCode] = useState("trade-center");
  const [tier, setTier] = useState("P1");
  const [ownerInput, setOwnerInput] = useState("张伟, 李敏");
  const [repoURL, setRepoURL] = useState("https://github.com/acme/user-center.git");
  const [defaultBranch, setDefaultBranch] = useState("main");
  const [registryType, setRegistryType] = useState(REGISTRY_OPTIONS[0].value);
  const [imageRepo, setImageRepo] = useState("ghcr.io/acme/user-center");

  // Step 2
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

  // Step 3
  const [pipelinePreset, setPipelinePreset] = useState<"standard" | "fast">("standard");
  const [prodStrategy, setProdStrategy] = useState<Strategy>("blue_green");
  const [healthPath, setHealthPath] = useState("/healthz");

  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!open) return;
    fetch(`${API_BASE}/templates/dockerfile`)
      .then((r) => r.json())
      .then((d) => {
        if (d.stacks?.length) {
          setStacks(d.stacks);
        }
      })
      .catch(() => {});
    fetch(`${API_BASE}/projects`)
      .then((r) => r.json())
      .then((d) => {
        if (d.projects?.length) {
          setProjects(d.projects);
        }
      })
      .catch(() => {});
  }, [open]);

  useEffect(() => {
    if (!open || dfConfig.mode !== "template") return;
    const timer = setTimeout(() => {
      fetch(`${API_BASE}/templates/dockerfile/render`, {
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
  };

  const handleSubmit = async () => {
    setSubmitting(true);
    setError("");
    try {
      const owners = ownerInput
        .split(/[,，、]/)
        .map((s) => s.trim())
        .filter(Boolean);
      const res = await fetch(`${API_BASE}/apps`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          code,
          name,
          project_code: projectCode,
          tier,
          owners,
          repo_url: repoURL,
          default_branch: defaultBranch,
          image_repository: imageRepo,
          registry_type: registryType,
          dockerfile: dfConfig,
          pipeline_preset: pipelinePreset,
          prod_strategy: prodStrategy,
          container_port: dfConfig.port || 8080,
          health_path: healthPath,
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

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm">
      <div className="flex max-h-[90vh] w-full max-w-4xl flex-col overflow-hidden rounded-2xl border border-slate-700/80 bg-[#0d1425] shadow-2xl">
        {/* Header */}
        <div className="flex items-center justify-between border-b border-slate-800 px-6 py-4">
          <div className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-sky-500/20 text-sky-400">
              <Sparkles className="h-4 w-4" />
            </div>
            <div>
              <h2 className="text-base font-semibold text-white">新建 K8s 应用向导</h2>
              <p className="text-xs text-slate-400">
                3 步完成仓库绑定、Dockerfile 模板与默认 CI/CD 流水线配置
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

        {/* Step Indicator */}
        <div className="grid grid-cols-3 border-b border-slate-800 bg-slate-900/50 px-6 py-3 text-xs">
          {[
            { num: 1, label: "1. 应用与镜像仓库" },
            { num: 2, label: "2. Dockerfile 构建方式" },
            { num: 3, label: "3. 流水线与发布策略" },
          ].map((s) => (
            <button
              key={s.num}
              onClick={() => setStep(s.num as 1 | 2 | 3)}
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
              <div className="sm:col-span-2">
                <label className="mb-1.5 block text-xs font-medium text-slate-300">
                  服务负责人 / 默认审批人（逗号分隔，1–2 人最佳）
                </label>
                <input
                  value={ownerInput}
                  onChange={(e) => setOwnerInput(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-sm text-white focus:border-sky-500 focus:outline-none"
                  placeholder="例如：张伟, 李敏"
                />
              </div>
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
                          value={dfConfig.port}
                          onChange={(e) =>
                            setDfConfig((p) => ({ ...p, port: Number(e.target.value) || 8080 }))
                          }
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

          {step === 3 && (
            <div className="space-y-5">
              <div>
                <div className="mb-2 text-xs font-medium text-slate-300">
                  初始 DAG 流水线模板（创建后随时可在「可视化流水线编辑」自由调整）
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
                    生产环境默认发布策略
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
                <div>
                  <label className="mb-1.5 block text-xs font-medium text-slate-300">
                    K8s 健康检查路径（自动生成就绪/存活探针）
                  </label>
                  <input
                    value={healthPath}
                    onChange={(e) => setHealthPath(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-sm text-white"
                    placeholder="/healthz"
                  />
                </div>
              </div>
            </div>
          )}
        </div>

        {/* Footer */}
        <div className="flex items-center justify-between border-t border-slate-800 px-6 py-4">
          <button
            onClick={() => (step > 1 ? setStep((step - 1) as 1 | 2) : onClose())}
            className="inline-flex items-center gap-1.5 rounded-lg border border-slate-700 px-4 py-2 text-xs font-medium text-slate-300 hover:bg-slate-800"
          >
            <ChevronLeft className="h-4 w-4" />
            {step === 1 ? "取消" : "上一步"}
          </button>

          {step < 3 ? (
            <button
              onClick={() => setStep((step + 1) as 2 | 3)}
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
