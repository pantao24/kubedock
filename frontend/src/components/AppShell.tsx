"use client";

import { MyTokensModal } from "./iam/TokenManager";
import ChangePasswordModal from "./ChangePasswordModal";
import React, { useEffect, useState } from "react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import {
  AlertTriangle,
  ArrowLeft,
  BadgeCheck,
  BookKey,
  Boxes,
  ChevronRight,
  Database,
  FileCode2,
  FolderKanban,
  GitBranch,
  GitFork,
  Inbox,
  KeyRound,
  Layers,
  LayoutDashboard,
  Link2,
  Lock,
  Menu,
  Moon,
  PanelLeftClose,
  PanelLeftOpen,
  PlayCircle,
  Plug,
  Plus,
  Rocket,
  ScrollText,
  Search,
  Server,
  Settings2,
  Shield,
  ShieldCheck,
  Snowflake,
  Sun,
  UserCog,
  Users,
  UsersRound,
  X,
} from "lucide-react";
import { administration, adminPermissions, isAdminPath, matchesPage, workbench } from "@/lib/navigation";
import CreateAppModal from "@/components/CreateAppModal";
import CommandPalette from "@/components/CommandPalette";
import { useTheme } from "@/components/ThemeProvider";
import { useGovernance } from "@/components/UserContext";
import { AppSummary, getRoleMeta } from "@/lib/types";

const NAV_ICONS: Record<string, React.ComponentType<{ className?: string }>> = {
  "/": LayoutDashboard,
  "/apps": Boxes,
  "/runs": PlayCircle,
  "/releases": Rocket,
  "/swimlanes": GitFork,
  "/clusters": Server,
  "/infra/environments": Layers,
  "/itsm/tickets": Inbox,
  "/itsm/workflows": GitBranch,
  "/itsm/scripts": FileCode2,
  "/itsm/policies": ShieldCheck,
  "/itsm/freeze": Snowflake,
  "/cmdb/projects": FolderKanban,
  "/cmdb/teams": Users,
  "/cmdb/orphans": AlertTriangle,
  "/admin/iam/users": UserCog,
  "/admin/iam/groups": UsersRound,
  "/admin/iam/tokens": KeyRound,
  "/admin/iam/sources": Link2,
  "/admin/iam/roles": Shield,
  "/admin/iam/permissions": BookKey,
  "/admin/iam/bindings": BadgeCheck,
  "/admin/system/audit": ScrollText,
  "/admin/system/integrations": Plug,
};

function BrandMark() {
  return (
    <div className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-gradient-to-br from-[#2563EB] to-[#4F46E5] text-white shadow-xs">
      <svg viewBox="0 0 20 20" fill="none" className="h-4 w-4" aria-hidden="true">
        <path
          d="M10 2.5L16.5 6.25V13.75L10 17.5L3.5 13.75V6.25L10 2.5Z"
          stroke="currentColor"
          strokeWidth="1.6"
          strokeLinejoin="round"
        />
        <path d="M10 10L16.5 6.25M10 10L3.5 6.25M10 10V17.5" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" />
      </svg>
    </div>
  );
}

export default function AppShell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname() || "/";
  const router = useRouter();
  const [compact, setCompact] = useState(false);
  const [tokensOpen, setTokensOpen] = useState(false);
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

  const admin = isAdminPath(pathname);
  const canAdmin = currentUser?.role === "platform_admin" || adminPermissions.some(hasPermission);
  const groups = admin ? administration : workbench;
  const canCreateApp = !admin && hasPermission("app:create");
  const group = groups.find(({ items }) => items.some(({ href }) => matchesPage(pathname, href)));
  const page = group?.items.find(({ href }) => matchesPage(pathname, href));
  const crumb = {
    section: group?.label || (admin ? "系统管理后台" : "运维工作台"),
    page: page?.label || "总览",
    pageHref: page?.href || "/",
    detail: page && pathname !== page.href ? pathname.slice(page.href.length + 1) : "",
  };

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (
        e.key === "[" &&
        !e.repeat &&
        !e.isComposing &&
        !e.metaKey &&
        !e.ctrlKey &&
        !e.altKey &&
        window.matchMedia("(min-width: 1024px)").matches &&
        !(
          e.target instanceof Element &&
          e.target.closest("input, textarea, select, [contenteditable], [role=textbox], .xterm")
        )
      ) {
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

  const navRowClass = (active: boolean, iconsOnly: boolean) =>
    `group relative flex items-center ${iconsOnly ? "justify-center px-0" : "justify-between px-2.5"} h-8 rounded-lg text-[13px] font-medium transition-colors duration-150 ${
      active
        ? "kd-nav-active text-white"
        : "text-slate-400 hover:bg-slate-800/60 hover:text-slate-100"
    }`;

  const initials = (currentUser?.display_name || currentUser?.username || "U").slice(0, 2).toUpperCase();

  const sidebarContent = (iconsOnly: boolean) => (
    <div className="kd-sidebar flex h-full flex-col overflow-hidden">
      {/* Pinned Top Brand Bar */}
      <div className="shrink-0">
        <div className={`flex h-[52px] items-center border-b border-slate-800/80 ${iconsOnly ? "justify-center px-2" : "justify-between px-3.5"}`}>
          <Link
            href={admin ? "/admin/iam/users" : "/"}
            onClick={() => setMobileOpen(false)}
            className="flex items-center gap-2.5"
            title="KubeDock"
          >
            <BrandMark />
            {!iconsOnly && (
              <div className="flex items-center gap-2">
                <span className="text-[14px] font-semibold tracking-tight text-white">KubeDock</span>
                <span className="rounded-md border border-slate-800 bg-slate-900/80 px-1.5 py-0.5 font-mono text-[10px] font-medium text-slate-400">
                  v1.0
                </span>
              </div>
            )}
          </Link>
        </div>

        {/* Context Action Strip */}
        <div className={`space-y-2 pt-3 ${iconsOnly ? "px-2" : "px-3"}`}>
          {admin ? (
            <Link
              href="/"
              onClick={() => setMobileOpen(false)}
              title="返回运维工作台"
              className={`flex h-8 w-full items-center ${iconsOnly ? "justify-center" : "gap-2 px-2.5"} rounded-lg border border-slate-800 bg-slate-900/70 text-xs font-medium text-slate-300 transition hover:border-slate-700 hover:text-white`}
            >
              <ArrowLeft className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
              {!iconsOnly && <span>返回运维工作台</span>}
            </Link>
          ) : canCreateApp ? (
            <button
              type="button"
              aria-label="新建应用"
              title={iconsOnly ? "新建应用" : undefined}
              onClick={() => {
                setMobileOpen(false);
                setShowCreateModal(true);
              }}
              className="flex h-8 w-full items-center justify-center gap-1.5 rounded-lg bg-sky-500 px-3 text-xs font-medium text-white transition active:scale-[0.985] hover:bg-sky-400"
            >
              <Plus className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
              {!iconsOnly && <span>新建应用</span>}
            </button>
          ) : null}
        </div>
      </div>

      {/* Scrollable Navigation Region */}
      <nav
        className={`mt-3 min-h-0 flex-1 space-y-4 overflow-y-auto pb-3 ${iconsOnly ? "px-2" : "px-2.5"}`}
        aria-label={admin ? "系统管理导航" : "运维工作台导航"}
      >
        {groups.map(({ label, items }, idx) => (
          <div key={label}>
            {iconsOnly ? (
              idx > 0 && <div className="mx-2 mb-2 border-t border-slate-800/80" />
            ) : (
              <p className="mb-1.5 px-2.5 text-[11px] font-medium tracking-wider text-slate-500 uppercase">
                {label}
              </p>
            )}
            <div className="space-y-0.5">
              {items.map(({ href, label: itemLabel }) => {
                const active = matchesPage(pathname, href);
                const Icon = NAV_ICONS[href] || LayoutDashboard;
                const badgeCount = href === "/itsm/tickets" ? pendingApprovalCount : 0;
                return (
                  <Link
                    key={href}
                    href={href}
                    title={iconsOnly ? itemLabel : undefined}
                    aria-label={iconsOnly ? itemLabel : undefined}
                    aria-current={active ? "page" : undefined}
                    onClick={() => setMobileOpen(false)}
                    className={navRowClass(active, iconsOnly)}
                  >
                    <span className="flex min-w-0 items-center gap-2.5">
                      <Icon
                        className={`h-4 w-4 shrink-0 transition-colors ${
                          active ? "text-sky-400" : "text-slate-500 group-hover:text-slate-300"
                        }`}
                        aria-hidden="true"
                      />
                      {!iconsOnly && <span className="truncate">{itemLabel}</span>}
                    </span>
                    {!iconsOnly && badgeCount > 0 && (
                      <span className="kd-num rounded-full border border-amber-500/30 bg-amber-500/15 px-1.5 py-0.25 font-mono text-[10px] font-semibold text-amber-300">
                        {badgeCount}
                      </span>
                    )}
                    {iconsOnly && badgeCount > 0 && (
                      <span className="absolute top-1 right-1 h-1.5 w-1.5 rounded-full bg-amber-400" />
                    )}
                  </Link>
                );
              })}
            </div>
          </div>
        ))}
      </nav>

      {/* Pinned Compact Footer (Never Overflows Viewport) */}
      {iconsOnly ? (
        <div className="mt-auto shrink-0 space-y-1.5 border-t border-slate-800/80 p-2">
          {!admin && canAdmin && (
            <Link
              href="/admin/iam/users"
              onClick={() => setMobileOpen(false)}
              title="进入系统管理后台（IAM / 身份源 / 审计）"
              aria-label="系统管理后台"
              className="flex h-8 w-full items-center justify-center rounded-lg border border-slate-800 bg-slate-900/60 text-slate-400 transition hover:border-slate-700 hover:text-white"
            >
              <Settings2 className="h-4 w-4" aria-hidden="true" />
            </Link>
          )}
          <button
            type="button"
            onClick={toggleTheme}
            title={theme === "dark" ? "切换到亮色主题" : "切换到暗色主题"}
            aria-label={theme === "dark" ? "切换到亮色主题" : "切换到暗色主题"}
            className="flex h-8 w-full items-center justify-center rounded-lg border border-slate-800 bg-slate-900/60 text-slate-400 transition hover:border-slate-700 hover:text-white"
          >
            {theme === "dark" ? <Sun className="h-3.5 w-3.5" /> : <Moon className="h-3.5 w-3.5" />}
          </button>
        </div>
      ) : (
        <div className="shrink-0 space-y-2 border-t border-slate-800/80 p-3">
          {passwordOpen && (
            <ChangePasswordModal
              onClose={() => setPasswordOpen(false)}
              onSaved={() => {
                setPasswordOpen(false);
                requirePasswordLogin();
              }}
            />
          )}

          {currentUser && (
            <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-2.5">
              <div className="flex items-center gap-2">
                <div className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-sky-500/15 font-mono text-[11px] font-semibold text-sky-300">
                  {initials}
                </div>
                <div className="min-w-0 flex-1">
                  <div className="flex items-center justify-between gap-1">
                    <span className="truncate text-xs font-medium text-white">
                      {currentUser.display_name}
                    </span>
                    {!demoAuthEnabled && (
                      <button
                        type="button"
                        className="shrink-0 text-[11px] text-slate-400 transition hover:text-white"
                        onClick={logout}
                      >
                        退出
                      </button>
                    )}
                  </div>
                  <div className="truncate text-[10px] text-slate-400">
                    {getRoleMeta(currentUser.role, roles).label}
                  </div>
                </div>
              </div>

              {demoAuthEnabled && (
                <select
                  aria-label="演示身份切换"
                  value={currentUser.username}
                  onChange={(e) => setCurrentUsername(e.target.value)}
                  className="mt-2 h-7 w-full rounded-md border border-slate-700 bg-slate-950 px-2 text-[11px] text-white outline-none focus:border-sky-500 focus:ring-2 focus:ring-sky-500/20"
                >
                  {members
                    .filter((m) => (m.status || "active") === "active")
                    .map((m) => (
                      <option key={m.username} value={m.username}>
                        {m.display_name}（{getRoleMeta(m.role, roles).label}）
                      </option>
                    ))}
                </select>
              )}

              <div className="mt-2 flex items-center gap-3 border-t border-slate-800/80 pt-2 text-[11px] text-slate-400">
                <button
                  type="button"
                  className="transition hover:text-sky-300"
                  onClick={() => {
                    setMobileOpen(false);
                    setTokensOpen(true);
                  }}
                >
                  我的 API Token
                </button>
                {!demoAuthEnabled && (
                  <button
                    type="button"
                    className="transition hover:text-sky-300"
                    onClick={() => setPasswordOpen(true)}
                  >
                    修改密码
                  </button>
                )}
              </div>
            </div>
          )}

          {/* Segmented Theme Switcher */}
          <div className="grid grid-cols-2 gap-1 rounded-lg border border-slate-800 bg-slate-900/60 p-0.5">
            <button
              type="button"
              onClick={() => setTheme("light")}
              className={`inline-flex h-7 items-center justify-center gap-1.5 rounded-md text-[11px] font-medium transition ${
                theme === "light"
                  ? "bg-slate-800 text-white shadow-2xs"
                  : "text-slate-400 hover:text-slate-200"
              }`}
            >
              <Sun className="h-3 w-3" aria-hidden="true" />
              亮色
            </button>
            <button
              type="button"
              onClick={() => setTheme("dark")}
              className={`inline-flex h-7 items-center justify-center gap-1.5 rounded-md text-[11px] font-medium transition ${
                theme === "dark"
                  ? "bg-slate-800 text-white shadow-2xs"
                  : "text-slate-400 hover:text-slate-200"
              }`}
            >
              <Moon className="h-3 w-3" aria-hidden="true" />
              暗色
            </button>
          </div>
        </div>
      )}
    </div>
  );

  return (
    <div className="flex min-h-screen bg-[#090d16] text-slate-100">
      {tokensOpen && <MyTokensModal onClose={() => setTokensOpen(false)} />}

      {/* Desktop Sidebar */}
      <aside
        className={`sticky top-0 hidden h-screen shrink-0 transition-[width] duration-150 lg:block ${
          compact ? "w-[60px]" : "w-[236px]"
        }`}
      >
        {sidebarContent(compact)}
      </aside>

      {/* Mobile Drawer */}
      {mobileOpen && (
        <div className="fixed inset-0 z-50 flex lg:hidden">
          <div className="w-[248px] shadow-2xl">{sidebarContent(false)}</div>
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
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-rose-500/30 bg-rose-500/10 px-6 py-2 text-xs text-rose-300">
            <span className="inline-flex items-center gap-2 font-medium">
              <Lock className="h-3.5 w-3.5 shrink-0 text-rose-400" aria-hidden="true" />
              全局生产封网生效中：{freeze.reason}（紧急回滚与灰度止血仍放行）
            </span>
            <Link href="/itsm/freeze" className="font-medium underline underline-offset-4 hover:text-white">
              前往解除或查看审计 →
            </Link>
          </div>
        )}

        {/* Desktop Precision Context Topbar (h-[52px]) */}
        <header className="kd-topbar sticky top-0 z-30 hidden items-center justify-between gap-4 px-6 lg:flex">
          <nav aria-label="面包屑导航" className="flex min-w-0 items-center gap-1.5 text-xs">
            <button
              type="button"
              onClick={() => setCompact((v) => !v)}
              aria-label={compact ? "展开侧栏" : "收起侧栏"}
              aria-expanded={!compact}
              aria-keyshortcuts="["
              title="切换侧栏 ([)"
              className="mr-1.5 inline-flex h-7 w-7 items-center justify-center rounded-md text-slate-400 transition hover:bg-slate-800 hover:text-white"
            >
              {compact ? (
                <PanelLeftOpen className="h-4 w-4" aria-hidden="true" />
              ) : (
                <PanelLeftClose className="h-4 w-4" aria-hidden="true" />
              )}
            </button>
            <span className="truncate text-slate-500">{crumb.section}</span>
            <ChevronRight className="h-3.5 w-3.5 shrink-0 text-slate-500/70" aria-hidden="true" />
            <Link
              href={crumb.pageHref}
              className={
                crumb.detail
                  ? "truncate text-slate-400 transition hover:text-white"
                  : "truncate font-medium text-white"
              }
            >
              {crumb.page}
            </Link>
            {crumb.detail && (
              <>
                <ChevronRight className="h-3.5 w-3.5 shrink-0 text-slate-500/70" aria-hidden="true" />
                <span className="truncate font-mono font-medium text-white">{crumb.detail}</span>
              </>
            )}
          </nav>

          <div className="flex shrink-0 items-center gap-2">
            {/* Refined ⌘K Search Trigger Pill */}
            <button
              type="button"
              onClick={() => setCmdOpen(true)}
              aria-label="打开命令面板"
              className="inline-flex h-8 items-center gap-2.5 rounded-lg border border-slate-800 bg-slate-900/60 px-2.5 text-xs text-slate-400 transition hover:border-slate-700 hover:text-slate-200"
            >
              <Search className="h-3.5 w-3.5" aria-hidden="true" />
              <span className="hidden xl:inline">搜索应用、集群或命令…</span>
              <span className="xl:hidden">搜索…</span>
              <kbd className="rounded border border-slate-700 bg-slate-950 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
                ⌘K
              </kbd>
            </button>

            {/* Runtime Health Pills */}
            {runtimeStatus && (
              <div className="hidden items-center gap-1.5 xl:flex">
                <span className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-slate-800 bg-slate-900/60 px-2.5 text-[11px] text-slate-300">
                  <span
                    className={`h-1.5 w-1.5 rounded-full ${
                      runtimeStatus.postgres_connected ? "bg-emerald-500" : "bg-slate-500"
                    }`}
                  />
                  <Database className="h-3 w-3 text-slate-500" aria-hidden="true" />
                  <span>{runtimeStatus.postgres_connected ? "PostgreSQL" : "Memory"}</span>
                </span>
                <Link
                  href="/clusters"
                  className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-slate-800 bg-slate-900/60 px-2.5 font-mono text-[11px] text-slate-300 transition hover:border-slate-700 hover:text-white"
                  title="查看 K8s 集群控制台"
                >
                  <span
                    className={`h-1.5 w-1.5 rounded-full ${
                      runtimeStatus.k8s_connected ? "bg-emerald-500" : "bg-amber-500"
                    }`}
                  />
                  <Server className="h-3 w-3 text-slate-500" aria-hidden="true" />
                  <span>
                    {runtimeStatus.k8s_connected
                      ? runtimeStatus.k8s_version || "K8s Live"
                      : "K8s Mock"}
                  </span>
                </Link>
              </div>
            )}

            {/* Mode Switcher Capsule: Workbench <-> System Admin */}
            {canAdmin && (
              <Link
                href={admin ? "/" : "/admin/iam/users"}
                className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-slate-800 bg-slate-900/70 px-3 text-xs font-medium text-slate-200 transition hover:border-sky-500/40 hover:bg-sky-500/10 hover:text-sky-300"
                title={admin ? "返回运维工作台" : "进入系统管理后台（IAM / 身份源 / 审计）"}
              >
                {admin ? (
                  <>
                    <ArrowLeft className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>返回工作台</span>
                  </>
                ) : (
                  <>
                    <Settings2 className="h-3.5 w-3.5" aria-hidden="true" />
                    <span>系统管理后台</span>
                  </>
                )}
              </Link>
            )}

            {/* Theme Quick Toggle */}
            <button
              type="button"
              onClick={toggleTheme}
              aria-label={theme === "dark" ? "切换到亮色主题" : "切换到暗色主题"}
              title={theme === "dark" ? "切换到亮色主题" : "切换到暗色主题"}
              className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-slate-800 bg-slate-900/60 text-slate-400 transition hover:border-slate-700 hover:text-white"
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
            className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-slate-800 text-slate-300"
          >
            {mobileOpen ? <X className="h-4 w-4" aria-hidden="true" /> : <Menu className="h-4 w-4" aria-hidden="true" />}
          </button>
          <nav aria-label="面包屑导航" className="flex min-w-0 items-center gap-1 text-sm font-semibold text-white">
            {crumb.detail ? (
              <>
                <Link href={crumb.pageHref} className="shrink-0 text-slate-400">
                  {crumb.page}
                </Link>
                <ChevronRight className="h-3 w-3 shrink-0 text-slate-500" aria-hidden="true" />
                <span className="truncate font-mono">{crumb.detail}</span>
              </>
            ) : (
              <span className="truncate">{crumb.page}</span>
            )}
          </nav>
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              aria-label="打开命令面板"
              onClick={() => setCmdOpen(true)}
              className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-slate-800 text-slate-300"
              title="命令面板 (⌘K)"
            >
              <Search className="h-4 w-4" aria-hidden="true" />
            </button>
            <button
              type="button"
              aria-label={theme === "dark" ? "切换到亮色主题" : "切换到暗色主题"}
              onClick={toggleTheme}
              className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-slate-800 text-slate-300"
              title={theme === "dark" ? "切换到亮色主题" : "切换到暗色主题"}
            >
              {theme === "dark" ? <Sun className="h-4 w-4" aria-hidden="true" /> : <Moon className="h-4 w-4" aria-hidden="true" />}
            </button>
            {canCreateApp && (
              <button
                type="button"
                onClick={() => setShowCreateModal(true)}
                className="inline-flex h-8 items-center rounded-lg bg-sky-500 px-2.5 text-xs font-medium text-white"
              >
                + 新建
              </button>
            )}
          </div>
        </header>

        <main className="mx-auto w-full max-w-[1360px] flex-1 px-5 py-6 sm:px-7">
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
        canAdmin={canAdmin}
        onClose={() => setCmdOpen(false)}
        onOpenCreateApp={canCreateApp ? () => setShowCreateModal(true) : undefined}
      />
    </div>
  );
}
