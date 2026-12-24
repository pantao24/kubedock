"use client";

import { MyTokensModal } from "./iam/TokenManager";
import ChangePasswordModal from "./ChangePasswordModal";
import React, { useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { Plus, Menu, X, Sun, Moon, Lock, UserCheck, Search, ChevronRight, Database, Server, Settings } from "lucide-react";
import { administration, adminPermissions, isAdminPath, matchesPage, workbench } from "@/lib/navigation";
import CreateAppModal from "@/components/CreateAppModal";
import CommandPalette from "@/components/CommandPalette";
import { useTheme } from "@/components/ThemeProvider";
import { useGovernance } from "@/components/UserContext";
import { AppSummary, getRoleMeta } from "@/lib/types";

export default function AppShell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname() || "/apps";
  const router = useRouter();
  const [compact, setCompact] = useState(false);
  const [governanceOpen, setGovernanceOpen] = useState(false);
  const inGovernance = pathname.startsWith("/governance/");
  useEffect(() => {
    setGovernanceOpen(localStorage.getItem("kubedock-governance-open") === "true");
  }, []);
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
  const crumb = { section: group?.label || "KubeDock", page: page?.label || "控制台",
    pageHref: page?.href || "/", detail: page && pathname !== page.href ? pathname.slice(page.href.length + 1) : "" };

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
    <div className="flex h-full flex-col overflow-hidden border-r border-slate-800/80 bg-[#0b1120]">
      {/* Pinned Top Brand & Quick Actions */}
      <div className="shrink-0">
        {/* Minimal Precision Brand Bar */}
        <div className="flex h-12 items-center justify-between border-b border-slate-800/80 px-4">
          <Link
            href={admin ? "/admin/iam/users" : "/"}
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

        {admin && <div className="mx-3 mt-3 space-y-2">
          <Link href="/" onClick={() => setMobileOpen(false)} className={navRowClass(false)}>← 返回运维工作台</Link>
          <span className="inline-block rounded-lg bg-sky-500/15 px-3 py-1 text-xs text-sky-300">系统管理后台</span>
        </div>}
      </div>

      {/* Scrollable Navigation Region (never pushes footer out of viewport) */}
      <nav
        hidden={iconsOnly}
        className="mt-3 min-h-0 flex-1 space-y-3 overflow-y-auto px-2.5 pb-3"
        aria-label={admin ? "系统管理导航" : "运维工作台导航"}
      >
        {groups.map(({ label, items }) => <div key={label}>
          <p className="mb-1 px-2.5 text-[11px] font-medium text-slate-500">{label}</p>
          {items.map(({ href, label }) => <Link key={href} href={href}
            aria-current={matchesPage(pathname, href) ? "page" : undefined}
            onClick={() => setMobileOpen(false)} className={navRowClass(matchesPage(pathname, href))}>
            {label}
            {href === "/itsm/tickets" && pendingApprovalCount > 0 && <span className="text-amber-300">{pendingApprovalCount}</span>}
          </Link>)}
        </div>)}
      </nav>

      {/* Pinned Compact Footer: Admin Entry + Auth Switcher + Segmented Theme */}
      {iconsOnly ? (
        <div className="mt-auto shrink-0 border-t border-slate-800/80 p-2.5">
          {!admin && canAdmin && (
            <Link
              href="/admin/iam/users"
              onClick={() => setMobileOpen(false)}
              title="系统管理后台（IAM / 身份源 / LDAP / OA）"
              aria-label="系统管理后台"
              className="flex h-9 w-full items-center justify-center rounded-lg border border-sky-500/40 bg-sky-500/15 text-sky-300 transition hover:border-sky-400/60 hover:bg-sky-500/25"
            >
              <Settings size={16} aria-hidden="true" />
            </Link>
          )}
        </div>
      ) : (
        <div className="shrink-0 space-y-2 border-t border-slate-800/80 bg-[#0b1120] p-2.5">
          {passwordOpen && <ChangePasswordModal onClose={() => setPasswordOpen(false)} onSaved={() => {
            setPasswordOpen(false);
            requirePasswordLogin();
          }} />}
          {!admin && canAdmin && (
            <Link
              href="/admin/iam/users"
              onClick={() => setMobileOpen(false)}
              className="flex items-center justify-between gap-2 rounded-lg border border-sky-500/40 bg-sky-500/15 px-3 py-2 text-xs font-semibold text-sky-300 transition hover:border-sky-500/50 hover:bg-sky-500/20"
            >
              <span className="flex items-center gap-2">
                <Settings size={15} className="shrink-0 text-sky-300" aria-hidden="true" />
                <span>
                  <span className="block leading-tight">系统管理后台</span>
                  <span className="block text-[10px] font-normal text-slate-400">IAM · LDAP / OA 身份源</span>
                </span>
              </span>
              <ChevronRight className="h-3.5 w-3.5 shrink-0 text-sky-300" aria-hidden="true" />
            </Link>
          )}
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

                  <button type="button" className="shrink-0 text-sky-300 hover:underline" onClick={logout}>
                    退出
                  </button>
                </div>
              )}
              <div className="mt-1.5 flex flex-wrap gap-x-3 gap-y-1 text-[11px] text-sky-300">
                {!demoAuthEnabled && <button type="button" className="hover:underline" onClick={() => setPasswordOpen(true)}>修改密码</button>}
                <button type="button" className="hover:underline" onClick={() => { setMobileOpen(false); setTokensOpen(true); }}>我的 API Token</button>
              </div>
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
      )}
    </div>
  );

  return (
    <div className="flex min-h-screen bg-[#090d16] text-slate-100">
      {tokensOpen && <MyTokensModal onClose={() => setTokensOpen(false)} />}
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
            <Link href="/itsm/freeze" className="underline hover:text-white">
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
            {!admin && canAdmin && (
              <Link
                href="/admin/iam/sources"
                className="inline-flex items-center gap-1.5 rounded-full border border-sky-500/35 bg-sky-500/10 px-2.5 py-1 text-[11px] font-medium text-sky-300 transition hover:border-sky-400/60 hover:bg-sky-500/20 hover:text-white"
                title="进入系统管理后台配置 LDAP / OA / OIDC 身份源"
              >
                <Settings className="h-3 w-3" aria-hidden="true" />
                <span>系统管理 · 身份源</span>
              </Link>
            )}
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
        canAdmin={canAdmin}
        onClose={() => setCmdOpen(false)}
        onOpenCreateApp={canCreateApp ? () => setShowCreateModal(true) : undefined}
      />
    </div>
  );
}
