"use client";

import React, { createContext, useCallback, useContext, useEffect, useState } from "react";
import { API_BASE, ApprovalItem, FreezeWindowState, RuntimeStatus, TeamMember } from "@/lib/types";

interface GovernanceContextValue {
  members: TeamMember[];
  currentUser: TeamMember | null;
  setCurrentUsername: (username: string) => void;
  freeze: FreezeWindowState | null;
  runtimeStatus: RuntimeStatus | null;
  pendingApprovalCount: number;
  refreshGovernance: () => Promise<void>;
  actorHeaders: () => Record<string, string>;
}

const GovernanceContext = createContext<GovernanceContextValue>({
  members: [],
  currentUser: null,
  setCurrentUsername: () => {},
  freeze: null,
  runtimeStatus: null,
  pendingApprovalCount: 0,
  refreshGovernance: async () => {},
  actorHeaders: () => ({}),
});

const USER_STORAGE_KEY = "kubedock-demo-user";

export function GovernanceProvider({ children }: { children: React.ReactNode }) {
  const [members, setMembers] = useState<TeamMember[]>([]);
  const [selectedUsername, setSelectedUsername] = useState<string>("zhangwei");
  const [freeze, setFreeze] = useState<FreezeWindowState | null>(null);
  const [runtimeStatus, setRuntimeStatus] = useState<RuntimeStatus | null>(null);
  const [pendingApprovalCount, setPendingApprovalCount] = useState<number>(0);

  useEffect(() => {
    try {
      const saved = window.localStorage.getItem(USER_STORAGE_KEY);
      if (saved) setSelectedUsername(saved);
    } catch {
      // ignore
    }
  }, []);

  const refreshGovernance = useCallback(async () => {
    try {
      const [mRes, fRes, aRes, sRes] = await Promise.all([
        fetch(`${API_BASE}/members`).then((r) => r.json()),
        fetch(`${API_BASE}/governance/freeze`).then((r) => r.json()),
        fetch(`${API_BASE}/approvals`).then((r) => r.json()),
        fetch(`${API_BASE}/system/status`).then((r) => r.json()).catch(() => null),
      ]);
      const list: TeamMember[] = mRes.members || [];
      setMembers(list);
      if (fRes && typeof fRes.enabled === "boolean") {
        setFreeze(fRes);
      }
      if (sRes) {
        setRuntimeStatus(sRes);
      }
      const approvals: ApprovalItem[] = aRes.approvals || [];
      setPendingApprovalCount(approvals.filter((a) => a.status === "pending").length);
    } catch {
      // ignore offline errors
    }
  }, []);

  useEffect(() => {
    refreshGovernance();
  }, [refreshGovernance]);

  const setCurrentUsername = (username: string) => {
    setSelectedUsername(username);
    try {
      window.localStorage.setItem(USER_STORAGE_KEY, username);
    } catch {
      // ignore
    }
  };

  const currentUser =
    members.find((m) => m.username === selectedUsername) || members[0] || null;

  const actorHeaders = useCallback((): Record<string, string> => {
    const uname = currentUser?.username || selectedUsername || "zhangwei";
    return { "X-KubeDock-User": uname };
  }, [currentUser?.username, selectedUsername]);

  return (
    <GovernanceContext.Provider
      value={{
        members,
        currentUser,
        setCurrentUsername,
        freeze,
        runtimeStatus,
        pendingApprovalCount,
        refreshGovernance,
        actorHeaders,
      }}
    >
      {children}
    </GovernanceContext.Provider>
  );
}

export function useGovernance() {
  return useContext(GovernanceContext);
}
