"use client";

import React, { createContext, useCallback, useContext, useEffect, useState } from "react";
import { API_BASE, ApprovalItem, ChangeRequest, FreezeWindowState, RuntimeStatus, RoleDefinition, TeamMember } from "@/lib/types";
import { apiFetch, rbacRequest } from "@/lib/api";

interface GovernanceContextValue {
  members: TeamMember[];
  roles: RoleDefinition[];
  refreshRoles: () => Promise<void>;
  hasPermission: (code: string) => boolean;
  currentUser: TeamMember | null;
  demoAuthEnabled: boolean;
  setCurrentUsername: (username: string) => void;
  logout: () => void;
  requirePasswordLogin: () => void;
  freeze: FreezeWindowState | null;
  runtimeStatus: RuntimeStatus | null;
  pendingApprovalCount: number;
  refreshGovernance: () => Promise<void>;
  actorHeaders: () => Record<string, string>;
}

const GovernanceContext = createContext<GovernanceContextValue | null>(null);
const USER_STORAGE_KEY = "kubedock-demo-user";

type AuthProviders = {
  local_enabled: boolean;
  demo_auth_enabled: boolean;
  ldap_enabled: boolean;
  oidc_providers: { id: string | number; name: string; authorize_url: string }[];
};
type AuthResponse = { user?: TeamMember; demo_auth_enabled: boolean; error?: string };

async function requestSession(path: "me" | "login", username?: string, password?: string) {
  const response = await fetch(`${API_BASE}/auth/${path}`, {
    credentials: "include",
    cache: "no-store",
    ...(path === "login" && {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ username, password }),
    }),
  });
  const data: AuthResponse = await response.json();
  if (typeof data.demo_auth_enabled !== "boolean") throw new Error("无法确认登录模式，请检查后端配置。");
  return data;
}

export function GovernanceProvider({ children }: { children: React.ReactNode }) {
  const [providers, setProviders] = useState<AuthProviders>();
  const [roles, setRoles] = useState<RoleDefinition[]>([]);
  const [members, setMembers] = useState<TeamMember[]>([]);
  const [user, setUser] = useState<TeamMember | null>(null);
  const [demo, setDemo] = useState<boolean | null>(null);
  const [busy, setBusy] = useState(true);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [freeze, setFreeze] = useState<FreezeWindowState | null>(null);
  const [runtimeStatus, setRuntimeStatus] = useState<RuntimeStatus | null>(null);
  const [pendingApprovalCount, setPendingApprovalCount] = useState(0);

  const login = useCallback(async (username: string, password?: string) => {
    setNotice("");
    setBusy(true);
    setError("");
    try {
      const session = await requestSession("login", username, password);
      setDemo(session.demo_auth_enabled);
      if (!session.user) throw new Error(session.error || "登录失败");
      const confirmed = await requestSession("me");
      if (confirmed.user?.id !== session.user.id) {
        throw new Error("会话 Cookie 未生效，请检查 HTTPS、域名和浏览器设置。");
      }
      if (session.demo_auth_enabled) {
        try { localStorage.setItem(USER_STORAGE_KEY, session.user.username); } catch { /* Cookies still work. */ }
      }
      setMembers([]);
      setUser(confirmed.user);
    } catch (err) {
      setUser(null);
      setError(err instanceof Error ? err.message : "登录失败，请重试。");
    } finally {
      setBusy(false);
    }
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    fetch(`${API_BASE}/auth/providers`, { cache: "no-store", signal: controller.signal })
      .then(response => response.ok ? response.json() : undefined)
      .then(data => { if (data && !controller.signal.aborted) setProviders(data); })
      .catch(() => { /* Session discovery remains available on older servers. */ });
    return () => controller.abort();
  }, []);

  useEffect(() => {
    let active = true;
    const expired = () => {
      setUser(null);
      setError("会话已失效，请重新登录。");
    };
    window.addEventListener("kubedock:unauthorized", expired);
    requestSession("me").then((session) => {
      if (!active) return;
      setDemo(session.demo_auth_enabled);
      if (session.demo_auth_enabled && !session.user) {
        let username = "zhangwei";
        try { username = localStorage.getItem(USER_STORAGE_KEY) || username; } catch { /* Local demo default. */ }
        return login(username);
      }
      setUser(session.user ?? null);
      setBusy(false);
    }).catch(() => {
      if (active) {
        setError("无法连接身份服务，请检查 API 配置后重试。");
        setBusy(false);
      }
    });
    return () => {
      active = false;
      window.removeEventListener("kubedock:unauthorized", expired);
    };
  }, [login]);

  const logout = async () => {
    try {
      const response = await apiFetch(`${API_BASE}/auth/logout`, { method: "POST" });
      if (!response.ok) throw new Error();
      setError("");
      setUser(null);
    } catch {
      setError("退出失败，请检查网络后重试。");
    }
  };

  const refreshRoles = useCallback(async () => {
    const data = await rbacRequest<{ roles: RoleDefinition[] }>("roles");
    setRoles(data.roles);
  }, []);

  useEffect(() => {
    if (user) void refreshRoles().catch(() => setRoles([]));
    else setRoles([]);
  }, [user, refreshRoles]);

  const refreshGovernance = useCallback(async () => {
    try {
      const [mRes, fRes, aRes, sRes, cRes] = await Promise.all(
        ["members", "governance/freeze", "approvals", "system/status", "change-requests?status=pending"].map(
          async (path) => {
            const response = await apiFetch(`${API_BASE}/${path}`);
            if (!response.ok) throw new Error();
            return response.json();
          },
        ),
      );
      setMembers(mRes.members || []);
      setFreeze(fRes);
      setRuntimeStatus(sRes);
      setPendingApprovalCount(
        (aRes.approvals || []).filter((a: ApprovalItem) => a.status === "pending").length +
          (cRes.change_requests || []).filter((c: ChangeRequest) => Date.parse(c.expires_at) > Date.now())
            .length,
      );
    } catch {
      setFreeze(null);
      setRuntimeStatus(null);
    }
  }, []);

  useEffect(() => {
    if (user) void refreshGovernance();
    else {
      setMembers([]);
      setFreeze(null);
      setRuntimeStatus(null);
      setPendingApprovalCount(0);
    }
  }, [user, refreshGovernance]);

  const actorHeaders = useCallback((): Record<string, string> =>
    demo && user ? { "X-KubeDock-User": user.username } : {}, [demo, user]);

  if (busy) return <main className="grid min-h-screen place-items-center bg-[#090d16] p-10 text-xs text-slate-400">正在验证登录状态…</main>;
  if (!user) return (
    <main className="grid min-h-screen place-items-center bg-[#090d16] p-6">
      <form className="w-full max-w-sm space-y-5 rounded-2xl border border-slate-800 bg-[#0f1629] p-7 text-slate-100 shadow-xl"
        onSubmit={(event) => {
          event.preventDefault();
          const form = new FormData(event.currentTarget);
          void login(String(form.get("username")).trim(), String(form.get("password") || ""));
        }}>
        <div className="flex items-center gap-2.5">
          <div className="flex h-7 w-7 items-center justify-center rounded-md bg-sky-500 font-mono text-xs font-bold text-white">K</div>
          <div>
            <h1 className="text-base font-semibold tracking-tight text-white">KubeDock · {demo ? "演示身份登录" : "平台登录"}</h1>
            <p className="text-[11px] text-slate-400">Kubernetes 原生一站式 CI/CD 与集群运维平台</p>
          </div>
        </div>
        {notice && <p role="status" className="text-xs text-emerald-300">{notice}</p>}
        {error && <p role="alert" className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">{error}</p>}
        {demo === null ? <button type="button" className="w-full rounded-lg border border-slate-700 py-2 text-xs text-slate-200 hover:bg-slate-800" onClick={() => location.reload()}>重新连接</button> : <>
          {(demo || !providers || providers.local_enabled || providers.ldap_enabled) && <>
          {providers?.ldap_enabled && !demo && <p className="text-xs text-slate-400">支持本地账号或公司 LDAP/AD 域账号</p>}
          <label className="block text-xs font-medium text-slate-300">用户名
            <input className="mt-1.5 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white" name="username" autoComplete="username" required />
          </label>
          {!demo && <label className="block text-xs font-medium text-slate-300">密码
            <input className="mt-1.5 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white" type="password" name="password" autoComplete="current-password" required />
          </label>}
          <button type="submit" className="w-full rounded-lg bg-sky-500 py-2.5 text-xs font-semibold text-white hover:bg-sky-400">登录控制台</button>
          </>}
          {!!providers?.oidc_providers?.length && <section aria-label="企业单点登录（SSO）" className="space-y-2 border-t border-slate-800 pt-4">
            <h2 className="text-xs font-semibold text-slate-300">企业单点登录（SSO）</h2>
            {providers.oidc_providers.map(provider => <a key={provider.id} href={provider.authorize_url}
              className="block rounded-lg border border-slate-700 px-3 py-2.5 text-center text-sm font-medium text-sky-300 hover:bg-slate-800">
              {provider.name}
            </a>)}
          </section>}
        </>}
      </form>
    </main>
  );

  const currentUser = members.find((member) => member.id === user.id) ?? user;
  const currentRole = roles.find((role) => role.code === currentUser.role);
  const hasPermission = (code: string) =>
    currentRole?.rules[code] === "allow";

  return (
    <GovernanceContext.Provider key={user.id} value={{
      members, roles, refreshRoles, hasPermission, currentUser, demoAuthEnabled: !!demo,
      setCurrentUsername: (name) => { if (demo) void login(name); },
      logout,
      requirePasswordLogin: () => {
        setNotice("密码已修改，请重新登录。");
        setError("");
        setUser(null);
      },
      freeze, runtimeStatus, pendingApprovalCount, refreshGovernance, actorHeaders,
    }}>
      {error && <p className="bg-rose-500/10 p-3 text-sm text-rose-300" role="alert">{error}</p>}
      {children}
    </GovernanceContext.Provider>
  );
}

export function useGovernance() {
  const context = useContext(GovernanceContext);
  if (!context) throw new Error("GovernanceProvider is missing");
  return context;
}
