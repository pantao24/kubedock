"use client";

import React, { useEffect, useState } from "react";
import { Eye, EyeOff } from "lucide-react";
import { apiFetch } from "@/lib/api";
import { API_BASE, AppSummary, ClusterConfig } from "@/lib/types";
import { useGovernance } from "@/components/UserContext";
import { fieldClass } from "@/components/WorkspaceData";
import { FormField } from "@/lib/itsmWorkflow";

interface Props {
  schema: FormField[];
  values: Record<string, unknown>;
  errors?: Record<string, string>;
  onChange: (key: string, value: unknown) => void;
  disabled?: boolean;
  columns?: 1 | 2;
}

const DEFAULT_ENVS = ["dev", "qa", "staging", "prod"];

export default function DynamicFormRenderer({
  schema,
  values,
  errors = {},
  onChange,
  disabled = false,
  columns = 2,
}: Props) {
  const { roles } = useGovernance();
  const [apps, setApps] = useState<AppSummary[]>([]);
  const [clusters, setClusters] = useState<ClusterConfig[]>([]);
  const [envs, setEnvs] = useState<string[]>(DEFAULT_ENVS);
  const [revealedSecrets, setRevealedSecrets] = useState<Record<string, boolean>>({});

  const needsApps = schema.some((f) => f.type === "app_select");
  const needsClusters = schema.some((f) => f.type === "cluster_select");
  const needsEnvs = schema.some((f) => f.type === "env_select");

  useEffect(() => {
    let active = true;
    if (needsApps) {
      apiFetch(`${API_BASE}/apps`)
        .then((r) => (r.ok ? r.json() : { apps: [] }))
        .then((d) => {
          if (active && Array.isArray(d.apps)) setApps(d.apps);
        })
        .catch(() => {});
    }
    if (needsClusters) {
      apiFetch(`${API_BASE}/clusters`)
        .then((r) => (r.ok ? r.json() : { clusters: [] }))
        .then((d) => {
          if (active && Array.isArray(d.clusters)) setClusters(d.clusters);
        })
        .catch(() => {});
    }
    if (needsEnvs) {
      apiFetch(`${API_BASE}/environments/catalog`)
        .then((r) => (r.ok ? r.json() : null))
        .then((d) => {
          const list = d?.environments || d?.items;
          if (active && Array.isArray(list) && list.length > 0) {
            const codes = list
              .map((item: { code?: string; name?: string }) => item.code || item.name)
              .filter((v): v is string => Boolean(v));
            if (codes.length > 0) setEnvs(codes);
          }
        })
        .catch(() => {});
    }
    return () => {
      active = false;
    };
  }, [needsApps, needsClusters, needsEnvs]);

  if (!schema.length) {
    return (
      <div className="rounded-xl border border-dashed border-slate-800 bg-slate-900/30 px-4 py-5 text-center text-xs text-slate-400">
        该模板无需填写额外动态表单字段。
      </div>
    );
  }

  return (
    <div className={`grid gap-3.5 ${columns === 2 ? "sm:grid-cols-2" : "grid-cols-1"}`}>
      {schema.map((field) => {
        const val = values[field.key];
        const strVal = val === undefined || val === null ? "" : String(val);
        const err = errors[field.key];
        const isFullWidth = field.type === "textarea";
        const isSecret = field.type === "secret" || field.secret;
        const shown = !!revealedSecrets[field.key];

        return (
          <div key={field.key} className={isFullWidth && columns === 2 ? "sm:col-span-2" : ""}>
            <div className="flex items-center justify-between gap-2">
              <label
                htmlFor={`dyn-field-${field.key}`}
                className="text-xs font-medium text-slate-300"
              >
                {field.label || field.key}
                {field.required && <span className="ml-0.5 text-rose-400">*</span>}
              </label>
              <span className="font-mono text-[10px] text-slate-500">{field.key}</span>
            </div>

            {field.type === "textarea" ? (
              <textarea
                id={`dyn-field-${field.key}`}
                rows={3}
                disabled={disabled}
                value={strVal}
                placeholder={field.description || `请输入 ${field.label || field.key}`}
                onChange={(e) => onChange(field.key, e.target.value)}
                className={fieldClass}
              />
            ) : field.type === "boolean" ? (
              <label className="mt-2 inline-flex items-center gap-2 rounded-lg border border-slate-800 bg-slate-900/50 px-3 py-2 text-xs text-slate-200">
                <input
                  id={`dyn-field-${field.key}`}
                  type="checkbox"
                  disabled={disabled}
                  checked={val === true || val === "true"}
                  onChange={(e) => onChange(field.key, e.target.checked)}
                  className="h-3.5 w-3.5 accent-blue-600"
                />
                <span>{val === true || val === "true" ? "开启 (true)" : "关闭 (false)"}</span>
              </label>
            ) : field.type === "select" ? (
              <select
                id={`dyn-field-${field.key}`}
                disabled={disabled}
                value={strVal}
                onChange={(e) => onChange(field.key, e.target.value)}
                className={fieldClass}
              >
                <option value="">请选择…</option>
                {(field.options || []).map((opt) => (
                  <option key={opt} value={opt}>
                    {opt}
                  </option>
                ))}
              </select>
            ) : field.type === "env_select" ? (
              <select
                id={`dyn-field-${field.key}`}
                disabled={disabled}
                value={strVal}
                onChange={(e) => onChange(field.key, e.target.value)}
                className={fieldClass}
              >
                <option value="">选择环境…</option>
                {[...new Set([...(strVal ? [strVal] : []), ...envs])].map((env) => (
                  <option key={env} value={env}>
                    {env}
                  </option>
                ))}
              </select>
            ) : field.type === "app_select" ? (
              apps.length > 0 ? (
                <select
                  id={`dyn-field-${field.key}`}
                  disabled={disabled}
                  value={strVal}
                  onChange={(e) => onChange(field.key, e.target.value)}
                  className={fieldClass}
                >
                  <option value="">选择应用…</option>
                  {strVal && !apps.some((a) => a.code === strVal) && (
                    <option value={strVal}>{strVal}</option>
                  )}
                  {apps.map((app) => (
                    <option key={app.code} value={app.code}>
                      {app.name} ({app.code})
                    </option>
                  ))}
                </select>
              ) : (
                <input
                  id={`dyn-field-${field.key}`}
                  type="text"
                  disabled={disabled}
                  value={strVal}
                  placeholder="输入应用编码（如 order-api）"
                  onChange={(e) => onChange(field.key, e.target.value)}
                  className={fieldClass}
                />
              )
            ) : field.type === "cluster_select" ? (
              clusters.length > 0 ? (
                <select
                  id={`dyn-field-${field.key}`}
                  disabled={disabled}
                  value={strVal}
                  onChange={(e) => onChange(field.key, e.target.value)}
                  className={fieldClass}
                >
                  <option value="">选择集群…</option>
                  {strVal && !clusters.some((c) => String(c.id) === strVal) && (
                    <option value={strVal}>集群 #{strVal}</option>
                  )}
                  {clusters.map((cluster) => (
                    <option key={cluster.id} value={String(cluster.id)}>
                      {cluster.name}（{cluster.environment} · #{cluster.id}）
                    </option>
                  ))}
                </select>
              ) : (
                <input
                  id={`dyn-field-${field.key}`}
                  type="text"
                  disabled={disabled}
                  value={strVal}
                  placeholder="输入集群 ID（如 1）"
                  onChange={(e) => onChange(field.key, e.target.value)}
                  className={fieldClass}
                />
              )
            ) : field.type === "role_select" ? (
              roles.length > 0 ? (
                <select
                  id={`dyn-field-${field.key}`}
                  disabled={disabled}
                  value={strVal}
                  onChange={(e) => onChange(field.key, e.target.value)}
                  className={fieldClass}
                >
                  <option value="">选择角色…</option>
                  {strVal && !roles.some((r) => r.code === strVal) && (
                    <option value={strVal}>{strVal}</option>
                  )}
                  {roles.map((r) => (
                    <option key={r.code} value={r.code}>
                      {r.name} ({r.code})
                    </option>
                  ))}
                </select>
              ) : (
                <input
                  id={`dyn-field-${field.key}`}
                  type="text"
                  disabled={disabled}
                  value={strVal}
                  placeholder="输入角色编码（如 app_owner）"
                  onChange={(e) => onChange(field.key, e.target.value)}
                  className={fieldClass}
                />
              )
            ) : field.type === "number" ? (
              <input
                id={`dyn-field-${field.key}`}
                type="number"
                disabled={disabled}
                value={strVal}
                placeholder={field.description || "输入数字"}
                onChange={(e) => {
                  const raw = e.target.value;
                  onChange(field.key, raw === "" ? "" : Number(raw));
                }}
                className={`${fieldClass} font-mono`}
              />
            ) : isSecret ? (
              <div className="relative">
                <input
                  id={`dyn-field-${field.key}`}
                  type={shown ? "text" : "password"}
                  disabled={disabled}
                  value={strVal}
                  placeholder={field.description || "敏感字段（执行日志自动脱敏）"}
                  onChange={(e) => onChange(field.key, e.target.value)}
                  className={`${fieldClass} pr-9 font-mono`}
                />
                <button
                  type="button"
                  aria-label={shown ? "隐藏敏感值" : "显示敏感值"}
                  onClick={() =>
                    setRevealedSecrets((prev) => ({ ...prev, [field.key]: !prev[field.key] }))
                  }
                  className="absolute top-1/2 right-2.5 -translate-y-1/2 text-slate-400 hover:text-white"
                >
                  {shown ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
                </button>
              </div>
            ) : (
              <input
                id={`dyn-field-${field.key}`}
                type="text"
                disabled={disabled}
                value={strVal}
                placeholder={field.description || `请输入 ${field.label || field.key}`}
                onChange={(e) => onChange(field.key, e.target.value)}
                className={fieldClass}
              />
            )}

            {field.description && !err && (
              <p className="mt-1 text-[11px] text-slate-500">{field.description}</p>
            )}
            {err && (
              <p role="alert" className="mt-1 text-[11px] text-rose-400">
                {err}
              </p>
            )}
          </div>
        );
      })}
    </div>
  );
}
