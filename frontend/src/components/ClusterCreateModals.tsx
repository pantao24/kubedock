"use client";

import Modal from "@/components/ui/Modal";
import { apiFetch, dryRunClusterYAML } from "@/lib/api";
import { API_BASE, ClusterNamespaceInfo, ClusterPermissionSummary, DryRunApplyResult } from "@/lib/types";
import {
  AlertCircle,
  CheckCircle2,
  Eye,
  EyeOff,
  FileCode2,
  FlaskConical,
  FolderOpen,
  HardDrive,
  KeyRound,
  Lock,
  Plus,
  Trash2
} from "lucide-react";
import React, { useEffect, useState } from "react";

import { canApplyKind, systemNamespaces } from "@/lib/clusterPermissions";

function editableNamespaces(list: ClusterNamespaceInfo[], allowed?: string[]): string[] {
  const names = (allowed ?? list.map(n => n.name)).filter(ns => !systemNamespaces.has(ns));
  return allowed === undefined && names.length === 0 ? ["default"] : names;
}

function defaultBizNamespace(selectedNs: string, options: string[]): string {
  return options.includes(selectedNs) ? selectedNs : options[0] ?? "";
}

function buildTemplates(ns: string): Record<string, { label: string; yaml: string }> {
  return {
    deployment: {
      label: "Deployment",
      yaml: `apiVersion: apps/v1
kind: Deployment
metadata:
  name: demo-service
  namespace: ${ns}
spec:
  replicas: 2
  selector:
    matchLabels:
      app: demo-service
  template:
    metadata:
      labels:
        app: demo-service
    spec:
      containers:
        - name: app
          image: nginx:1.27-alpine
          ports:
            - containerPort: 80
          resources:
            requests:
              cpu: 100m
              memory: 128Mi
            limits:
              cpu: 500m
              memory: 256Mi
`,
    },
    service: {
      label: "Service",
      yaml: `apiVersion: v1
kind: Service
metadata:
  name: demo-service
  namespace: ${ns}
spec:
  type: ClusterIP
  selector:
    app: demo-service
  ports:
    - name: http
      port: 80
      targetPort: 80
`,
    },
    ingress: {
      label: "Ingress",
      yaml: `apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: demo-service
  namespace: ${ns}
spec:
  ingressClassName: nginx
  rules:
    - host: demo.${ns}.local
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: demo-service
                port:
                  number: 80
`,
    },
    configmap: {
      label: "ConfigMap",
      yaml: `apiVersion: v1
kind: ConfigMap
metadata:
  name: demo-config
  namespace: ${ns}
data:
  APP_ENV: ${ns}
  LOG_LEVEL: info
`,
    },
    secret: {
      label: "Secret",
      yaml: `apiVersion: v1
kind: Secret
metadata:
  name: demo-secret
  namespace: ${ns}
type: Opaque
stringData:
  API_TOKEN: replace-with-real-token
`,
    },
    pvc: {
      label: "PVC 存储卷",
      yaml: `apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: demo-data
  namespace: ${ns}
spec:
  accessModes:
    - ReadWriteOnce
  resources:
    requests:
      storage: 5Gi
`,
    },
  };
}

export function ApplyYAMLModal({
  open,
  clusterId,
  namespaces,
  clusterPerms,
  allowedNamespaces,
  selectedNs,
  onClose,
  onSuccess,
}: {
  open: boolean;
  clusterId: string;
  namespaces: ClusterNamespaceInfo[];
  clusterPerms: ClusterPermissionSummary;
  allowedNamespaces?: string[];
  selectedNs: string;
  onClose: () => void;
  onSuccess: (msg: string) => void;
}) {
  const nsOptions = editableNamespaces(namespaces, allowedNamespaces);
  const initialNs = defaultBizNamespace(selectedNs, nsOptions);
  const [defaultNs, setDefaultNs] = useState(initialNs);
  const [activeTpl, setActiveTpl] = useState("deployment");
  const [yamlText, setYamlText] = useState("");
  const [saving, setSaving] = useState(false);
  const [dryRunning, setDryRunning] = useState(false);
  const [dryRunResult, setDryRunResult] = useState<DryRunApplyResult | null>(null);
  const [err, setErr] = useState("");

  useEffect(() => {
    if (!open) return;
    setErr("");
    setDryRunResult(null);
    setDefaultNs(initialNs);
    const tpls = buildTemplates(initialNs);
    const first = Object.keys(tpls).find((kind) => canApplyKind(clusterPerms, initialNs, kind)) ?? "";
    setActiveTpl(first);
    setYamlText(tpls[first]?.yaml ?? "");
  }, [open, initialNs, clusterPerms]);

  if (!open) return null;

  const templates = buildTemplates(defaultNs);

  const handleDryRun = async () => {
    if (!nsOptions.includes(defaultNs) || !yamlText.trim()) return;
    setDryRunning(true);
    setErr("");
    try {
      const res = await dryRunClusterYAML(clusterId, yamlText, defaultNs);
      setDryRunResult(res);
    } catch (error) {
      setDryRunResult({
        dry_run: true,
        valid: false,
        resources: [],
        warnings: [],
        error: error instanceof Error ? error.message : "Dry-Run 预检失败，请检查语法或权限",
      });
    } finally {
      setDryRunning(false);
    }
  };

  const handleApply = async () => {
    if (!nsOptions.includes(defaultNs)) return;
    setSaving(true);
    setErr("");
    try {
      const res = await apiFetch(`${API_BASE}/clusters/${clusterId}/apply`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ yaml: yamlText, default_namespace: defaultNs }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setErr(data.error || "下发 YAML 失败，请检查语法或权限");
        return;
      }
      const actionLabel = data.action === "created" ? "创建" : "更新";
      onSuccess(`已成功${actionLabel} ${data.kind} ${data.namespace ? `${data.namespace}/` : ""}${data.name}`);
      onClose();
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      title="通过 YAML 创建 / 更新 K8s 资源"
      icon={<FileCode2 className="h-4 w-4 text-sky-400" />}
      size="2xl"
      description="支持 Server-Side Dry-Run 预检校验后再正式下发。提交时将按清单中的实际资源和命名空间再次校验权限。"
      busy={saving || dryRunning}
      onClose={onClose}
    >
      <div className="flex min-h-0 flex-col overflow-auto">

        <div className="flex flex-wrap items-center gap-1.5 border-b border-slate-800 px-5 py-2.5">
          <select aria-label="默认命名空间" value={defaultNs} className="rounded-lg border border-slate-700 bg-slate-900 px-2 py-1 text-xs text-white"
            onChange={(e) => {
              const next = e.target.value;
              setDefaultNs(next);
              setDryRunResult(null);
              // Only replace untouched generated templates. User-provided YAML is authoritative.
              const nextTemplates = buildTemplates(next);
              const kind = canApplyKind(clusterPerms, next, activeTpl)
                ? activeTpl
                : (Object.keys(nextTemplates).find((k) => canApplyKind(clusterPerms, next, k)) ?? "");
              if (yamlText === templates[activeTpl]?.yaml) setYamlText(nextTemplates[kind]?.yaml ?? "");
              setActiveTpl(kind);
            }}>
            {nsOptions.map(ns => <option key={ns}>{ns}</option>)}
          </select>
          <span className="mr-1 text-[11px] text-slate-400">资源模板</span>
          {Object.entries(templates).filter(([key]) => canApplyKind(clusterPerms, defaultNs, key)).map(([key, tpl]) => (
            <button
              key={key}
              type="button"
              onClick={() => {
                setActiveTpl(key);
                setYamlText(tpl.yaml);
                setErr("");
                setDryRunResult(null);
              }}
              className={`rounded-md border px-2.5 py-1 text-[11px] font-medium transition ${
                activeTpl === key
                  ? "border-sky-500/50 bg-sky-500/15 text-sky-300"
                  : "border-slate-800 bg-slate-900/60 text-slate-400 hover:text-white"
              }`}
            >
              {tpl.label}
            </button>
          ))}
        </div>

        <div className="flex flex-1 flex-col gap-3 overflow-y-auto p-5">
          {err && (
            <div className="flex items-start gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-3.5 py-2.5 text-xs text-rose-200">
              <AlertCircle className="mt-0.5 h-4 w-4 shrink-0 text-rose-400" />
              <span>{err}</span>
            </div>
          )}

          {dryRunResult && (
            <div
              className={`space-y-2 rounded-xl border p-3.5 text-xs ${
                dryRunResult.valid
                  ? "border-emerald-500/35 bg-emerald-500/10 text-emerald-200"
                  : "border-rose-500/35 bg-rose-500/10 text-rose-200"
              }`}
            >
              <div className="flex flex-wrap items-center justify-between gap-2 font-semibold">
                <span className="inline-flex items-center gap-1.5">
                  {dryRunResult.valid ? (
                    <CheckCircle2 className="h-4 w-4 text-emerald-400" />
                  ) : (
                    <AlertCircle className="h-4 w-4 text-rose-400" />
                  )}
                  {dryRunResult.valid
                    ? "Server-Side Dry-Run 预检通过（未修改集群状态）"
                    : "Server-Side Dry-Run 预检未通过"}
                </span>
                {dryRunResult.resources?.length > 0 && (
                  <span className="font-mono text-[11px] opacity-80">
                    共校验 {dryRunResult.resources.length} 个资源
                  </span>
                )}
              </div>

              {dryRunResult.error && (
                <p className="font-mono text-[11px] text-rose-200">{dryRunResult.error}</p>
              )}

              {dryRunResult.resources?.length > 0 && (
                <div className="space-y-1">
                  {dryRunResult.resources.map((item, idx) => (
                    <div
                      key={`${item.kind}-${item.namespace}-${item.name}-${idx}`}
                      className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-800/80 bg-slate-950/60 px-2.5 py-1.5 font-mono text-[11px]"
                    >
                      <span className="text-slate-200">
                        {item.kind} {item.namespace ? `${item.namespace}/` : ""}{item.name}
                      </span>
                      <span className={item.valid ? "text-emerald-300" : "text-rose-300"}>
                        {item.valid
                          ? item.action === "created"
                            ? "预计创建 (created)"
                            : "预计更新 (updated)"
                          : item.error || "校验失败"}
                      </span>
                    </div>
                  ))}
                </div>
              )}

              {dryRunResult.warnings?.length > 0 && (
                <ul className="list-disc space-y-0.5 pl-4 text-[11px] text-amber-200">
                  {dryRunResult.warnings.map((w, idx) => (
                    <li key={idx}>{w}</li>
                  ))}
                </ul>
              )}
            </div>
          )}

          <p className="text-xs text-slate-400">YAML 中的 metadata.namespace 优先于默认命名空间，建议先点击「Dry-Run 预检」核对资源变更。</p>
          <textarea
            value={yamlText}
            onChange={(e) => {
              setYamlText(e.target.value);
              setDryRunResult(null);
            }}
            rows={18}
            spellCheck={false}
            className="min-h-[320px] w-full flex-1 rounded-xl border border-slate-700 bg-[#070b14] p-4 font-mono text-xs leading-5 text-slate-200"
          />
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-slate-800 px-5 py-3">
          <button
            type="button"
            disabled={saving || dryRunning || !nsOptions.includes(defaultNs) || !yamlText.trim()}
            onClick={() => void handleDryRun()}
            className="inline-flex items-center gap-1.5 rounded-lg border border-sky-500/40 bg-sky-500/10 px-3.5 py-1.5 text-xs font-medium text-sky-300 transition hover:bg-sky-500/20 disabled:opacity-50"
          >
            <FlaskConical className="h-3.5 w-3.5" />
            {dryRunning ? "Dry-Run 预检中..." : "Dry-Run 预检"}
          </button>

          <div className="flex items-center gap-2">
            <button
              type="button"
              disabled={saving || dryRunning}
              onClick={onClose}
              className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300 hover:bg-slate-800"
            >
              取消
            </button>
            <button
              type="button"
              disabled={saving || dryRunning || !nsOptions.includes(defaultNs) || !yamlText.trim()}
              onClick={handleApply}
              className="rounded-lg bg-sky-500 px-4 py-1.5 text-xs font-medium text-white hover:bg-sky-400 disabled:opacity-50"
            >
              {saving
                ? "下发中..."
                : dryRunResult?.valid
                ? "预检通过 · 立即 Apply"
                : "立即 Apply 到集群"}
            </button>
          </div>
        </div>
      </div>
    </Modal>
  );
}

export function ConfigMapFormModal({
  open,
  clusterId,
  namespaces,
  allowedNamespaces,
  selectedNs,
  onClose,
  onSuccess,
}: {
  open: boolean;
  clusterId: string;
  namespaces: ClusterNamespaceInfo[];
  allowedNamespaces?: string[];
  selectedNs: string;
  onClose: () => void;
  onSuccess: (msg: string) => void;
}) {
  const nsOptions = editableNamespaces(namespaces, allowedNamespaces);
  const initialNs = defaultBizNamespace(selectedNs, nsOptions);
  const [ns, setNs] = useState(initialNs);
  const [name, setName] = useState("");
  const [rows, setRows] = useState<Array<{ key: string; value: string }>>([
    { key: "APP_ENV", value: "production" },
    { key: "LOG_LEVEL", value: "info" },
  ]);
  const [saving, setSaving] = useState(false);
  const [err, setErr] = useState("");

  useEffect(() => {
    if (!open) return;
    setNs(initialNs);
    setName("");
    setRows([
      { key: "APP_ENV", value: "production" },
      { key: "LOG_LEVEL", value: "info" },
    ]);
    setErr("");
  }, [open, initialNs]);

  if (!open) return null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!nsOptions.includes(ns)) return;
    setSaving(true);
    setErr("");
    const data: Record<string, string> = {};
    for (const r of rows) {
      if (r.key.trim()) data[r.key.trim()] = r.value;
    }
    try {
      const res = await apiFetch(
        `${API_BASE}/clusters/${clusterId}/configmaps/${encodeURIComponent(ns)}/${encodeURIComponent(name.trim())}`,
        {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ data }),
        }
      );
      const body = await res.json().catch(() => ({}));
      if (!res.ok) {
        setErr(body.error || "保存 ConfigMap 失败");
        return;
      }
      onSuccess(`已${body.action === "created" ? "新建" : "更新"} ConfigMap ${ns}/${name.trim()}`);
      onClose();
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal title="新建 ConfigMap 配置字典" icon={<FileCode2 className="h-4 w-4 text-sky-400" />} size="xl" busy={saving} onClose={onClose}>
      <form
        onSubmit={handleSubmit}
        className="flex min-h-0 flex-col overflow-auto"
      >

        <div className="flex-1 space-y-4 overflow-y-auto p-5 text-xs">
          {err && (
            <div className="flex items-center gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-rose-200">
              <AlertCircle className="h-4 w-4 shrink-0 text-rose-400" />
              {err}
            </div>
          )}
          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <label className="mb-1 block text-slate-300">目标命名空间</label>
              <select
                value={ns}
                onChange={(e) => setNs(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
              >
                {nsOptions.map((item) => (
                  <option key={item} value={item}>{item}</option>
                ))}
              </select>
            </div>
            <div>
              <label className="mb-1 block text-slate-300">ConfigMap 名称</label>
              <input
                required
                value={name}
                onChange={(e) => setName(e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, ""))}
                placeholder="例如：order-api-extra-config"
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
              />
            </div>
          </div>

          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <span className="font-medium text-slate-300">配置键值对（支持普通键值或多行配置文件）</span>
              <button
                type="button"
                onClick={() => setRows((prev) => [...prev, { key: "", value: "" }])}
                className="inline-flex items-center gap-1 rounded-md border border-slate-700 px-2 py-1 text-[11px] text-sky-300 hover:bg-slate-800"
              >
                <Plus className="h-3 w-3" />
                添加配置项
              </button>
            </div>
            {rows.map((row, idx) => (
              <div key={idx} className="grid gap-2 rounded-xl border border-slate-800 bg-slate-900/50 p-3 sm:grid-cols-12">
                <input
                  value={row.key}
                  onChange={(e) =>
                    setRows((prev) => prev.map((r, i) => (i === idx ? { ...r, key: e.target.value } : r)))
                  }
                  placeholder="Key（例如 application.yaml）"
                  className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 font-mono text-xs text-white sm:col-span-4"
                />
                <textarea
                  rows={2}
                  value={row.value}
                  onChange={(e) =>
                    setRows((prev) => prev.map((r, i) => (i === idx ? { ...r, value: e.target.value } : r)))
                  }
                  placeholder="Value"
                  className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 font-mono text-xs text-white sm:col-span-7"
                />
                <div className="flex items-start justify-end sm:col-span-1">
                  <button aria-label="删除配置项"
                    type="button"
                    onClick={() => setRows((prev) => prev.filter((_, i) => i !== idx))}
                    className="rounded p-1.5 text-slate-500 hover:bg-slate-800 hover:text-rose-400"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        </div>

        <div className="flex justify-end gap-2 border-t border-slate-800 px-5 py-3">
          <button type="button" onClick={onClose} className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300 hover:bg-slate-800">
            取消
          </button>
          <button
            type="submit"
            disabled={saving || !nsOptions.includes(ns) || !name.trim()}
            className="rounded-lg bg-sky-500 px-4 py-1.5 text-xs font-medium text-white hover:bg-sky-400 disabled:opacity-50"
          >
            {saving ? "保存中..." : "创建 ConfigMap"}
          </button>
        </div>
      </form>
    </Modal>
  );
}

export function SecretFormModal({
  open,
  clusterId,
  namespaces,
  allowedNamespaces,
  selectedNs,
  onClose,
  onSuccess,
}: {
  open: boolean;
  clusterId: string;
  namespaces: ClusterNamespaceInfo[];
  allowedNamespaces?: string[];
  selectedNs: string;
  onClose: () => void;
  onSuccess: (msg: string) => void;
}) {
  const nsOptions = editableNamespaces(namespaces, allowedNamespaces);
  const initialNs = defaultBizNamespace(selectedNs, nsOptions);
  const [ns, setNs] = useState(initialNs);
  const [name, setName] = useState("");
  const [secretType, setSecretType] = useState("Opaque");
  const [showPlain, setShowPlain] = useState(false);
  const [rows, setRows] = useState<Array<{ key: string; value: string }>>([
    { key: "DB_PASSWORD", value: "" },
  ]);
  const [saving, setSaving] = useState(false);
  const [err, setErr] = useState("");

  useEffect(() => {
    if (!open) return;
    setNs(initialNs);
    setName("");
    setSecretType("Opaque");
    setShowPlain(false);
    setRows([{ key: "DB_PASSWORD", value: "" }]);
    setErr("");
  }, [open, initialNs]);

  if (!open) return null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!nsOptions.includes(ns)) return;
    setSaving(true);
    setErr("");
    const setData: Record<string, string> = {};
    for (const r of rows) {
      if (r.key.trim()) setData[r.key.trim()] = r.value;
    }
    try {
      const res = await apiFetch(
        `${API_BASE}/clusters/${clusterId}/secrets/${encodeURIComponent(ns)}/${encodeURIComponent(name.trim())}`,
        {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ type: secretType, set_data: setData }),
        }
      );
      const body = await res.json().catch(() => ({}));
      if (!res.ok) {
        setErr(body.error || "保存 Secret 失败");
        return;
      }
      onSuccess(`已安全写入 Secret ${ns}/${name.trim()}（共 ${body.secret?.key_count || Object.keys(setData).length} 个脱敏键）`);
      onClose();
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      title="新建 Secret 加密凭据（自动编码，无需手写 Base64）"
      icon={<KeyRound className="h-4 w-4 text-sky-400" />}
      size="xl"
      busy={saving}
      onClose={onClose}
    >
      <form
        onSubmit={handleSubmit}
        className="flex min-h-0 flex-col overflow-auto"
      >

        <div className="flex-1 space-y-4 overflow-y-auto p-5 text-xs">
          <div className="flex items-center gap-2 rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-emerald-200">
            <Lock className="h-4 w-4 shrink-0 text-emerald-400" />
            保存后密文直接写入 Kubernetes Secret，列表页与审计日志永不回显明文。
          </div>
          {err && (
            <div className="flex items-center gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-rose-200">
              <AlertCircle className="h-4 w-4 shrink-0 text-rose-400" />
              {err}
            </div>
          )}

          <div className="grid gap-3 sm:grid-cols-3">
            <div>
              <label className="mb-1 block text-slate-300">目标命名空间</label>
              <select
                value={ns}
                onChange={(e) => setNs(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
              >
                {nsOptions.map((item) => (
                  <option key={item} value={item}>{item}</option>
                ))}
              </select>
            </div>
            <div>
              <label className="mb-1 block text-slate-300">Secret 名称</label>
              <input
                required
                value={name}
                onChange={(e) => setName(e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, ""))}
                placeholder="例如：mysql-credentials"
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
              />
            </div>
            <div>
              <label className="mb-1 block text-slate-300">凭据类型</label>
              <select
                value={secretType}
                onChange={(e) => setSecretType(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
              >
                <option value="Opaque">Opaque（通用密钥）</option>
                <option value="kubernetes.io/tls">kubernetes.io/tls（证书）</option>
              </select>
            </div>
          </div>

          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <span className="font-medium text-slate-300">密钥键值对（直接输入明文即可）</span>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => setShowPlain((v) => !v)}
                  className="inline-flex items-center gap-1 rounded-md border border-slate-700 px-2 py-1 text-[11px] text-slate-300 hover:bg-slate-800"
                >
                  {showPlain ? <EyeOff className="h-3 w-3" /> : <Eye className="h-3 w-3" />}
                  {showPlain ? "隐藏输入" : "显示输入"}
                </button>
                <button
                  type="button"
                  onClick={() => setRows((prev) => [...prev, { key: "", value: "" }])}
                  className="inline-flex items-center gap-1 rounded-md border border-slate-700 px-2 py-1 text-[11px] text-sky-300 hover:bg-slate-800"
                >
                  <Plus className="h-3 w-3" />
                  添加密钥项
                </button>
              </div>
            </div>
            {rows.map((row, idx) => (
              <div key={idx} className="grid gap-2 sm:grid-cols-12">
                <input
                  value={row.key}
                  onChange={(e) =>
                    setRows((prev) => prev.map((r, i) => (i === idx ? { ...r, key: e.target.value } : r)))
                  }
                  placeholder="Key"
                  className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 font-mono text-xs text-white sm:col-span-4"
                />
                <input
                  type={showPlain ? "text" : "password"}
                  value={row.value}
                  onChange={(e) =>
                    setRows((prev) => prev.map((r, i) => (i === idx ? { ...r, value: e.target.value } : r)))
                  }
                  placeholder="Secret Value"
                  className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-2 font-mono text-xs text-white sm:col-span-7"
                />
                <div className="flex items-center justify-end sm:col-span-1">
                  <button aria-label="删除密钥项"
                    type="button"
                    onClick={() => setRows((prev) => prev.filter((_, i) => i !== idx))}
                    className="rounded p-1.5 text-slate-500 hover:bg-slate-800 hover:text-rose-400"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        </div>

        <div className="flex justify-end gap-2 border-t border-slate-800 px-5 py-3">
          <button type="button" onClick={onClose} className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300 hover:bg-slate-800">
            取消
          </button>
          <button
            type="submit"
            disabled={saving || !nsOptions.includes(ns) || !name.trim()}
            className="rounded-lg bg-emerald-500 px-4 py-1.5 text-xs font-medium text-white hover:bg-emerald-400 disabled:opacity-50"
          >
            {saving ? "加密写入中..." : "创建 Secret"}
          </button>
        </div>
      </form>
    </Modal>
  );
}

export function PVCFormModal({
  open,
  clusterId,
  namespaces,
  allowedNamespaces,
  selectedNs,
  onClose,
  onSuccess,
}: {
  open: boolean;
  clusterId: string;
  namespaces: ClusterNamespaceInfo[];
  allowedNamespaces?: string[];
  selectedNs: string;
  onClose: () => void;
  onSuccess: (msg: string) => void;
}) {
  const nsOptions = editableNamespaces(namespaces, allowedNamespaces);
  const initialNs = defaultBizNamespace(selectedNs, nsOptions);
  const [ns, setNs] = useState(initialNs);
  const [name, setName] = useState("");
  const [size, setSize] = useState("10Gi");
  const [storageClass, setStorageClass] = useState("");
  const [accessMode, setAccessMode] = useState("ReadWriteOnce");
  const [saving, setSaving] = useState(false);
  const [err, setErr] = useState("");

  useEffect(() => {
    if (!open) return;
    setNs(initialNs);
    setName("");
    setSize("10Gi");
    setStorageClass("");
    setAccessMode("ReadWriteOnce");
    setErr("");
  }, [open, initialNs]);

  if (!open) return null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!nsOptions.includes(ns)) return;
    setSaving(true);
    setErr("");
    try {
      const res = await apiFetch(`${API_BASE}/clusters/${clusterId}/pvcs`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          namespace: ns,
          name: name.trim(),
          size: size.trim(),
          storage_class: storageClass.trim(),
          access_modes: [accessMode],
        }),
      });
      const body = await res.json().catch(() => ({}));
      if (!res.ok) {
        setErr(body.error || "创建 PVC 失败");
        return;
      }
      onSuccess(`已申请存储卷 PVC ${ns}/${name.trim()}（${size.trim()}）`);
      onClose();
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal title="申请持久化存储卷（PVC）" icon={<HardDrive className="h-4 w-4 text-sky-400" />} size="md" busy={saving} onClose={onClose}>
      <form
        onSubmit={handleSubmit}
        className="flex min-h-0 flex-col overflow-auto"
      >

        <div className="space-y-4 p-5 text-xs">
          {err && (
            <div className="flex items-center gap-2 rounded-xl border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-rose-200">
              <AlertCircle className="h-4 w-4 shrink-0 text-rose-400" />
              {err}
            </div>
          )}
          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <label className="mb-1 block text-slate-300">目标命名空间</label>
              <select
                value={ns}
                onChange={(e) => setNs(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
              >
                {nsOptions.map((item) => (
                  <option key={item} value={item}>{item}</option>
                ))}
              </select>
            </div>
            <div>
              <label className="mb-1 block text-slate-300">PVC 名称</label>
              <input
                required
                value={name}
                onChange={(e) => setName(e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, ""))}
                placeholder="例如：redis-data"
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
              />
            </div>
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <label className="mb-1 block text-slate-300">申请容量</label>
              <input
                required
                value={size}
                onChange={(e) => setSize(e.target.value)}
                placeholder="例如：10Gi"
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
              />
              <div className="mt-1.5 flex gap-1.5">
                {["1Gi", "5Gi", "10Gi", "50Gi"].map((preset) => (
                  <button
                    key={preset}
                    type="button"
                    onClick={() => setSize(preset)}
                    className={`rounded border px-2 py-0.5 font-mono text-[10px] ${
                      size === preset
                        ? "border-sky-500/50 bg-sky-500/15 text-sky-300"
                        : "border-slate-800 bg-slate-900 text-slate-400 hover:text-white"
                    }`}
                  >
                    {preset}
                  </button>
                ))}
              </div>
            </div>
            <div>
              <label className="mb-1 block text-slate-300">访问模式 (AccessMode)</label>
              <select
                value={accessMode}
                onChange={(e) => setAccessMode(e.target.value)}
                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
              >
                <option value="ReadWriteOnce">ReadWriteOnce (单节点读写)</option>
                <option value="ReadWriteMany">ReadWriteMany (多节点共享读写)</option>
                <option value="ReadOnlyMany">ReadOnlyMany (多节点只读)</option>
              </select>
            </div>
          </div>

          <div>
            <label className="mb-1 block text-slate-300">
              StorageClass（可选，留空自动使用集群默认存储类）
            </label>
            <input
              value={storageClass}
              onChange={(e) => setStorageClass(e.target.value)}
              placeholder="例如：local-path / alicloud-disk-essd"
              className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
            />
          </div>
        </div>

        <div className="flex justify-end gap-2 border-t border-slate-800 px-5 py-3">
          <button type="button" onClick={onClose} className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300 hover:bg-slate-800">
            取消
          </button>
          <button
            type="submit"
            disabled={saving || !nsOptions.includes(ns) || !name.trim()}
            className="rounded-lg bg-sky-500 px-4 py-1.5 text-xs font-medium text-white hover:bg-sky-400 disabled:opacity-50"
          >
            {saving ? "创建中..." : "创建存储卷 PVC"}
          </button>
        </div>
      </form>
    </Modal>
  );
}

/* ============================================================================
   5. Create Namespace Structured Modal (consistent with ConfigMap/Secret/PVC)
   ============================================================================ */

export function NamespaceFormModal({
  open,
  clusterId,
  onClose,
  onSuccess,
}: {
  open: boolean;
  clusterId: string;
  onClose: () => void;
  onSuccess: (message: string) => void;
}) {
  const [name, setName] = useState("");
  const [envTag, setEnvTag] = useState("");
  const [labelRows, setLabelRows] = useState<Array<{ key: string; value: string }>>([]);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (open) {
      setName("");
      setEnvTag("");
      setLabelRows([]);
      setError("");
    }
  }, [open]);

  if (!open) return null;

  const isValidDNS = /^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$/.test(name.trim());
  const isReserved = name.trim().startsWith("kube-");

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = name.trim();
    if (!trimmed) return;
    if (isReserved) {
      setError("禁止创建以 kube- 开头的系统保留命名空间");
      return;
    }
    if (!isValidDNS) {
      setError("命名空间名称必须符合 DNS-1123 规范：仅包含小写字母、数字和连字符，且以字母或数字开头结尾");
      return;
    }

    const labels: Record<string, string> = {};
    if (envTag) labels["kubedock.io/env"] = envTag;
    for (const r of labelRows) {
      if (r.key.trim() && r.value.trim()) {
        labels[r.key.trim()] = r.value.trim();
      }
    }

    setSaving(true);
    setError("");
    try {
      const res = await apiFetch(`${API_BASE}/clusters/${clusterId}/namespaces`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name: trimmed, labels }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setError(data.error || "创建命名空间失败");
        return;
      }
      onSuccess(`已新建命名空间 ${data.name || trimmed}`);
      onClose();
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal title="新建命名空间 (Namespace)" icon={<FolderOpen className="h-4 w-4 text-sky-400" />} size="md" busy={saving} onClose={onClose}>
      <form
        onSubmit={handleSubmit}
        className="flex min-h-0 flex-col overflow-auto"
      >

        <div className="flex-1 space-y-4 overflow-y-auto p-5 text-xs">
          {error && (
            <div className="flex items-center gap-2 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-rose-200">
              <AlertCircle className="h-4 w-4 shrink-0" />
              {error}
            </div>
          )}

          <div>
            <label className="mb-1 block text-slate-300">命名空间名称（DNS-1123 规范）</label>
            <input
              required
              autoFocus
              value={name}
              onChange={(e) => {
                setName(e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, ""));
                setError("");
              }}
              placeholder="例如：staging、perf-trade、ops-tools"
              className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
            />
            <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
              <span className="text-[10px] text-slate-500">常用建议：</span>
              {["staging", "qa-core", "perf", "ops-tools"].map((preset) => (
                <button
                  key={preset}
                  type="button"
                  onClick={() => setName(preset)}
                  className={`rounded border px-2 py-0.5 font-mono text-[10px] ${
                    name === preset
                      ? "border-sky-500/50 bg-sky-500/15 text-sky-300"
                      : "border-slate-800 bg-slate-900 text-slate-400 hover:text-white"
                  }`}
                >
                  {preset}
                </button>
              ))}
            </div>
          </div>

          <div>
            <label className="mb-1 block text-slate-300">环境用途标签（可选，自动写入 kubedock.io/env）</label>
            <select
              value={envTag}
              onChange={(e) => setEnvTag(e.target.value)}
              className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
            >
              <option value="">不设置环境标签</option>
              <option value="dev">开发环境 (dev)</option>
              <option value="qa">测试环境 (qa)</option>
              <option value="staging">预发环境 (staging)</option>
              <option value="prod">生产环境 (prod)</option>
              <option value="tools">基础工具 / 运维空间 (tools)</option>
            </select>
          </div>

          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <span className="text-slate-300">自定义 Labels（可选，如归属业务线/团队）</span>
              <button
                type="button"
                onClick={() => setLabelRows((prev) => [...prev, { key: "", value: "" }])}
                className="inline-flex items-center gap-1 text-[11px] text-sky-300 hover:text-sky-200"
              >
                <Plus className="h-3.5 w-3.5" />
                添加标签
              </button>
            </div>
            {labelRows.length === 0 ? (
              <div className="rounded-lg border border-dashed border-slate-800 px-3 py-2.5 text-[11px] text-slate-500">
                暂未添加额外标签（将自动附加创建人审计标签 <span className="font-mono">kubedock.io/created-by</span>）
              </div>
            ) : (
              labelRows.map((row, idx) => (
                <div key={idx} className="flex items-center gap-2">
                  <input
                    value={row.key}
                    onChange={(e) =>
                      setLabelRows((prev) => prev.map((r, i) => (i === idx ? { ...r, key: e.target.value } : r)))
                    }
                    placeholder="Key（例如 team）"
                    className="w-40 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-xs text-white"
                  />
                  <input
                    value={row.value}
                    onChange={(e) =>
                      setLabelRows((prev) => prev.map((r, i) => (i === idx ? { ...r, value: e.target.value } : r)))
                    }
                    placeholder="Value（例如 trade-core）"
                    className="flex-1 rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 font-mono text-xs text-white"
                  />
                  <button aria-label="删除命名空间标签"
                    type="button"
                    onClick={() => setLabelRows((prev) => prev.filter((_, i) => i !== idx))}
                    className="rounded p-1.5 text-slate-500 hover:bg-slate-800 hover:text-rose-400"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              ))
            )}
          </div>
        </div>

        <div className="flex justify-end gap-2 border-t border-slate-800 px-5 py-3">
          <button type="button" onClick={onClose} className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300 hover:bg-slate-800">
            取消
          </button>
          <button
            type="submit"
            disabled={saving || !name.trim()}
            className="rounded-lg bg-sky-500 px-4 py-1.5 text-xs font-medium text-white hover:bg-sky-400 disabled:opacity-50"
          >
            {saving ? "创建中..." : "创建命名空间"}
          </button>
        </div>
      </form>
    </Modal>
  );
}
