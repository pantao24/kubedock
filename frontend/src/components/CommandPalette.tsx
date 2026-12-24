"use client";

import React, { useEffect, useMemo, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import {
  Box,
  CornerDownLeft,
  LayoutGrid,
  Moon,
  Plus,
  Search,
  Server,
  Sun,
} from "lucide-react";
import { API_BASE, AppSummary, ClusterConfig } from "@/lib/types";
import { apiFetch } from "@/lib/api";
import { useTheme } from "@/components/ThemeProvider";
import { administration, workbench } from "@/lib/navigation";

interface CommandItem {
  id: string;
  group: string;
  title: string;
  subtitle?: string;
  keywords: string;
  icon: React.ComponentType<{ className?: string }>;
  badge?: string;
  action: () => void;
}

interface Props {
  open: boolean;
  canAdmin: boolean;
  onClose: () => void;
  onOpenCreateApp?: () => void;
}

export default function CommandPalette({ open, canAdmin, onClose, onOpenCreateApp }: Props) {
  const router = useRouter();
  const { theme, toggleTheme } = useTheme();
  const [query, setQuery] = useState("");
  const [clusters, setClusters] = useState<ClusterConfig[]>([]);
  const [apps, setApps] = useState<AppSummary[]>([]);
  const [selectedIndex, setSelectedIndex] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!open) return;
    setQuery("");
    setSelectedIndex(0);
    setTimeout(() => inputRef.current?.focus(), 20);

    apiFetch(`${API_BASE}/apps`)
      .then((r) => (r.ok ? r.json() : { apps: [] }))
      .then((d) => setApps(d.apps || []))
      .catch(() => {});
    apiFetch(`${API_BASE}/clusters`)
      .then((r) => (r.ok ? r.json() : { clusters: [] }))
      .then((d) => setClusters(d.clusters || []))
      .catch(() => {});
  }, [open]);

  const items: CommandItem[] = useMemo(() => {
    const go = (href: string) => {
      onClose();
      router.push(href);
    };

    const appItems: CommandItem[] = apps.map((a) => ({
      id: `app:${a.code}`,
      group: "应用工作台",
      title: a.name,
      subtitle: `${a.code} · ${a.department ? `${a.department} / ` : ""}${a.primary_team_name || a.project_name || a.project_code}${a.primary_owner ? ` · ${a.primary_owner}` : ""}`,
      keywords: `${a.name} ${a.code} ${a.department || ""} ${a.primary_team_name || ""} ${a.project_name || ""} ${a.primary_owner || ""}`.toLowerCase(),
      icon: Box,
      badge: a.orphan_warning ? "待认领" : a.tier === "P0" ? "P0" : undefined,
      action: () => go(`/apps/${encodeURIComponent(a.code)}`),
    }));

    const quickItems: CommandItem[] = [
      {
        id: "action:create-app",
        group: "快捷操作",
        title: "新建 K8s 应用",
        subtitle: "打开 4 步应用创建向导（归属、Dockerfile、配额、流水线）",
        keywords: "new create app 新建 创建 应用",
        icon: Plus,
        action: () => {
          onClose();
          onOpenCreateApp?.();
        },
      },
      {
        id: "action:new-ticket",
        group: "快捷操作",
        title: "发起运维工单",
        subtitle: "打开工单发起向导（按流程模板或业务事件自动匹配审批与执行流）",
        keywords: "itsm ticket workflow new 发起 工单 审批 临时权限 运维脚本",
        icon: Plus,
        action: () => go("/itsm/tickets?new=1"),
      },
      {
        id: "action:toggle-theme",
        group: "快捷操作",
        title: theme === "dark" ? "切换到亮色主题（Light）" : "切换到暗色主题（Dark）",
        subtitle: "Refined Cloud Craft 亮/暗双主题即时切换",
        keywords: "theme light dark 主题 亮色 暗色 切换",
        icon: theme === "dark" ? Sun : Moon,
        action: () => {
          toggleTheme();
          onClose();
        },
      },
    ];

    const extraKeywords: Record<string, string> = {
      "/itsm/tickets": "itsm ticket chg approval 工单 审批 待办 发起",
      "/itsm/workflows": "itsm workflow flowable dag trigger binding 流程 编排 触发 绑定 网关 模板",
      "/itsm/scripts": "itsm script ops shell python sandbox dry-run 脚本 运维 沙箱 干跑",
      "/itsm/policies": "itsm policy approval 审批 策略 规则",
      "/itsm/freeze": "itsm freeze calendar window 封网 变更日历 窗口",
      "/admin/iam/sources": "ldap ad oa scim oidc sso 飞书 钉钉 企微 企业微信 单点登录 身份源 同步 目录",
      "/admin/iam/users": "iam user member 用户 成员 账号",
      "/admin/system/integrations": "git registry harbor notify webhook 镜像仓库 连接器",
    };

    const navItems: CommandItem[] = [...workbench, ...(canAdmin ? administration : [])].flatMap(
      ({ label: group, items: groupItems }) =>
        groupItems.map(({ href, label }) => ({
          id: href,
          group,
          title: label,
          subtitle:
            href === "/admin/iam/sources"
              ? `${href} · 对接 LDAP / AD、OA（飞书/钉钉/企微/SCIM）、OIDC SSO`
              : href,
          keywords: `${group} ${href} ${extraKeywords[href] || ""}`.toLowerCase(),
          icon: LayoutGrid,
          action: () => go(href),
        })),
    );

    const clusterItems: CommandItem[] = clusters.map((cluster) => ({
      id: `cluster:${cluster.id}`,
      group: "K8s 集群",
      title: cluster.name,
      subtitle: `/clusters/${cluster.id} · ${cluster.environment}`,
      keywords: `k8s 集群 ${cluster.environment} ${cluster.name}`.toLowerCase(),
      icon: Server,
      action: () => go(`/clusters/${cluster.id}`),
    }));

    return [
      ...appItems,
      ...clusterItems,
      ...quickItems.filter((item) => item.id !== "action:create-app" || !!onOpenCreateApp),
      ...navItems,
    ];
  }, [apps, clusters, canAdmin, onClose, onOpenCreateApp, router, theme, toggleTheme]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return items;
    return items.filter(
      (item) =>
        item.title.toLowerCase().includes(q) ||
        (item.subtitle || "").toLowerCase().includes(q) ||
        item.keywords.includes(q),
    );
  }, [items, query]);

  useEffect(() => {
    setSelectedIndex(0);
  }, [query]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        onClose();
      } else if (e.key === "ArrowDown") {
        e.preventDefault();
        setSelectedIndex((i) => (filtered.length ? (i + 1) % filtered.length : 0));
      } else if (e.key === "ArrowUp") {
        e.preventDefault();
        setSelectedIndex((i) => (filtered.length ? (i - 1 + filtered.length) % filtered.length : 0));
      } else if (e.key === "Enter") {
        e.preventDefault();
        filtered[selectedIndex]?.action();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, filtered, selectedIndex, onClose]);

  if (!open) return null;

  const groups: CommandItem["group"][] = [...new Set(filtered.map(({ group }) => group))];

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/65 px-4 pt-[13vh] backdrop-blur-xs"
      onClick={onClose}
    >
      <div
        className="w-full max-w-xl overflow-hidden rounded-2xl border border-slate-700/80 bg-[#0d1425] shadow-2xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center gap-3 border-b border-slate-800 px-4 py-3.5">
          <Search className="h-4 w-4 shrink-0 text-slate-400" aria-hidden="true" />
          <input
            ref={inputRef}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="搜索应用、集群、工单或页面命令…"
            className="w-full bg-transparent text-sm text-white placeholder:text-slate-500 focus:outline-none"
          />
          <kbd className="rounded border border-slate-700 bg-slate-900 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
            ESC
          </kbd>
        </div>

        <div className="max-h-[55vh] overflow-y-auto p-2">
          {filtered.length === 0 ? (
            <div className="py-12 text-center text-xs text-slate-500">
              没有匹配的命令或资源，换个关键词试试。
            </div>
          ) : (
            groups.map((groupName) => {
              const groupItems = filtered.filter((i) => i.group === groupName);
              if (groupItems.length === 0) return null;
              return (
                <div key={groupName} className="mb-2 last:mb-0">
                  <div className="px-2.5 py-1.5 text-[10px] font-medium tracking-wider text-slate-500 uppercase">
                    {groupName}
                  </div>
                  <div className="space-y-0.5">
                    {groupItems.map((item) => {
                      const flatIndex = filtered.indexOf(item);
                      const active = flatIndex === selectedIndex;
                      const Icon = item.icon;
                      return (
                        <button
                          key={item.id}
                          type="button"
                          onMouseEnter={() => setSelectedIndex(flatIndex)}
                          onClick={item.action}
                          className={`flex w-full items-center justify-between gap-3 rounded-lg px-3 py-2 text-left text-xs transition-colors ${
                            active
                              ? "bg-sky-500/15 text-white"
                              : "text-slate-300 hover:bg-slate-800/60"
                          }`}
                        >
                          <div className="flex min-w-0 items-center gap-2.5">
                            <Icon
                              className={`h-4 w-4 shrink-0 ${
                                active ? "text-sky-400" : "text-slate-400"
                              }`}
                            />
                            <div className="min-w-0">
                              <div className="flex items-center gap-2 truncate font-medium">
                                <span>{item.title}</span>
                                {item.badge && (
                                  <span
                                    className={`rounded px-1.5 py-0.5 font-mono text-[10px] font-medium ${
                                      item.badge === "待认领"
                                        ? "bg-rose-500/15 text-rose-300"
                                        : "bg-indigo-500/15 text-indigo-300"
                                    }`}
                                  >
                                    {item.badge}
                                  </span>
                                )}
                              </div>
                              {item.subtitle && (
                                <div className="truncate font-mono text-[11px] text-slate-500">
                                  {item.subtitle}
                                </div>
                              )}
                            </div>
                          </div>
                          {active && (
                            <CornerDownLeft className="h-3.5 w-3.5 shrink-0 text-sky-400" />
                          )}
                        </button>
                      );
                    })}
                  </div>
                </div>
              );
            })
          )}
        </div>

        <div className="flex items-center justify-between border-t border-slate-800 bg-slate-900/50 px-4 py-2 text-[11px] text-slate-500">
          <div className="flex items-center gap-3">
            <span className="inline-flex items-center gap-1">
              <kbd className="rounded border border-slate-700 px-1 font-mono text-[10px]">↑↓</kbd>
              选择
            </span>
            <span className="inline-flex items-center gap-1">
              <kbd className="rounded border border-slate-700 px-1 font-mono text-[10px]">↵</kbd>
              直达
            </span>
          </div>
          <span className="font-mono text-[10px]">KubeDock Command</span>
        </div>
      </div>
    </div>
  );
}
