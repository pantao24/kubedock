"use client";

import React, { createContext, useCallback, useContext, useEffect, useState } from "react";
import { API_BASE, ApprovalItem, FreezeWindowState, RuntimeStatus, TeamMember } from "@/lib/types";
import { apiFetch } from "@/lib/api";

interface GovernanceContextValue {
  members: TeamMember[];
  currentUser: TeamMember | null;
  demoAuthEnabled: boolean;
  setCurrentUsername: (username: string) => void;
  logout: () => void;
  freeze: FreezeWindowState | null;
  runtimeStatus: RuntimeStatus | null;
  pendingApprovalCount: number;
  refreshGovernance: () => Promise<void>;
  actorHeaders: () => Record<string, string>;
}

const GovernanceContext = createContext<GovernanceContextValue | null>(null);
const USER_STORAGE_KEY = "kubedock-demo-user";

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
  const [members, setMembers] = useState<TeamMember[]>([]);
  const [user, setUser] = useState<TeamMember | null>(null);
  const [demo, setDemo] = useState<boolean | null>(null);
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState("");
  const [freeze, setFreeze] = useState<FreezeWindowState | null>(null);
  const [runtimeStatus, setRuntimeStatus] = useState<RuntimeStatus | null>(null);
  const [pendingApprovalCount, setPendingApprovalCount] = useState(0);

  const login = useCallback(async (username: string, password?: string) => {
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
      setUser(confirmed.user);
    } catch (err) {
      setUser(null);
      setError(err instanceof Error ? err.message : "登录失败，请重试。");
    } finally {
      setBusy(false);
    }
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

  const refreshGovernance = useCallback(async () => {
    try {
      const [mRes, fRes, aRes, sRes] = await Promise.all(
        ["members", "governance/freeze", "approvals", "system/status"].map(async (path) => {
          const response = await apiFetch(`${API_BASE}/${path}`);
          if (!response.ok) throw new Error();
          return response.json();
        })
      );
      setMembers(mRes.members || []);
      setFreeze(fRes);
      setRuntimeStatus(sRes);
      setPendingApprovalCount((aRes.approvals || []).filter((a: ApprovalItem) => a.status === "pending").length);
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

  if (busy) return <main className="p-10 text-center text-slate-300">正在验证登录状态…</main>;
  if (!user) return (
    <main className="grid min-h-screen place-items-center bg-slate-950 p-6">
      <form className="w-full max-w-sm space-y-5 rounded-2xl border border-slate-800 bg-slate-900 p-7 text-slate-100"
        onSubmit={(event) => {
          event.preventDefault();
          const form = new FormData(event.currentTarget);
          void login(String(form.get("username")).trim(), String(form.get("password") || ""));
        }}>
        <h1 className="text-xl font-semibold">KubeDock · {demo ? "演示身份登录" : "登录"}</h1>
        {error && <p role="alert" className="text-sm text-rose-300">{error}</p>}
        {demo === null ? <button type="button" onClick={() => location.reload()}>重新连接</button> : <>
          <label className="block text-sm">用户名
            <input className="mt-2 w-full rounded-lg border border-slate-700 bg-slate-950 p-3" name="username" autoComplete="username" required />
          </label>
          {!demo && <label className="block text-sm">密码
            <input className="mt-2 w-full rounded-lg border border-slate-700 bg-slate-950 p-3" type="password" name="password" autoComplete="current-password" required />
          </label>}
          <button type="submit" className="w-full rounded-lg bg-sky-500 p-3 text-sm font-semibold text-slate-950">登录</button>
        </>}
      </form>
    </main>
  );

  return (
    <GovernanceContext.Provider key={user.id} value={{
      members, currentUser: user, demoAuthEnabled: !!demo,
      setCurrentUsername: (name) => { if (demo) void login(name); },
      logout, freeze, runtimeStatus, pendingApprovalCount, refreshGovernance, actorHeaders,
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
