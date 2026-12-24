"use client";

import ChangePasswordModal from "./ChangePasswordModal";
import React, { useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import {
  LayoutGrid,
  PlayCircle,
  History,
  Server,
  Package,
  GitBranch,
  Bell,
  Plus,
  Menu,
  X,
  Sun,
  Moon,
  ShieldCheck,
  FolderKanban,
  ClipboardCheck,
  KeyRound,
  Users,
  FileSearch,
  Lock,
  UserCheck,
  GitFork,
  Layers,
  Building2,
  Search,
  ChevronRight,
  Database,
} from "lucide-react";
import CreateAppModal from "@/components/CreateAppModal";
import CommandPalette from "@/components/CommandPalette";
import { useTheme } from "@/components/ThemeProvider";
import { useGovernance } from "@/components/UserContext";
import { AppSummary, getRoleMeta } from "@/lib/types";

const PRIMARY_NAV = [
  { href: "/apps", label: "应用总览", icon: LayoutGrid, match: (p: string) => p.startsWith("/apps") },
  { href: "/clusters", label: "K8s 集群管理", icon: Server, match: (p: string) => p.startsWith("/clusters") },
  { href: "/runs", label: "流水线记录", icon: PlayCircle, match: (p: string) => p.startsWith("/runs") },
  { href: "/releases", label: "发布与回滚", icon: History, match: (p: string) => p.startsWith("/releases") },
  { href: "/swimlanes", label: "特性泳道", icon: GitFork, match: (p: string) => p.startsWith("/swimlanes") },
  { href: "/approvals", label: "审批中心", icon: ShieldCheck, match: (p: string) => p.startsWith("/approvals"), badge: true },
];

const GOVERNANCE_NAV = [
  { href: "/governance/teams", label: "部门与团队", icon: Building2 },
  { href: "/governance/projects", label: "项目与业务线", icon: FolderKanban },
  { href: "/governance/members", label: "成员与交接", icon: Users },
  { href: "/governance/approval-policies", label: "审批策略", icon: ClipboardCheck },
  { href: "/governance/roles", label: "角色与权限", icon: KeyRound },
  { href: "/governance/audit", label: "孤儿巡检与审计", icon: FileSearch },
];

const SETTINGS_NAV = [
  { href: "/settings/environments", label: "标准环境目录", icon: Layers, match: (p: string) => p === "/settings/environments" },
  { href: "/settings/registries", label: "镜像仓库管理", icon: Package, match: (p: string) => p === "/settings/registries" },
  { href: "/settings/git", label: "Git 与 Webhook", icon: GitBranch, match: (p: string) => p === "/settings/git" },
  { href: "/settings/notifications", label: "消息通知渠道", icon: Bell, match: (p: string) => p === "/settings/notifications" },
];

function resolveBreadcrumbs(pathname: string): { section: string; page: string; detail?: string; pageHref: string } {
  if (pathname.startsWith("/apps/")) {
    return {
      section: "交付工作台",
      page: "应用总览",
      pageHref: "/apps",
      detail: decodeURIComponent(pathname.slice("/apps/".length)),
    };
  }
  if (pathname === "/apps") return { section: "交付工作台", page: "应用总览", pageHref: "/apps" };
  if (pathname.startsWith("/swimlanes")) return { section: "交付工作台", page: "特性泳道", pageHref: "/swimlanes" };
  if (pathname.startsWith("/approvals")) return { section: "交付工作台", page: "审批中心", pageHref: "/approvals" };
  if (pathname.startsWith("/runs/")) {
    return {
      section: "交付工作台",
      page: "流水线记录",
      pageHref: "/runs",
      detail: `#${pathname.slice("/runs/".length)}`,
    };
  }
  if (pathname.startsWith("/runs")) return { section: "交付工作台", page: "流水线记录", pageHref: "/runs" };
  if (pathname.startsWith("/releases/")) {
    return {
      section: "交付工作台",
      page: "发布与回滚",
      pageHref: "/releases",
      detail: `发布单 #${pathname.slice("/releases/".length)}`,
    };
  }
  if (pathname.startsWith("/releases")) return { section: "交付工作台", page: "发布与回滚", pageHref: "/releases" };
  if (pathname.startsWith("/clusters/")) {
    return {
      section: "基础设施",
      page: "K8s 集群管理",
      pageHref: "/clusters",
      detail: `集群 #${pathname.slice("/clusters/".length)}`,
    };
  }
  if (pathname === "/clusters") return { section: "基础设施", page: "K8s 集群管理", pageHref: "/clusters" };
  if (pathname.startsWith("/governance/")) {
    const map: Record<string, string> = {
      teams: "部门与团队",
      projects: "项目与业务线",
      members: "成员与交接",
      roles: "角色与权限",
      "approval-policies": "审批策略",
      audit: "孤儿巡检与审计",
    };
    const key = pathname.slice("/governance/".length);
    return { section: "组织与治理", page: map[key] || "治理中心", pageHref: pathname };
  }
  if (pathname.startsWith("/settings/")) {
    const map: Record<string, string> = {
      environments: "标准环境目录",
      clusters: "K8s 集群管理",
      registries: "镜像仓库管理",
      git: "Git 与 Webhook",
      notifications: "消息通知渠道",
    };
    const key = pathname.slice("/settings/".length);
    return { section: "基础设施", page: map[key] || "平台设置", pageHref: pathname };
  }
  return { section: "KubeDock", page: "控制台", pageHref: "/apps" };
}

export default function AppShell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname() || "/apps";
  const router = useRouter();
  const [compact, setCompact] = useState(false);
  const [governanceOpen, setGovernanceOpen] = useState(false);
  const inGovernance = pathname.startsWith("/governance/");
  useEffect(() => {
    setGovernanceOpen(localStorage.getItem("kubedock-governance-open") === "true");
  }, []);
  const [passwordOpen, setPasswordOpen] = useState(false);
  const [mobileOpen, setMobileOpen] = useState(false);
  const [showCreateModal, setShowCreateModal] = useState(false);
  const [cmdOpen, setCmdOpen] = useState(false);
  const { theme, setTheme, toggleTheme } = useTheme();
  const {
    members,
    roles,
    hasPermission,
    currentUser,
    demoAuthEnabled,
    logout,
    requirePasswordLogin,
    setCurrentUsername,
    freeze,
    runtimeStatus,
    pendingApprovalCount,
  } = useGovernance();

  const canCreateApp = hasPermission("app:create");
  const crumb = useMemo(() => resolveBreadcrumbs(pathname), [pathname]);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "[" && !e.repeat && !e.isComposing && !e.metaKey && !e.ctrlKey && !e.altKey &&
          window.matchMedia("(min-width: 1024px)").matches &&
          !(e.target instanceof Element && e.target.closest("input, textarea, select, [contenteditable], [role=textbox], .xterm"))) {
        e.preventDefault();
        setCompact((v) => !v);
      }
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setCmdOpen((v) => !v);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);

  const handleCreated = (app: AppSummary) => {
    router.push(`/apps/${app.code}`);
    router.refresh();
  };

  const navRowClass = (active: boolean) =>
    `flex items-center justify-between rounded-lg px-2.5 py-1.5 text-[13px] font-medium transition ${
      active
        ? "kd-nav-active text-white"
        : "text-slate-400 hover:bg-slate-800/60 hover:text-slate-100"
    }`;

  const sidebarContent = (iconsOnly: boolean) => (
    <div className="flex h-full flex-col justify-between overflow-y-auto border-r border-slate-800/80 bg-[#0b1120]">
      <div>
        {/* Minimal Precision Brand Bar */}
        <div className="flex h-12 items-center justify-between border-b border-slate-800/80 px-4">
          <Link
            href="/apps"
            onClick={() => setMobileOpen(false)}
            className="flex items-center gap-2.5"
          >
            <div className="flex h-6 w-6 items-center justify-center rounded-md bg-sky-500 font-mono text-[11px] font-bold tracking-tight text-white">
              K
            </div>
            <span hidden={iconsOnly} className="text-[14px] font-semibold tracking-tight text-white">
              KubeDock
            </span>
            <span hidden={iconsOnly} className="rounded border border-slate-800 bg-slate-900 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
              v1.0
            </span>
          </Link>
        </div>

        {/* Quick Search (⌘K) + Primary CTA */}
        <div className="space-y-2 px-3 pt-3">
          <button
            type="button"
            aria-label="搜索或跳转"
            onClick={() => {
              setMobileOpen(false);
              setCmdOpen(true);
            }}
            className="flex w-full items-center justify-between rounded-lg border border-slate-800 bg-slate-900/70 px-2.5 py-1.5 text-xs text-slate-400 transition hover:border-slate-700 hover:text-slate-200"
          >
            <span className="inline-flex items-center gap-2">
              <Search className="h-3.5 w-3.5" aria-hidden="true" />
              {!iconsOnly && "搜索或跳转…"}
            </span>
            <kbd hidden={iconsOnly} className="rounded border border-slate-700 bg-slate-950 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
              ⌘K
            </kbd>
          </button>

          {canCreateApp && (
            <button
              type="button"
              aria-label="新建应用"
              onClick={() => {
                setMobileOpen(false);
                setShowCreateModal(true);
              }}
              className="flex w-full items-center justify-center gap-1.5 rounded-lg bg-sky-500 px-3 py-1.5 text-xs font-medium text-white transition hover:bg-sky-400"
            >
              <Plus className="h-3.5 w-3.5" aria-hidden="true" />
              {!iconsOnly && "新建应用"}
            </button>
          )}
        </div>

        {/* Navigation Groups */}
        <nav className="mt-4 space-y-5 px-2.5 pb-4" aria-label="主导航">
          <div>
            <div hidden={iconsOnly} className="mb-1 px-2.5 text-[11px] font-medium tracking-wide text-slate-500">
              交付工作台
            </div>
            <div className="space-y-0.5">
              {PRIMARY_NAV.map((item) => {
                const Icon = item.icon;
                const active = item.match(pathname);
                return (
                  <Link
                    key={item.href}
                    href={item.href}
                    title={item.label}
                    aria-label={item.label}
                    aria-current={active ? "page" : undefined}
                    onClick={() => setMobileOpen(false)}
                    className={navRowClass(active)}
                  >
                    <span className="inline-flex items-center gap-2.5">
                      <Icon className="h-3.5 w-3.5 shrink-0 opacity-85" aria-hidden="true" />
                      {!iconsOnly && item.label}
                    </span>
                    {!iconsOnly && item.badge && pendingApprovalCount > 0 && (
                      <span
                        role="status"
                        aria-atomic="true"
                        aria-label={`${pendingApprovalCount} 项待审批`}
                        className="kd-num rounded-full bg-amber-500/20 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-amber-300"
                      >
                        {pendingApprovalCount}
                      </span>
                    )}
                  </Link>
                );
              })}
            </div>
          </div>

          <div>
            <button type="button" title="组织与治理" aria-label="组织与治理"
              aria-expanded={inGovernance || governanceOpen}
              onClick={() => {
                const next = !governanceOpen;
                setGovernanceOpen(next);
                localStorage.setItem("kubedock-governance-open", String(next));
              }}
              disabled={inGovernance}
              className={navRowClass(inGovernance)}>
              <ShieldCheck className="h-3.5 w-3.5" aria-hidden="true" />
              {!iconsOnly && <>
                <span className="ml-2">组织与治理</span>
                <ChevronRight aria-hidden="true" className={`ml-1 h-3 w-3 transition-transform ${inGovernance || governanceOpen ? "rotate-90" : ""}`} />
              </>}
            </button>
            <div className="space-y-0.5">
              {(inGovernance || governanceOpen) && GOVERNANCE_NAV.map((item) => {
                const Icon = item.icon;
                const active = pathname === item.href;
                return (
                  <Link
                    key={item.href}
                    href={item.href}
                    title={item.label}
                    aria-label={item.label}
                    aria-current={active ? "page" : undefined}
                    onClick={() => setMobileOpen(false)}
                    className={navRowClass(active)}
                  >
                    <span className="inline-flex items-center gap-2.5">
                      <Icon className="h-3.5 w-3.5 shrink-0 opacity-85" aria-hidden="true" />
                      {!iconsOnly && item.label}
                    </span>
                    {!iconsOnly && item.href === "/governance/audit" && freeze?.enabled && (
                      <span className="rounded bg-rose-500/20 px-1.5 py-0.5 text-[10px] font-semibold text-rose-300">
                        封网中
                      </span>
                    )}
                  </Link>
                );
              })}
            </div>
          </div>

          <div>
            <div hidden={iconsOnly} className="mb-1 px-2.5 text-[11px] font-medium tracking-wide text-slate-500">
              基础设施
            </div>
            <div className="space-y-0.5">
              {SETTINGS_NAV.filter(
                (item) =>
                  demoAuthEnabled ||
                  currentUser?.role === "platform_admin" ||
                  item.href === "/clusters" ||
                  item.href === "/settings/environments"
              ).map((item) => {
                const Icon = item.icon;
                const active = item.match(pathname);
                return (
                  <Link
                    key={item.href}
                    href={item.href}
                    title={item.label}
                    aria-label={item.label}
                    aria-current={active ? "page" : undefined}
                    onClick={() => setMobileOpen(false)}
                    className={navRowClass(active)}
                  >
                    <span className="inline-flex items-center gap-2.5">
                      <Icon className="h-3.5 w-3.5 shrink-0 opacity-85" aria-hidden="true" />
                      {!iconsOnly && item.label}
                    </span>
                  </Link>
                );
              })}
            </div>
          </div>
        </nav>
      </div>

      {/* Compact Footer: Auth Switcher + Segmented Theme */}
      <div hidden={iconsOnly} className="space-y-2 border-t border-slate-800/80 p-3">
        {passwordOpen && <ChangePasswordModal onClose={() => setPasswordOpen(false)} onSaved={() => {
          setPasswordOpen(false);
          requirePasswordLogin();
        }} />}
        {currentUser && (
          <div className="rounded-lg border border-slate-800 bg-slate-900/70 p-2">
            <div className="mb-1 flex items-center gap-1.5 text-[10px] font-medium text-slate-400">
              <UserCheck className="h-3 w-3 text-slate-400" aria-hidden="true" />
              {demoAuthEnabled ? "演示身份切换" : "已登录账号"}
            </div>
            {demoAuthEnabled ? (
              <select
                aria-label="演示身份切换"
                value={currentUser.username}
                onChange={(e) => setCurrentUsername(e.target.value)}
                className="w-full rounded-md border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-white"
              >
                {members
                  .filter((m) => (m.status || "active") === "active")
                  .map((m) => (
                    <option key={m.username} value={m.username}>
                      {m.display_name}（{getRoleMeta(m.role, roles).label}）
                    </option>
                  ))}
              </select>
            ) : (
              <div className="flex items-center justify-between gap-2 text-xs text-slate-200">
                <span className="truncate">
                  {currentUser.display_name}（{getRoleMeta(currentUser.role, roles).label}）
                </span>
                <button type="button" className="shrink-0 text-sky-300 hover:underline" onClick={() => setPasswordOpen(true)}>修改密码</button>
                <button type="button" className="shrink-0 text-sky-300 hover:underline" onClick={logout}>
                  退出
                </button>
              </div>
            )}
          </div>
        )}

        <div className="grid grid-cols-2 gap-1 rounded-lg border border-slate-800 bg-slate-900/70 p-0.5">
          <button
            type="button"
            onClick={() => setTheme("light")}
            className={`inline-flex items-center justify-center gap-1.5 rounded-md py-1 text-[11px] font-medium transition ${
              theme === "light"
                ? "bg-slate-800 text-white shadow-xs"
                : "text-slate-400 hover:text-slate-200"
            }`}
          >
            <Sun className="h-3 w-3" aria-hidden="true" />
            亮色
          </button>
          <button
            type="button"
            onClick={() => setTheme("dark")}
            className={`inline-flex items-center justify-center gap-1.5 rounded-md py-1 text-[11px] font-medium transition ${
              theme === "dark"
                ? "bg-slate-800 text-white shadow-xs"
                : "text-slate-400 hover:text-slate-200"
            }`}
          >
            <Moon className="h-3 w-3" aria-hidden="true" />
            暗色
          </button>
        </div>
      </div>
    </div>
  );

  return (
    <div className="flex min-h-screen bg-[#090d16] text-slate-100">
      {/* Desktop Sidebar */}
      <aside className={`sticky top-0 hidden h-screen shrink-0 lg:block ${compact ? "w-[60px]" : "w-[232px]"}`}>
        {sidebarContent(compact)}
      </aside>

      {/* Mobile Drawer */}
      {mobileOpen && (
        <div className="fixed inset-0 z-50 flex lg:hidden">
          <div className="w-[232px]">{sidebarContent(false)}</div>
          <div
            className="flex-1 bg-black/60 backdrop-blur-xs"
            onClick={() => setMobileOpen(false)}
          />
        </div>
      )}

      {/* Main Workspace */}
      <div className="flex min-w-0 flex-1 flex-col">
        {/* Global Freeze Banner */}
        {freeze?.enabled && (
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-rose-500/30 bg-rose-500/10 px-6 py-2 text-xs text-rose-200">
            <span className="inline-flex items-center gap-2 font-medium">
              <Lock className="h-3.5 w-3.5 shrink-0 text-rose-400" aria-hidden="true" />
              全局生产封网生效中：{freeze.reason}（紧急回滚仍放行）
            </span>
            <Link href="/governance/audit" className="underline hover:text-white">
              前往解除或查看审计 →
            </Link>
          </div>
        )}

        {/* Desktop Precision Context Topbar */}
        <header className="kd-topbar sticky top-0 z-30 hidden items-center justify-between px-6 lg:flex">
          <nav aria-label="面包屑导航" className="flex items-center gap-1.5 text-xs">
            <button type="button" onClick={() => setCompact((v) => !v)}
              aria-label={compact ? "展开侧栏" : "收起侧栏"} aria-expanded={!compact}
              aria-keyshortcuts="[" title="切换侧栏 ([)" className="mr-2 rounded p-1 hover:bg-slate-800">
              <Menu className="h-4 w-4" />
            </button>
            <span className="text-slate-500">{crumb.section}</span>
            <ChevronRight className="h-3 w-3 text-slate-500" aria-hidden="true" />
            <Link
              href={crumb.pageHref}
              className={
                crumb.detail
                  ? "text-slate-400 transition hover:text-white"
                  : "font-medium text-white"
              }
            >
              {crumb.page}
            </Link>
            {crumb.detail && (
              <>
                <ChevronRight className="h-3 w-3 text-slate-500" aria-hidden="true" />
                <span className="font-mono font-medium text-white">{crumb.detail}</span>
              </>
            )}
          </nav>

          <div className="flex items-center gap-2">
            {runtimeStatus && (
              <>
                <span className="inline-flex items-center gap-1.5 rounded-full border border-slate-800 bg-slate-900/70 px-2.5 py-1 text-[11px] text-slate-300">
                  <Database className="h-3 w-3 text-slate-400" aria-hidden="true" />
                  <span
                    className={`h-1.5 w-1.5 rounded-full ${
                      runtimeStatus.postgres_connected ? "bg-emerald-400" : "bg-slate-500"
                    }`}
                  />
                  <span>{runtimeStatus.postgres_connected ? "PostgreSQL" : "内存模式"}</span>
                </span>
                <Link
                  href="/clusters"
                  className="inline-flex items-center gap-1.5 rounded-full border border-slate-800 bg-slate-900/70 px-2.5 py-1 font-mono text-[11px] text-slate-300 transition hover:border-slate-700 hover:text-white"
                  title="查看 K8s 集群控制台"
                >
                  <Server className="h-3 w-3 text-slate-400" aria-hidden="true" />
                  <span
                    className={`h-1.5 w-1.5 rounded-full ${
                      runtimeStatus.k8s_connected ? "bg-emerald-400" : "bg-amber-400"
                    }`}
                  />
                  <span>
                    {runtimeStatus.k8s_connected
                      ? runtimeStatus.k8s_version || "K8s Live"
                      : "K8s Mock"}
                  </span>
                </Link>
              </>
            )}
            <button
              type="button"
              onClick={toggleTheme}
              aria-label={theme === "dark" ? "切换到亮色主题" : "切换到暗色主题"}
              title={theme === "dark" ? "切换到亮色主题" : "切换到暗色主题"}
              className="inline-flex h-7 w-7 items-center justify-center rounded-lg border border-slate-800 bg-slate-900/70 text-slate-400 transition hover:border-slate-700 hover:text-white"
            >
              {theme === "dark" ? (
                <Sun className="h-3.5 w-3.5" aria-hidden="true" />
              ) : (
                <Moon className="h-3.5 w-3.5" aria-hidden="true" />
              )}
            </button>
          </div>
        </header>

        {/* Mobile Header */}
        <header className="kd-topbar sticky top-0 z-30 flex items-center justify-between px-4 lg:hidden">
          <button
            type="button"
            aria-label={mobileOpen ? "关闭侧边栏" : "打开侧边栏"}
            onClick={() => setMobileOpen((v) => !v)}
            className="rounded-lg border border-slate-700 p-1.5 text-slate-300"
          >
            {mobileOpen ? <X className="h-4 w-4" aria-hidden="true" /> : <Menu className="h-4 w-4" aria-hidden="true" />}
          </button>
          <nav aria-label="面包屑导航" className="flex min-w-0 items-center gap-1 text-sm font-semibold text-white">
            {crumb.detail ? <>
              <Link href={crumb.pageHref} className="shrink-0">{crumb.page}</Link>
              <ChevronRight className="h-3 w-3 shrink-0" aria-hidden="true" />
              <span className="truncate">{crumb.detail}</span>
            </> : <span>{crumb.page}</span>}
          </nav>
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              aria-label="打开命令面板"
              onClick={() => setCmdOpen(true)}
              className="rounded-lg border border-slate-700 p-1.5 text-slate-300"
              title="命令面板 (⌘K)"
            >
              <Search className="h-4 w-4" aria-hidden="true" />
            </button>
            <button
              type="button"
              aria-label={theme === "dark" ? "切换到亮色主题" : "切换到暗色主题"}
              onClick={toggleTheme}
              className="rounded-lg border border-slate-700 p-1.5 text-slate-300"
              title={theme === "dark" ? "切换到亮色主题" : "切换到暗色主题"}
            >
              {theme === "dark" ? <Sun className="h-4 w-4" aria-hidden="true" /> : <Moon className="h-4 w-4" aria-hidden="true" />}
            </button>
            {canCreateApp && (
              <button
                type="button"
                onClick={() => setShowCreateModal(true)}
                className="rounded-lg bg-sky-500 px-2.5 py-1 text-xs font-medium text-white"
              >
                + 新建
              </button>
            )}
          </div>
        </header>

        <main className="mx-auto w-full max-w-7xl flex-1 px-5 py-6 sm:px-7">
          {children}
        </main>
      </div>

      <CreateAppModal
        open={showCreateModal && canCreateApp}
        onClose={() => setShowCreateModal(false)}
        onCreated={handleCreated}
      />
      <CommandPalette
        open={cmdOpen}
        onClose={() => setCmdOpen(false)}
        onOpenCreateApp={canCreateApp ? () => setShowCreateModal(true) : undefined}
      />
    </div>
  );
}
