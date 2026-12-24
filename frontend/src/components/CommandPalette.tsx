"use client";

import React, { useEffect, useMemo, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import {
  Bell,
  Box,
  Building2,
  CornerDownLeft,
  FileSearch,
  FolderKanban,
  GitBranch,
  GitFork,
  History,
  KeyRound,
  Layers,
  LayoutGrid,
  Moon,
  Package,
  PlayCircle,
  Plus,
  Search,
  Server,
  ShieldCheck,
  Sun,
  Users,
} from "lucide-react";
import { API_BASE, AppSummary, ClusterConfig } from "@/lib/types";
import { apiFetch } from "@/lib/api";
import { useTheme } from "@/components/ThemeProvider";

interface CommandItem {
  id: string;
  group: "应用工作台" | "集群" | "快捷操作" | "页面导航";
  title: string;
  subtitle?: string;
  keywords: string;
  icon: React.ComponentType<{ className?: string }>;
  badge?: string;
  action: () => void;
}

interface Props {
  open: boolean;
  onClose: () => void;
  onOpenCreateApp?: () => void;
}

export default function CommandPalette({ open, onClose, onOpenCreateApp }: Props) {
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
      .then((r) => r.ok ? r.json() : { clusters: [] })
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
        id: "action:toggle-theme",
        group: "快捷操作",
        title: theme === "dark" ? "切换到亮色主题（Light）" : "切换到暗色主题（Dark）",
        subtitle: "Modern Cloud Glass 双主题切换",
        keywords: "theme light dark 主题 亮色 暗色 切换",
        icon: theme === "dark" ? Sun : Moon,
        action: () => {
          toggleTheme();
          onClose();
        },
      },
    ];

    const navItems: CommandItem[] = [
      { id: "nav:apps", group: "页面导航", title: "应用总览", subtitle: "/apps", keywords: "apps 应用 总览 列表", icon: LayoutGrid, action: () => go("/apps") },
      { id: "nav:swimlanes", group: "页面导航", title: "特性泳道（并行开发）", subtitle: "/swimlanes", keywords: "swimlane lane 泳道 并行", icon: GitFork, action: () => go("/swimlanes") },
      { id: "nav:approvals", group: "页面导航", title: "审批中心", subtitle: "/approvals", keywords: "approval 审批 会签 放行", icon: ShieldCheck, action: () => go("/approvals") },
      { id: "nav:runs", group: "页面导航", title: "流水线记录", subtitle: "/runs", keywords: "runs pipeline 流水线 构建 日志", icon: PlayCircle, action: () => go("/runs") },
      { id: "nav:releases", group: "页面导航", title: "发布与一键回滚", subtitle: "/releases", keywords: "releases rollback 发布 回滚 快照", icon: History, action: () => go("/releases") },
      { id: "nav:clusters", group: "页面导航", title: "K8s 集群管理控制台", subtitle: "/clusters", keywords: "clusters k8s 集群 节点 pod namespace kubeconfig", icon: Server, action: () => go("/clusters") },
      { id: "nav:teams", group: "页面导航", title: "部门与团队管理", subtitle: "/governance/teams", keywords: "teams department 部门 团队 小组 合并 拆分", icon: Building2, action: () => go("/governance/teams") },
      { id: "nav:projects", group: "页面导航", title: "项目与业务线", subtitle: "/governance/projects", keywords: "projects 项目 业务线", icon: FolderKanban, action: () => go("/governance/projects") },
      { id: "nav:members", group: "页面导航", title: "成员与交接 (RBAC)", subtitle: "/governance/members", keywords: "members rbac 成员 离职 交接 权限", icon: Users, action: () => go("/governance/members") },
      { id: "nav:approval-policies", group: "页面导航", title: "审批策略", subtitle: "/governance/approval-policies", keywords: "approval policies 审批 策略", icon: ShieldCheck, action: () => go("/governance/approval-policies") },
      { id: "nav:roles", group: "页面导航", title: "角色与权限", subtitle: "/governance/roles", keywords: "roles rbac 角色 权限", icon: KeyRound, action: () => go("/governance/roles") },
      { id: "nav:audit", group: "页面导航", title: "孤儿巡检与封网审计", subtitle: "/governance/audit", keywords: "orphan freeze audit 孤儿 封网 审计", icon: FileSearch, action: () => go("/governance/audit") },
      { id: "nav:envs", group: "页面导航", title: "标准环境目录 (SRE)", subtitle: "/settings/environments", keywords: "environments sre 标准 环境 目录 namespace", icon: Layers, action: () => go("/settings/environments") },
      { id: "nav:registries", group: "页面导航", title: "镜像仓库管理 (OCI V2)", subtitle: "/settings/registries", keywords: "registries oci harbor ghcr acr 镜像 仓库", icon: Package, action: () => go("/settings/registries") },
      { id: "nav:git", group: "页面导航", title: "Git 凭据与 Webhook", subtitle: "/settings/git", keywords: "git webhook github gitlab gitea 凭据", icon: GitBranch, action: () => go("/settings/git") },
      { id: "nav:notify", group: "页面导航", title: "消息通知渠道", subtitle: "/settings/notifications", keywords: "notifications feishu dingtalk slack 通知 飞书 钉钉", icon: Bell, action: () => go("/settings/notifications") },
    ];

    const clusterItems: CommandItem[] = clusters.map((cluster) => ({
      id: `cluster:${cluster.id}`,
      group: "集群",
      title: cluster.name,
      subtitle: `/clusters/${cluster.id}`,
      keywords: `k8s 集群 ${cluster.environment}`.toLowerCase(),
      icon: Server,
      action: () => go(`/clusters/${cluster.id}`),
    }));
    return [...appItems, ...clusterItems, ...quickItems.filter(item => item.id !== "action:create-app" || !!onOpenCreateApp), ...navItems];
  }, [apps, clusters, onClose, onOpenCreateApp, router, theme, toggleTheme]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) {
      const limits = { "应用工作台": 5, "集群": 3, "快捷操作": 3, "页面导航": 6 };
      return (Object.keys(limits) as CommandItem["group"][]).flatMap((group) =>
        items.filter((item) => item.group === group).slice(0, limits[group]));
    }
    return items.filter(
      (item) =>
        item.title.toLowerCase().includes(q) ||
        (item.subtitle || "").toLowerCase().includes(q) ||
        item.keywords.includes(q)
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
        setSelectedIndex((i) =>
          filtered.length ? (i - 1 + filtered.length) % filtered.length : 0
        );
      } else if (e.key === "Enter") {
        e.preventDefault();
        filtered[selectedIndex]?.action();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, filtered, selectedIndex, onClose]);

  if (!open) return null;

  const groups: CommandItem["group"][] = ["应用工作台", "集群", "快捷操作", "页面导航"];

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/65 px-4 pt-[14vh] backdrop-blur-xs"
      onClick={onClose}
    >
      <div
        className="w-full max-w-xl overflow-hidden rounded-xl border border-slate-700/80 bg-[#0d1425] shadow-2xl"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Search Input */}
        <div className="flex items-center gap-3 border-b border-slate-800 px-4 py-3">
          <Search className="h-4 w-4 shrink-0 text-slate-400" />
          <input
            ref={inputRef}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="搜索应用、集群或页面命令…"
            className="w-full bg-transparent text-sm text-white placeholder:text-slate-500 focus:outline-none"
          />
          <kbd className="rounded border border-slate-700 bg-slate-900 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
            ESC
          </kbd>
        </div>

        {/* Results */}
        <div className="max-h-[55vh] overflow-y-auto p-2">
          {filtered.length === 0 ? (
            <div className="py-10 text-center text-xs text-slate-500">
              没有匹配的命令或应用，换个关键词试试。
            </div>
          ) : (
            groups.map((groupName) => {
              const groupItems = filtered.filter((i) => i.group === groupName);
              if (groupItems.length === 0) return null;
              return (
                <div key={groupName} className="mb-2 last:mb-0">
                  <div className="px-2.5 py-1.5 text-[10px] font-medium uppercase tracking-wider text-slate-500">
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
                          className={`flex w-full items-center justify-between gap-3 rounded-lg px-3 py-2 text-left text-xs transition ${
                            active
                              ? "bg-slate-800 text-white"
                              : "text-slate-300 hover:bg-slate-800/60"
                          }`}
                        >
                          <div className="flex min-w-0 items-center gap-2.5">
                            <Icon className="h-4 w-4 shrink-0 text-slate-400" />
                            <div className="min-w-0">
                              <div className="flex items-center gap-2 truncate font-medium">
                                <span>{item.title}</span>
                                {item.badge && (
                                  <span
                                    className={`rounded px-1.5 py-0.5 font-mono text-[10px] ${
                                      item.badge === "待认领"
                                        ? "bg-rose-500/20 text-rose-300"
                                        : "bg-indigo-500/20 text-indigo-300"
                                    }`}
                                  >
                                    {item.badge}
                                  </span>
                                )}
                              </div>
                              {item.subtitle && (
                                <div className="truncate text-[11px] text-slate-500">
                                  {item.subtitle}
                                </div>
                              )}
                            </div>
                          </div>
                          {active && (
                            <CornerDownLeft className="h-3.5 w-3.5 shrink-0 text-slate-400" />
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

        {/* Footer Hints */}
        <div className="flex items-center justify-between border-t border-slate-800 bg-slate-900/60 px-4 py-2 text-[11px] text-slate-500">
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
