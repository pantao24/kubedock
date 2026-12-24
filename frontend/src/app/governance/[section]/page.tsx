"use client";
import { useConfirm } from "@/components/ui/ConfirmDialog";

import ApprovalPoliciesPanel from "@/components/ApprovalPoliciesPanel";
import RolesGovernancePanel from "@/components/RolesGovernancePanel";
import { apiFetch, rbacRequest } from "@/lib/api";

import StatusBadge from "@/components/ui/StatusBadge";
import { STATUS_BADGE } from "@/components/ui/statusBadgeMeta";
import LocalAccounts from "@/components/LocalAccounts";
import { useToast } from "@/components/ui/Toast";
import React, { useCallback, useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import {
  AlertCircle,
  AlertTriangle,
  ArrowRightLeft,
  Building2,
  CheckCircle2,
  Edit3,
  FileSearch,
  FolderKanban,
  GitFork,
  GitMerge,
  ClipboardCheck,
  KeyRound,
  Lightbulb,
  Lock,
  Plus,
  ShieldAlert,
  Trash2,
  Unlock,
  UserCheck,
  UserMinus,
  Users,
} from "lucide-react";
import {
  API_BASE,
  AppSummary,
  AuditLog,
  OrphanServiceItem,
  Project,
  getRoleMeta,
  Role,
  Team,
  TeamMember,
} from "@/lib/types";
import { useGovernance } from "@/components/UserContext";

const TABS = [
  { id: "teams", label: "部门与团队", icon: Building2 },
  { id: "projects", label: "项目与业务线", icon: FolderKanban },
  { id: "members", label: "成员与交接 (RBAC)", icon: Users },
  { id: "approval-policies", label: "审批策略", icon: ClipboardCheck },
  { id: "roles", label: "角色与权限", icon: KeyRound },
  { id: "audit", label: "孤儿巡检与封网审计", icon: FileSearch },
];

export default function GovernanceSectionPage() {
  const confirm = useConfirm();
  const params = useParams<{ section: string }>();
  const section = params?.section || "teams";
  const { currentUser, roles, hasPermission, refreshRoles, freeze, actorHeaders, refreshGovernance } = useGovernance();
  const assignRoles = hasPermission("role:assign");
  const manageMembers = hasPermission("member:manage");
  const createMembers = manageMembers && assignRoles;
  // HandoverMemberApps additionally restricts app owners to their own applications.
  const handoverAny = currentUser?.role === "platform_admin";
  const canHandover = (handoverAny || currentUser?.role === "app_owner") &&
    (hasPermission("org_team:manage") || hasPermission("app:edit_meta"));
  const [changingRole, setChangingRole] = useState<number | null>(null);

  const [teams, setTeams] = useState<Team[]>([]);
  const [apps, setApps] = useState<AppSummary[]>([]);
  const [projects, setProjects] = useState<Project[]>([]);
  const [members, setMembers] = useState<TeamMember[]>([]);
  const [orphans, setOrphans] = useState<OrphanServiceItem[]>([]);
  const [auditFilters, setAuditFilters] = useState({ actor: "", action: "", status: "" });
  const [exporting, setExporting] = useState(false);
  const { toast: exportToast, notify: notifyExport } = useToast();

  async function exportAudit(format: "csv" | "json") {
    const query = new URLSearchParams({ format });
    for (const [key, value] of Object.entries(auditFilters)) {
      if (value) query.set(key, value);
    }
    setExporting(true);
    try {
      const response = await apiFetch(`${API_BASE}/audit-logs/export?${query}`);
      if (!response.ok) {
        const body = await response.json().catch(() => null);
        throw new Error(body?.error || `审计导出失败（HTTP ${response.status}）`);
      }
      const url = URL.createObjectURL(await response.blob());
      const link = document.createElement("a");
      link.href = url;
      link.download = `audit-logs.${format}`;
      link.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
      notifyExport(`已触发 ${format.toUpperCase()} 下载`);
    } catch (err) {
      notifyExport(err instanceof Error ? err.message : "审计导出失败", "error");
    } finally {
      setExporting(false);
    }
  }

  const [auditLogs, setAuditLogs] = useState<AuditLog[]>([]);
  const filteredAuditLogs = auditLogs.filter((log) =>
    (!auditFilters.actor || log.actor === auditFilters.actor) &&
    (!auditFilters.action || log.action === auditFilters.action) &&
    (!auditFilters.status || log.status === auditFilters.status)
  );
  const [showForm, setShowForm] = useState(false);
  const [showMergeForm, setShowMergeForm] = useState(false);
  const [showSplitForm, setShowSplitForm] = useState(false);
  const [showHandoverForm, setShowHandoverForm] = useState(false);
  const [feedback, setFeedback] = useState<{ type: "ok" | "err"; text: string } | null>(null);

  // Team create form
  const [tId, setTId] = useState("team-logistics");
  const [tDept, setTDept] = useState("供应链研发部");
  const [tName, setTName] = useState("履约物流组");
  const [tLead, setTLead] = useState("李敏");
  const [tDesc, setTDesc] = useState("负责仓储调度、运单履约与物流轨迹服务");

  // Team inline rename / move department state
  const [editingTeamId, setEditingTeamId] = useState<string | null>(null);
  const [editTeamName, setEditTeamName] = useState("");
  const [editTeamDept, setEditTeamDept] = useState("");
  const [editTeamLead, setEditTeamLead] = useState("");

  // Team merge form
  const [mergeSourceId, setMergeSourceId] = useState("");
  const [mergeTargetId, setMergeTargetId] = useState("");

  // Team split form (1 -> 2 lossless split)
  const [splitSourceId, setSplitSourceId] = useState("");
  const [splitRenameSource, setSplitRenameSource] = useState("");
  const [splitNewId, setSplitNewId] = useState("team-fulfillment");
  const [splitNewDept, setSplitNewDept] = useState("");
  const [splitNewName, setSplitNewName] = useState("履约库存组");
  const [splitNewLead, setSplitNewLead] = useState("");
  const [splitNewDesc, setSplitNewDesc] = useState("从原小组拆分出的专项业务小组");
  const [splitMoveApps, setSplitMoveApps] = useState<string[]>([]);
  const [splitMoveMembers, setSplitMoveMembers] = useState<number[]>([]);
  const [splitKeepCollab, setSplitKeepCollab] = useState(true);
  const [splitReassignDetached, setSplitReassignDetached] = useState(true);

  // Project form
  const [pCode, setPCode] = useState("supply-chain");
  const [pName, setPName] = useState("供应链履约");
  const [pDesc, setPDesc] = useState("仓储、库存与物流调度核心微服务集群");
  const [pLead, setPLead] = useState("李敏");

  // Member form
  const [mUsername, setMUsername] = useState("zhaolei");
  const [mName, setMName] = useState("赵磊");
  const [mEmail, setMEmail] = useState("zhaolei@acme.dev");
  const [mRole, setMRole] = useState<Role>("developer");
  const [mTeamId, setMTeamId] = useState("team-trade");
  const [mScope, setMScope] = useState("trade-center");

  // Batch Handover form
  const [handoverFrom, setHandoverFrom] = useState("");
  const [handoverTo, setHandoverTo] = useState("");

  // Orphan 1-click claim selection per app_code
  const [claimTargets, setClaimTargets] = useState<Record<string, string>>({});

  // Freeze reason
  const [freezeReason, setFreezeReason] = useState(
    "双11大促核心保障封网：禁止常规生产发布，仅放行紧急回滚"
  );

  const loadData = useCallback(async () => {
    try {
      const [tRes, appsRes, pRes, mRes, oRes, aRes] = await Promise.all([
        apiFetch(`${API_BASE}/teams`).then((r) => r.json()),
        apiFetch(`${API_BASE}/apps`).then((r) => r.json()),
        apiFetch(`${API_BASE}/projects`).then((r) => r.json()),
        apiFetch(`${API_BASE}/members`).then((r) => r.json()),
        apiFetch(`${API_BASE}/governance/orphans`).then((r) => r.json()),
        apiFetch(`${API_BASE}/audit-logs`).then((r) => r.json()),
      ]);
      const loadedTeams: Team[] = tRes.teams || [];
      const loadedApps: AppSummary[] = appsRes.apps || [];
      const loadedMembers: TeamMember[] = mRes.members || [];
      const loadedOrphans: OrphanServiceItem[] = oRes.orphans || [];
      setTeams(loadedTeams);
      setApps(loadedApps);
      setProjects(pRes.projects || []);
      setMembers(loadedMembers);
      setOrphans(loadedOrphans);
      setAuditLogs(aRes.logs || []);

      if (loadedTeams.length >= 2) {
        setMergeSourceId((prev) => prev || loadedTeams[loadedTeams.length - 1].id);
        setMergeTargetId((prev) => prev || loadedTeams[0].id);
      }
      if (loadedTeams.length > 0) {
        setSplitSourceId((prev) => prev || loadedTeams[0].id);
      }
      const actives = loadedMembers.filter((m) => (m.status || "active") === "active");
      if (actives.length > 0) {
        setHandoverTo((prev) => prev || actives[0].display_name);
        setClaimTargets((prev) => {
          const next = { ...prev };
          for (const o of loadedOrphans) {
            if (!next[o.app_code]) {
              next[o.app_code] = o.suggested_owners?.[0] || actives[0].display_name;
            }
          }
          return next;
        });
      }
    } catch {
      // ignore
    }
  }, []);

  useEffect(() => {
    if (section !== "roles" && section !== "approval-policies") void loadData();
    if (section === "members") {
      void refreshRoles().catch(() => setFeedback({type: "err", text: "无法加载角色列表，请刷新重试。"}));
    }
    setShowForm(false);
    setShowMergeForm(false);
    setShowSplitForm(false);
    setShowHandoverForm(false);
    setEditingTeamId(null);
    setFeedback(null);
  }, [section, loadData, refreshRoles]);

  const teamsByDepartment = useMemo(() => {
    const map = new Map<string, Team[]>();
    for (const t of teams) {
      const dept = t.department || "未分配部门";
      const list = map.get(dept) || [];
      list.push(t);
      map.set(dept, list);
    }
    return Array.from(map.entries());
  }, [teams]);

  const teamNameMap = useMemo(() => {
    const m: Record<string, string> = {};
    for (const t of teams) m[t.id] = t.name;
    return m;
  }, [teams]);

  const activeMembers = useMemo(
    () => members.filter((m) => (m.status || "active") === "active"),
    [members]
  );

  const splitSourceTeam = useMemo(
    () => teams.find((t) => t.id === splitSourceId) || teams[0],
    [teams, splitSourceId]
  );

  const splitSourceApps = useMemo(
    () => apps.filter((a) => a.primary_team_id === (splitSourceTeam?.id || "")),
    [apps, splitSourceTeam]
  );

  const splitSourceMembers = useMemo(
    () =>
      members.filter(
        (m) => m.team_id === (splitSourceTeam?.id || "") && (m.status || "active") !== "departed"
      ),
    [members, splitSourceTeam]
  );

  const detachedSplitApps = useMemo(() => {
    const movedMemberNames = new Set(
      splitSourceMembers
        .filter((m) => splitMoveMembers.includes(m.id))
        .map((m) => m.display_name)
    );
    return splitSourceApps.filter(
      (a) =>
        splitMoveApps.includes(a.code) &&
        a.primary_owner &&
        !movedMemberNames.has(a.primary_owner)
    );
  }, [splitSourceApps, splitSourceMembers, splitMoveApps, splitMoveMembers]);

  const openSplitForTeam = (team: Team) => {
    setSplitSourceId(team.id);
    setSplitRenameSource("");
    setSplitNewDept(team.department);
    setSplitNewId(`team-${team.id.replace(/^team-/, "")}-sub`);
    setSplitNewName(`${team.name} · 新拆分小组`);
    setSplitNewLead("");
    setSplitMoveApps([]);
    setSplitMoveMembers([]);
    setSplitKeepCollab(true);
    setSplitReassignDetached(true);
    setShowSplitForm(true);
    setShowMergeForm(false);
    setShowForm(false);
    setFeedback(null);
  };

  const handleSplitTeam = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!splitSourceTeam) return;
    setFeedback(null);
    const res = await apiFetch(`${API_BASE}/teams/split`, {
      method: "POST",
      headers: { "Content-Type": "application/json", ...actorHeaders() },
      body: JSON.stringify({
        source_team_id: splitSourceTeam.id,
        rename_source_name: splitRenameSource,
        new_team_id: splitNewId,
        new_department: splitNewDept || splitSourceTeam.department,
        new_team_name: splitNewName,
        new_team_lead: splitNewLead,
        new_team_description: splitNewDesc,
        move_app_codes: splitMoveApps,
        move_member_ids: splitMoveMembers,
        keep_source_as_collab: splitKeepCollab,
        reassign_detached_to_lead: splitReassignDetached,
      }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setFeedback({ type: "err", text: data.error || "小组拆分失败" });
    } else {
      setShowSplitForm(false);
      setSplitMoveApps([]);
      setSplitMoveMembers([]);
      setFeedback({
        type: "ok",
        text: `拆组完成！已从「${data.source_team?.name}」拆出新小组「${data.new_team?.name}」(${data.new_team?.id})：划拨 ${data.moved_apps} 个服务、${data.moved_members} 名成员${
          data.reassigned_apps > 0
            ? `，并自动为 ${data.reassigned_apps} 个服务衔接了新主/备负责人`
            : ""
        }。`,
      });
      await Promise.all([loadData(), refreshGovernance()]);
    }
  };

  // --- Team Actions ---
  const handleCreateTeam = async (e: React.FormEvent) => {
    e.preventDefault();
    setFeedback(null);
    const res = await apiFetch(`${API_BASE}/teams`, {
      method: "POST",
      headers: { "Content-Type": "application/json", ...actorHeaders() },
      body: JSON.stringify({
        id: tId,
        department: tDept,
        name: tName,
        lead: tLead,
        description: tDesc,
      }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setFeedback({ type: "err", text: data.error || "新建小组失败" });
    } else {
      setShowForm(false);
      setFeedback({
        type: "ok",
        text: `已在「${data.department}」下新建小组「${data.name}」（固定 ID：${data.id}）`,
      });
      await loadData();
    }
  };

  const handleSaveTeamEdit = async (teamId: string) => {
    setFeedback(null);
    const res = await apiFetch(`${API_BASE}/teams/${teamId}`, {
      method: "PUT",
      headers: { "Content-Type": "application/json", ...actorHeaders() },
      body: JSON.stringify({
        name: editTeamName,
        department: editTeamDept,
        lead: editTeamLead,
      }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setFeedback({ type: "err", text: data.error || "更名失败" });
    } else {
      setEditingTeamId(null);
      setFeedback({
        type: "ok",
        text: `已将小组 ${teamId} 更新为「${data.department} / ${data.name}」—— 名下所有服务自动无损同步，无需人工逐个修改！`,
      });
      await loadData();
    }
  };

  const handleMergeTeams = async (e: React.FormEvent) => {
    e.preventDefault();
    setFeedback(null);
    const res = await apiFetch(`${API_BASE}/teams/merge`, {
      method: "POST",
      headers: { "Content-Type": "application/json", ...actorHeaders() },
      body: JSON.stringify({
        source_team_id: mergeSourceId,
        target_team_id: mergeTargetId,
      }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setFeedback({ type: "err", text: data.error || "小组合并失败" });
    } else {
      setShowMergeForm(false);
      setMergeSourceId("");
      setFeedback({
        type: "ok",
        text: `小组合并完成！已无损迁移 ${data.migrated_apps} 个服务归属与 ${data.migrated_members} 名成员，原小组已平滑归档。`,
      });
      await Promise.all([loadData(), refreshGovernance()]);
    }
  };

  // --- Project Action ---
  const handleCreateProject = async (e: React.FormEvent) => {
    e.preventDefault();
    setFeedback(null);
    const res = await apiFetch(`${API_BASE}/projects`, {
      method: "POST",
      headers: { "Content-Type": "application/json", ...actorHeaders() },
      body: JSON.stringify({
        code: pCode,
        name: pName,
        description: pDesc,
        lead: pLead,
        namespaces: ["dev", "prod"],
      }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setFeedback({ type: "err", text: data.error || "创建失败" });
    } else {
      setShowForm(false);
      setFeedback({ type: "ok", text: `已成功新建业务线项目「${data.name}」` });
      await loadData();
    }
  };

  // --- Member & Handover Actions ---
  const handleAddMember = async (e: React.FormEvent) => {
    e.preventDefault();
    setFeedback(null);
    const res = await apiFetch(`${API_BASE}/members`, {
      method: "POST",
      headers: { "Content-Type": "application/json", ...actorHeaders() },
      body: JSON.stringify({
        username: mUsername,
        display_name: mName,
        email: mEmail,
        team_id: mTeamId,
        role: mRole,
        project_scope: mScope,
        owned_apps: [],
      }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setFeedback({ type: "err", text: data.error || "添加成员失败" });
    } else {
      setShowForm(false);
      setFeedback({ type: "ok", text: `已授予「${data.display_name}」角色权限并加入小组` });
      await Promise.all([loadData(), refreshGovernance()]);
    }
  };

  const changeMemberRole = async (member: TeamMember, roleCode: string) => {
    if (!assignRoles || changingRole !== null || member.role === roleCode) return;
    setChangingRole(member.id);
    setFeedback(null);
    try {
      const updated = await rbacRequest<TeamMember>(`members/${member.id}/role`, "PUT", { role_code: roleCode });
      setMembers((prev) => prev.map((item) => item.id === updated.id ? updated : item));
      setFeedback({ type: "ok", text: `已将「${updated.display_name}」的角色改为「${getRoleMeta(updated.role, roles).label}」。` });
      await refreshGovernance();
    } catch (err) {
      setFeedback({ type: "err", text: err instanceof Error ? err.message : "角色变更失败，请重试。" });
    } finally {
      setChangingRole(null);
    }
  };

  const handleSetMemberStatus = async (m: TeamMember, nextStatus: string) => {
    setFeedback(null);
    const res = await apiFetch(`${API_BASE}/members/${m.id}/status`, {
      method: "PUT",
      headers: { "Content-Type": "application/json", ...actorHeaders() },
      body: JSON.stringify({ status: nextStatus }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setFeedback({ type: "err", text: data.error || "变更状态失败" });
    } else {
      const label = STATUS_BADGE[nextStatus]?.label || nextStatus;
      setFeedback({
        type: "ok",
        text:
          nextStatus === "active"
            ? `已将「${m.display_name}」恢复为在职状态。`
            : `已将「${m.display_name}」标记为【${label}】！系统已自动巡检其名下主责服务并触发待认领告警（生产发布将被安全护栏拦截，直到完成交接）。`,
      });
      await Promise.all([loadData(), refreshGovernance()]);
    }
  };

  const handleHandover = async (e: React.FormEvent) => {
    e.preventDefault();
    setFeedback(null);
    const res = await apiFetch(`${API_BASE}/members/handover`, {
      method: "POST",
      headers: { "Content-Type": "application/json", ...actorHeaders() },
      body: JSON.stringify({
        from_member: handoverFrom,
        to_member: handoverTo,
      }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setFeedback({ type: "err", text: data.error || "交接失败" });
    } else {
      setShowHandoverForm(false);
      setFeedback({
        type: "ok",
        text: `一键交接完成！已将「${handoverFrom}」名下 ${data.transferred_apps} 个服务的负责权与生产审批权全部移交给「${handoverTo}」。`,
      });
      await Promise.all([loadData(), refreshGovernance()]);
    }
  };

  const handleDeleteMember = async (id: number, target: string) => {
    if (!await confirm({ title: "移除成员", target, warning: "此操作将撤销该成员的平台访问权限。" })) return;
    setFeedback(null);
    const res = await apiFetch(`${API_BASE}/members/${id}`, {
      method: "DELETE",
      headers: actorHeaders(),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      setFeedback({ type: "err", text: data.error || "移除成员被拦截" });
    } else {
      await Promise.all([loadData(), refreshGovernance()]);
    }
  };

  // --- Orphan Claim & Freeze ---
  const handleClaimOrphan = async (item: OrphanServiceItem) => {
    const newOwner = claimTargets[item.app_code];
    if (!newOwner) return;
    setFeedback(null);
    const res = await apiFetch(`${API_BASE}/apps/${item.app_code}/ownership`, {
      method: "PUT",
      headers: { "Content-Type": "application/json", ...actorHeaders() },
      body: JSON.stringify({
        primary_team_id: item.primary_team_id,
        primary_owner: newOwner,
        backup_owner: item.backup_owner === newOwner ? "" : item.backup_owner,
      }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setFeedback({ type: "err", text: data.error || "认领失败" });
    } else {
      setFeedback({
        type: "ok",
        text: `已将孤儿服务「${item.app_name} (${item.app_code})」主负责人变更为「${newOwner}」。${freeze?.enabled ? "全局封网仍生效，常规生产审批和发布暂停。" : "请按当前审批策略发布。"}`,
      });
      await loadData();
    }
  };

  const handleToggleFreeze = async (enable: boolean) => {
    setFeedback(null);
    const res = await apiFetch(`${API_BASE}/governance/freeze`, {
      method: "PUT",
      headers: { "Content-Type": "application/json", ...actorHeaders() },
      body: JSON.stringify({
        enabled: enable,
        reason: enable ? freezeReason : "封网窗口已解除，恢复正常生产审批发布",
      }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      setFeedback({ type: "err", text: data.error || "操作被拒绝" });
    } else {
      setFeedback({
        type: "ok",
        text: enable
          ? "已开启全局生产封网！所有常规生产发布审批将被自动拦截（紧急回滚仍放行）。"
          : "已解除全局生产封网，恢复常态化生产审批流程。",
      });
      await Promise.all([loadData(), refreshGovernance()]);
    }
  };

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-white">
            组织与发布治理中心
          </h1>
          <p className="mt-1 text-xs text-slate-400">
            管理团队、项目与成员权限，跟踪服务归属和发布审计记录。
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {section === "teams" && (
            <>
              <button
                onClick={() => {
                  if (showSplitForm) {
                    setShowSplitForm(false);
                  } else if (teams.length > 0) {
                    openSplitForTeam(teams[0]);
                  }
                }}
                className="inline-flex items-center gap-1.5 rounded-xl border border-emerald-500/40 bg-emerald-500/15 px-3.5 py-2 text-xs font-semibold text-emerald-300 hover:bg-emerald-500/25"
              >
                <GitFork className="h-4 w-4" />
                拆分小组
              </button>
              <button
                onClick={() => {
                  setShowMergeForm((v) => !v);
                  setShowSplitForm(false);
                  setShowForm(false);
                }}
                className="inline-flex items-center gap-1.5 rounded-xl border border-indigo-500/40 bg-indigo-500/15 px-3.5 py-2 text-xs font-semibold text-indigo-300 hover:bg-indigo-500/25"
              >
                <GitMerge className="h-4 w-4" />
                合并小组
              </button>
              <button
                onClick={() => {
                  setShowForm((v) => !v);
                  setShowMergeForm(false);
                  setShowSplitForm(false);
                }}
                className="inline-flex items-center gap-1.5 rounded-xl bg-sky-500 px-4 py-2 text-xs font-semibold text-white hover:bg-sky-400"
              >
                <Plus className="h-4 w-4" />
                新建小组
              </button>
            </>
          )}
          {section === "projects" && (
            <button
              onClick={() => setShowForm((v) => !v)}
              className="inline-flex items-center gap-1.5 rounded-xl bg-sky-500 px-4 py-2 text-xs font-semibold text-white hover:bg-sky-400"
            >
              <Plus className="h-4 w-4" />
              新建业务线项目
            </button>
          )}
          {section === "members" && (
            <>
              {canHandover && <button
                onClick={() => {
                  if (!handoverAny) setHandoverFrom(currentUser?.display_name ?? "");
                  setShowHandoverForm((v) => !v);
                  setShowForm(false);
                }}
                className="inline-flex items-center gap-1.5 rounded-xl border border-amber-500/40 bg-amber-500/15 px-3.5 py-2 text-xs font-semibold text-amber-300 hover:bg-amber-500/25"
              >
                <ArrowRightLeft className="h-4 w-4" />
                离职 / 转组一键交接
              </button>}
              {createMembers && <button disabled={!roles.length}
                onClick={() => {
                  setShowForm((v) => !v);
                  setShowHandoverForm(false);
                }}
                className="inline-flex items-center gap-1.5 rounded-xl bg-sky-500 px-4 py-2 text-xs font-semibold text-white hover:bg-sky-400"
              >
                <Plus className="h-4 w-4" />
                新增成员
              </button>}
            </>
          )}
        </div>
      </div>

      {/* Tabs */}
      <div className="flex gap-1.5 overflow-x-auto border-b border-slate-800 pb-3">
        {TABS.map((t) => {
          const Icon = t.icon;
          const active = section === t.id;
          return (
            <Link
              key={t.id}
              href={`/governance/${t.id}`}
              className={`inline-flex shrink-0 items-center gap-1.5 rounded-lg px-3.5 py-2 text-xs font-medium transition ${
                active
                  ? "bg-sky-500/15 text-sky-300 ring-1 ring-sky-500/30"
                  : "text-slate-400 hover:bg-slate-800/60 hover:text-white"
              }`}
            >
              <Icon className="h-3.5 w-3.5" />
              {t.label}
              {t.id === "audit" && orphans.length > 0 && (
                <span className="rounded-full bg-rose-500 px-1.5 py-0.5 font-mono text-[10px] font-bold text-white">
                  {orphans.length}
                </span>
              )}
            </Link>
          );
        })}
      </div>

      {feedback && (
        <div role={feedback.type === "ok" ? "status" : "alert"}
          className={`flex items-center gap-2 rounded-xl border px-4 py-3 text-xs ${
            feedback.type === "ok"
              ? "border-emerald-500/40 bg-emerald-500/10 text-emerald-300"
              : "border-rose-500/40 bg-rose-500/10 text-rose-200"
          }`}
        >
          {feedback.type === "ok" ? (
            <CheckCircle2 className="h-4 w-4 shrink-0" />
          ) : (
            <AlertCircle className="h-4 w-4 shrink-0" />
          )}
          {feedback.text}
        </div>
      )}

      {/* ==================== TAB 1: TEAMS (部门与团队) ==================== */}
      {section === "teams" && (
        <div className="space-y-5">
          {/* Explainer Banner */}
          <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-sky-500/30 bg-sky-500/10 px-4 py-3 text-xs text-sky-200">
            <div className="flex items-start gap-2">
              <Lightbulb className="mt-0.5 h-4 w-4 shrink-0 text-sky-400" aria-hidden="true" />
              <div>
                <strong>为什么改组名、调部门、合并小组不会丢服务？</strong>
                每个服务底层绑定的是<strong>不变的团队 ID</strong>（如 <code className="font-mono text-sky-300">team-trade</code>），更名或调部门自动全局联动；使用「合并小组」可将源小组名下所有主责/协责服务及成员一键无损迁移。
              </div>
            </div>
            {orphans.length > 0 && (
              <Link
                href="/governance/audit"
                className="inline-flex shrink-0 items-center gap-1.5 rounded-lg bg-rose-500/20 px-3 py-1.5 font-semibold text-rose-300 ring-1 ring-rose-500/40 hover:bg-rose-500/30"
              >
                <AlertTriangle className="h-3.5 w-3.5" />
                {orphans.length} 个孤儿服务待认领 →
              </Link>
            )}
          </div>

          {/* Create Team Form */}
          {showForm && (
            <form
              onSubmit={handleCreateTeam}
              className="grid gap-4 rounded-2xl border border-sky-500/40 bg-[#0f1629] p-5 sm:grid-cols-2"
            >
              <div>
                <label className="mb-1 block text-xs text-slate-300">所属部门</label>
                <input
                  value={tDept}
                  onChange={(e) => setTDept(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                  placeholder="例如：电商研发部"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">小组名称（后续随时可无损更名）</label>
                <input
                  value={tName}
                  onChange={(e) => setTName(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                  placeholder="例如：履约物流组"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">不变团队 ID（英文标识）</label>
                <input
                  value={tId}
                  onChange={(e) => setTId(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-sky-300"
                  placeholder="team-logistics"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">组长 / Tech Lead</label>
                <input
                  value={tLead}
                  onChange={(e) => setTLead(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                />
              </div>
              <div className="sm:col-span-2">
                <label className="mb-1 block text-xs text-slate-300">职责描述</label>
                <input
                  value={tDesc}
                  onChange={(e) => setTDesc(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                />
              </div>
              <div className="flex justify-end gap-2 sm:col-span-2">
                <button
                  type="button"
                  onClick={() => setShowForm(false)}
                  className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300"
                >
                  取消
                </button>
                <button
                  type="submit"
                  className="rounded-lg bg-emerald-500 px-4 py-1.5 text-xs font-semibold text-slate-950"
                >
                  确认新建小组
                </button>
              </div>
            </form>
          )}

          {/* Merge Teams Form */}
          {showMergeForm && (
            <form
              onSubmit={handleMergeTeams}
              className="space-y-4 rounded-2xl border border-indigo-500/40 bg-[#0f1629] p-5"
            >
              <div>
                <h3 className="flex items-center gap-2 text-sm font-semibold text-white">
                  <GitMerge className="h-4 w-4 text-indigo-400" />
                  组织架构调整：一键无损合并小组
                </h3>
                <p className="mt-1 text-xs text-slate-400">
                  源小组名下的全部「主责服务」「协责服务」与「全部成员」会自动合并到目标小组并去重，不会产生任何孤儿服务。
                </p>
              </div>
              <div className="grid gap-4 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block text-xs text-slate-300">被合并的源小组（将被归档）</label>
                  <select
                    value={mergeSourceId}
                    onChange={(e) => setMergeSourceId(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                  >
                    {teams.map((t) => (
                      <option key={t.id} value={t.id}>
                        [{t.department}] {t.name} ({t.primary_apps} 主责 / {t.member_count} 人)
                      </option>
                    ))}
                  </select>
                </div>
                <div>
                  <label className="mb-1 block text-xs text-slate-300">合并至目标小组（接收全部资产）</label>
                  <select
                    value={mergeTargetId}
                    onChange={(e) => setMergeTargetId(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                  >
                    {teams.map((t) => (
                      <option key={t.id} value={t.id}>
                        [{t.department}] {t.name} ({t.id})
                      </option>
                    ))}
                  </select>
                </div>
              </div>
              <div className="flex justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setShowMergeForm(false)}
                  className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300"
                >
                  取消
                </button>
                <button
                  type="submit"
                  className="rounded-lg bg-indigo-500 px-4 py-1.5 text-xs font-semibold text-white hover:bg-indigo-400"
                >
                  确认执行无损合并
                </button>
              </div>
            </form>
          )}

          {/* Split Team Form (1 -> 2 Lossless Split) */}
          {showSplitForm && splitSourceTeam && (
            <form
              onSubmit={handleSplitTeam}
              className="space-y-4 rounded-2xl border border-emerald-500/40 bg-[#0f1629] p-5"
            >
              <div>
                <h3 className="flex items-center gap-2 text-sm font-semibold text-white">
                  <GitFork className="h-4 w-4 text-emerald-400" />
                  组织架构调整：无损拆分小组（1 拆 2，原组保留 + 拆出新组）
                </h3>
                <p className="mt-1 text-xs text-slate-400">
                  选择要拆分的大组，勾选划给新组的服务与成员。支持过渡期自动保留原组为协责组，并自动检测“人、服务拆散”情况无损衔接负责人。
                </p>
              </div>

              <div className="grid gap-4 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block text-xs text-slate-300">选择要拆分的原小组</label>
                  <select
                    value={splitSourceTeam.id}
                    onChange={(e) => {
                      const found = teams.find((t) => t.id === e.target.value);
                      if (found) openSplitForTeam(found);
                    }}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                  >
                    {teams.map((t) => (
                      <option key={t.id} value={t.id}>
                        [{t.department}] {t.name}（{t.primary_apps} 主责服务 / {t.member_count} 人）
                      </option>
                    ))}
                  </select>
                </div>
                <div>
                  <label className="mb-1 block text-xs text-slate-300">
                    顺手把原小组改名为（可选，不改则留空）
                  </label>
                  <input
                    value={splitRenameSource}
                    onChange={(e) => setSplitRenameSource(e.target.value)}
                    placeholder={`保持原名：${splitSourceTeam.name}`}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-slate-300">新小组所属部门</label>
                  <input
                    value={splitNewDept}
                    onChange={(e) => setSplitNewDept(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                    placeholder={splitSourceTeam.department}
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-slate-300">新小组名称</label>
                  <input
                    value={splitNewName}
                    onChange={(e) => setSplitNewName(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                    placeholder="例如：履约库存组"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-slate-300">新小组不变团队 ID</label>
                  <input
                    value={splitNewId}
                    onChange={(e) => setSplitNewId(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-sky-300"
                    placeholder="team-fulfillment"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-slate-300">新小组组长</label>
                  <select
                    value={splitNewLead}
                    onChange={(e) => setSplitNewLead(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                  >
                    <option value="">自动取首个划入成员或原组长</option>
                    {activeMembers.map((m) => (
                      <option key={m.id} value={m.display_name}>
                        {m.display_name}（{teamNameMap[m.team_id || ""] || m.department || "在职"}）
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              {/* Pick Apps & Members to move */}
              <div className="grid gap-4 sm:grid-cols-2">
                <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-3.5">
                  <div className="mb-2 flex items-center justify-between text-xs font-medium text-slate-200">
                    <span>勾选划拨给新组的「主责服务」</span>
                    <span className="text-[11px] text-slate-400">
                      已选 {splitMoveApps.length}/{splitSourceApps.length}
                    </span>
                  </div>
                  {splitSourceApps.length === 0 ? (
                    <div className="text-[11px] text-slate-500">该小组当前暂无主责服务</div>
                  ) : (
                    <div className="space-y-1.5">
                      {splitSourceApps.map((a) => {
                        const checked = splitMoveApps.includes(a.code);
                        return (
                          <label
                            key={a.code}
                            className={`flex cursor-pointer items-center justify-between rounded-lg border px-2.5 py-2 text-xs transition ${
                              checked
                                ? "border-emerald-500/50 bg-emerald-500/10 text-white"
                                : "border-slate-800 bg-slate-950/60 text-slate-300 hover:border-slate-700"
                            }`}
                          >
                            <span className="inline-flex items-center gap-2">
                              <input
                                type="checkbox"
                                checked={checked}
                                onChange={() =>
                                  setSplitMoveApps((prev) =>
                                    prev.includes(a.code)
                                      ? prev.filter((c) => c !== a.code)
                                      : [...prev, a.code]
                                  )
                                }
                                className="h-3.5 w-3.5 accent-emerald-500"
                              />
                              <span className="font-medium">{a.name}</span>
                              <span className="font-mono text-[11px] text-slate-400">{a.code}</span>
                            </span>
                            <span className="text-[11px] text-slate-400">
                              主：{a.primary_owner || "-"}
                            </span>
                          </label>
                        );
                      })}
                    </div>
                  )}
                </div>

                <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-3.5">
                  <div className="mb-2 flex items-center justify-between text-xs font-medium text-slate-200">
                    <span>勾选划拨给新组的「成员」</span>
                    <span className="text-[11px] text-slate-400">
                      已选 {splitMoveMembers.length}/{splitSourceMembers.length}
                    </span>
                  </div>
                  {splitSourceMembers.length === 0 ? (
                    <div className="text-[11px] text-slate-500">该小组当前暂无在职成员</div>
                  ) : (
                    <div className="space-y-1.5">
                      {splitSourceMembers.map((m) => {
                        const checked = splitMoveMembers.includes(m.id);
                        return (
                          <label
                            key={m.id}
                            className={`flex cursor-pointer items-center justify-between rounded-lg border px-2.5 py-2 text-xs transition ${
                              checked
                                ? "border-emerald-500/50 bg-emerald-500/10 text-white"
                                : "border-slate-800 bg-slate-950/60 text-slate-300 hover:border-slate-700"
                            }`}
                          >
                            <span className="inline-flex items-center gap-2">
                              <input
                                type="checkbox"
                                checked={checked}
                                onChange={() =>
                                  setSplitMoveMembers((prev) =>
                                    prev.includes(m.id)
                                      ? prev.filter((id) => id !== m.id)
                                      : [...prev, m.id]
                                  )
                                }
                                className="h-3.5 w-3.5 accent-emerald-500"
                              />
                              <span className="font-medium">{m.display_name}</span>
                              <span className="font-mono text-[11px] text-slate-400">
                                @{m.username}
                              </span>
                            </span>
                            <span className="text-[11px] text-slate-400">
                              {getRoleMeta(m.role, roles).label}
                            </span>
                          </label>
                        );
                      })}
                    </div>
                  )}
                </div>
              </div>

              {/* Detached Owner Auto-Guardrail Live Warning */}
              {detachedSplitApps.length > 0 && (
                <div className="flex items-start gap-2 rounded-xl border border-amber-500/40 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-200">
                  <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-400" />
                  <div>
                    <strong>防踩坑提醒</strong>：检测到{" "}
                    {detachedSplitApps.map((a) => `「${a.name}」(原主责 ${a.primary_owner})`).join("、")}{" "}
                    划去了新组，但原主负责人仍留在原组。
                    {splitReassignDetached
                      ? "确认拆分后将自动把新组组长设为新主负责人，原负责人自动降为备份负责人，过渡期无缝衔接！"
                      : "你已关闭自动衔接，拆分后请记得手动调整这些服务的负责人。"}
                  </div>
                </div>
              )}

              {/* Transition Guardrail Checkboxes */}
              <div className="space-y-2 rounded-xl border border-slate-800 bg-slate-900/40 px-3.5 py-3 text-xs text-slate-300">
                <label className="flex cursor-pointer items-center gap-2">
                  <input
                    type="checkbox"
                    checked={splitKeepCollab}
                    onChange={(e) => setSplitKeepCollab(e.target.checked)}
                    className="h-4 w-4 accent-emerald-500"
                  />
                  <span>
                    <strong>过渡期保护（推荐）</strong>：把原小组保留为被划走服务的「协责组」，方便老同事继续协助联调与线上排障
                  </span>
                </label>
                <label className="flex cursor-pointer items-center gap-2">
                  <input
                    type="checkbox"
                    checked={splitReassignDetached}
                    onChange={(e) => setSplitReassignDetached(e.target.checked)}
                    className="h-4 w-4 accent-amber-500"
                  />
                  <span>
                    <strong>负责人自动衔接（推荐）</strong>：若服务划去新组但原主负责人留在老组，自动由新组长接任主负责人、原负责人降为备份
                  </span>
                </label>
              </div>

              <div className="flex justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setShowSplitForm(false)}
                  className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300"
                >
                  取消
                </button>
                <button
                  type="submit"
                  className="rounded-lg bg-emerald-500 px-4 py-1.5 text-xs font-semibold text-slate-950 hover:bg-emerald-400"
                >
                  确认执行无损拆分
                </button>
              </div>
            </form>
          )}

          {/* Teams Grouped by Department */}
          <div className="space-y-5">
            {teamsByDepartment.map(([dept, deptTeams]) => (
              <div key={dept} className="space-y-3">
                <div className="flex items-center gap-2">
                  <Building2 className="h-4 w-4 text-sky-400" />
                  <h2 className="text-sm font-semibold text-white">{dept}</h2>
                  <span className="rounded-full bg-slate-800 px-2 py-0.5 text-[11px] text-slate-400">
                    {deptTeams.length} 个小组
                  </span>
                </div>
                <div className="grid gap-4 md:grid-cols-2">
                  {deptTeams.map((t) => {
                    const isEditing = editingTeamId === t.id;
                    return (
                      <div
                        key={t.id}
                        className="flex flex-col justify-between rounded-2xl border border-slate-800 bg-[#0f1629] p-5"
                      >
                        {isEditing ? (
                          <div className="space-y-3">
                            <div className="flex items-center justify-between">
                              <span className="text-xs font-semibold text-sky-300">
                                更名 / 调整部门（不变 ID: {t.id}）
                              </span>
                            </div>
                            <div className="grid gap-2 sm:grid-cols-2">
                              <div>
                                <label className="mb-1 block text-[11px] text-slate-400">所属部门</label>
                                <input
                                  value={editTeamDept}
                                  onChange={(e) => setEditTeamDept(e.target.value)}
                                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-white"
                                />
                              </div>
                              <div>
                                <label className="mb-1 block text-[11px] text-slate-400">小组名称</label>
                                <input
                                  value={editTeamName}
                                  onChange={(e) => setEditTeamName(e.target.value)}
                                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-white"
                                />
                              </div>
                            </div>
                            <div>
                              <label className="mb-1 block text-[11px] text-slate-400">组长</label>
                              <input
                                value={editTeamLead}
                                onChange={(e) => setEditTeamLead(e.target.value)}
                                className="w-full rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-white"
                              />
                            </div>
                            <div className="flex justify-end gap-2">
                              <button
                                type="button"
                                onClick={() => setEditingTeamId(null)}
                                className="rounded-lg border border-slate-700 px-3 py-1 text-xs text-slate-300"
                              >
                                取消
                              </button>
                              <button
                                type="button"
                                onClick={() => handleSaveTeamEdit(t.id)}
                                className="rounded-lg bg-emerald-500 px-3.5 py-1 text-xs font-semibold text-slate-950"
                              >
                                保存并联动全部服务
                              </button>
                            </div>
                          </div>
                        ) : (
                          <>
                            <div>
                              <div className="flex items-start justify-between gap-2">
                                <div>
                                  <div className="flex flex-wrap items-center gap-2">
                                    <span className="text-base font-semibold text-white">
                                      {t.name}
                                    </span>
                                    <span
                                      className="rounded bg-slate-800 px-2 py-0.5 font-mono text-[11px] text-sky-300"
                                      title="不可变团队 ID，更名不丢服务归属"
                                    >
                                      {t.id}
                                    </span>
                                  </div>
                                  <p className="mt-1.5 text-xs leading-5 text-slate-400">
                                    {t.description || "暂无小组职责说明"}
                                  </p>
                                </div>
                                <div className="flex shrink-0 items-center gap-1.5">
                                  <button
                                    onClick={() => openSplitForTeam(t)}
                                    className="inline-flex items-center gap-1 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-2.5 py-1 text-[11px] text-emerald-300 hover:bg-emerald-500/20"
                                    title="从该小组拆出 1 个新小组（原组保留）"
                                  >
                                    <GitFork className="h-3 w-3" />
                                    拆分
                                  </button>
                                  <button
                                    onClick={() => {
                                      setEditingTeamId(t.id);
                                      setEditTeamName(t.name);
                                      setEditTeamDept(t.department);
                                      setEditTeamLead(t.lead);
                                    }}
                                    className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1 text-[11px] text-slate-300 hover:border-sky-500/50 hover:text-sky-300"
                                  >
                                    <Edit3 className="h-3 w-3" />
                                    更名 / 调部门
                                  </button>
                                </div>
                              </div>

                              <div className="mt-4 flex flex-wrap items-center gap-2 text-xs">
                                <span className="rounded-lg bg-slate-900 px-2.5 py-1 text-slate-300">
                                  组长：<strong className="text-white">{t.lead || "-"}</strong>
                                </span>
                                <span className="rounded-lg bg-sky-500/10 px-2.5 py-1 text-sky-300">
                                  主责 {t.primary_apps} 个服务
                                </span>
                                <span className="rounded-lg bg-indigo-500/10 px-2.5 py-1 text-indigo-300">
                                  协责 {t.collab_apps} 个服务
                                </span>
                                <span className="rounded-lg bg-emerald-500/10 px-2.5 py-1 text-emerald-300">
                                  在职 {t.member_count} 人
                                </span>
                              </div>
                            </div>
                          </>
                        )}
                      </div>
                    );
                  })}
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* ==================== TAB 2: PROJECTS ==================== */}
      {section === "projects" && (
        <div className="space-y-4">
          {showForm && (
            <form
              onSubmit={handleCreateProject}
              className="grid gap-4 rounded-2xl border border-sky-500/40 bg-[#0f1629] p-5 sm:grid-cols-2"
            >
              <div>
                <label className="mb-1 block text-xs text-slate-300">项目英文标识</label>
                <input
                  value={pCode}
                  onChange={(e) => setPCode(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">业务线 / 项目名称</label>
                <input
                  value={pName}
                  onChange={(e) => setPName(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">项目技术负责人</label>
                <input
                  value={pLead}
                  onChange={(e) => setPLead(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">项目说明</label>
                <input
                  value={pDesc}
                  onChange={(e) => setPDesc(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                />
              </div>
              <div className="flex justify-end gap-2 sm:col-span-2">
                <button
                  type="button"
                  onClick={() => setShowForm(false)}
                  className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300"
                >
                  取消
                </button>
                <button
                  type="submit"
                  className="rounded-lg bg-emerald-500 px-4 py-1.5 text-xs font-semibold text-slate-950"
                >
                  确认创建项目
                </button>
              </div>
            </form>
          )}

          <div className="grid gap-4 md:grid-cols-3">
            {projects.map((p) => (
              <div
                key={p.code}
                className="flex flex-col justify-between rounded-2xl border border-slate-800 bg-[#0f1629] p-5"
              >
                <div>
                  <div className="flex items-center justify-between">
                    <span className="text-base font-semibold text-white">{p.name}</span>
                    <span className="rounded bg-slate-800 px-2 py-0.5 font-mono text-xs text-sky-300">
                      {p.code}
                    </span>
                  </div>
                  <p className="mt-2 text-xs leading-5 text-slate-400">{p.description}</p>
                  <div className="mt-3 space-y-1 text-xs text-slate-400">
                    <div>项目负责人：{p.lead}</div>
                    <div>纳管应用数：{p.app_count} 个服务</div>
                  </div>
                </div>
                <div className="mt-4 border-t border-slate-800 pt-3">
                  <Link href="/apps" className="text-xs font-medium text-sky-400 hover:underline">
                    前往应用总览筛选此项目 →
                  </Link>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {section === "approval-policies" && <ApprovalPoliciesPanel />}
      {section === "roles" && <RolesGovernancePanel />}

      {/* ==================== TAB 3: MEMBERS, STATUS & HANDOVER ==================== */}
      {section === "members" && (
        <div className="space-y-5">
          {handoverAny && <LocalAccounts roles={roles} />}
          <Link href="/governance/roles" className="inline-flex items-center gap-2 text-xs text-sky-300 hover:underline">
            <KeyRound size={14} /> 查看 {roles.length} 个角色的权限明细
          </Link>

          {/* One-Click Batch Handover Form */}
          {canHandover && showHandoverForm && (
            <form
              onSubmit={handleHandover}
              className="space-y-4 rounded-2xl border border-amber-500/40 bg-[#0f1629] p-5"
            >
              <div>
                <h3 className="flex items-center gap-2 text-sm font-semibold text-white">
                  <ArrowRightLeft className="h-4 w-4 text-amber-400" />
                  人员离职 / 转组：一键批量交接名下全部服务
                </h3>
                <p className="mt-1 text-xs text-slate-400">
                  原子化将交出人担任「主负责人」或「备份负责人」的所有服务及其生产审批权移交给在职同事，自动解除孤儿服务告警。
                </p>
              </div>
              <div className="grid gap-4 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block text-xs text-slate-300">交出人（离职 / 转组同事）</label>
                  <select
                    value={handoverFrom}
                    disabled={!handoverAny}
                    onChange={(e) => setHandoverFrom(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                  >
                    <option value="">请选择交出人...</option>
                    {members.map((m) => (
                      <option key={m.id} value={m.display_name}>
                        {m.display_name}（{STATUS_BADGE[m.status || "active"]?.label || "在职"} ·{" "}
                        {teamNameMap[m.team_id || ""] || m.department || "未分组"}）
                      </option>
                    ))}
                  </select>
                </div>
                <div>
                  <label className="mb-1 block text-xs text-slate-300">接收人（必须为在职同事）</label>
                  <select
                    value={handoverTo}
                    onChange={(e) => setHandoverTo(e.target.value)}
                    className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                  >
                    {activeMembers.map((m) => (
                      <option key={m.id} value={m.display_name}>
                        {m.display_name}（{teamNameMap[m.team_id || ""] || m.department || "在职"}）
                      </option>
                    ))}
                  </select>
                </div>
              </div>
              <div className="flex justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setShowHandoverForm(false)}
                  className="rounded-lg border border-slate-700 px-3.5 py-1.5 text-xs text-slate-300"
                >
                  取消
                </button>
                <button
                  type="submit"
                  className="rounded-lg bg-amber-500 px-4 py-1.5 text-xs font-semibold text-slate-950 hover:bg-amber-400"
                >
                  确认一键交接全部服务
                </button>
              </div>
            </form>
          )}

          {/* Add Member Form */}
          {createMembers && showForm && (
            <form
              onSubmit={handleAddMember}
              className="grid gap-4 rounded-2xl border border-sky-500/40 bg-[#0f1629] p-5 sm:grid-cols-3"
            >
              <div>
                <label className="mb-1 block text-xs text-slate-300">英文登录名</label>
                <input
                  value={mUsername}
                  onChange={(e) => setMUsername(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">成员姓名</label>
                <input
                  value={mName}
                  onChange={(e) => setMName(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">邮箱</label>
                <input
                  value={mEmail}
                  onChange={(e) => setMEmail(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 font-mono text-xs text-white"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">所属小组</label>
                <select
                  value={mTeamId}
                  onChange={(e) => setMTeamId(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                >
                  {teams.map((t) => (
                    <option key={t.id} value={t.id}>
                      [{t.department}] {t.name}
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">授予角色</label>
                <select
                  aria-label="授予角色"
                  value={mRole}
                  onChange={(e) => setMRole(e.target.value as Role)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                >
                  {roles.map((role) => <option key={role.code} value={role.code}>{role.name} ({role.code})</option>)}
                </select>
              </div>
              <div>
                <label className="mb-1 block text-xs text-slate-300">作用项目范围</label>
                <select
                  value={mScope}
                  onChange={(e) => setMScope(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                >
                  <option value="*">全平台所有项目 (*)</option>
                  {projects.map((p) => (
                    <option key={p.code} value={p.code}>
                      {p.name} ({p.code})
                    </option>
                  ))}
                </select>
              </div>
              <div className="flex items-end justify-end gap-2 sm:col-span-3">
                <button
                  type="button"
                  onClick={() => setShowForm(false)}
                  className="rounded-lg border border-slate-700 px-3 py-2 text-xs text-slate-300"
                >
                  取消
                </button>
                <button
                  type="submit"
                  className="rounded-lg bg-emerald-500 px-4 py-2 text-xs font-semibold text-slate-950"
                >
                  确认授权
                </button>
              </div>
            </form>
          )}

          {/* Members List */}
          <div className="overflow-hidden rounded-2xl border border-slate-800 bg-[#0f1629]">
            <div className="divide-y divide-slate-800/80">
              {members.map((m) => {
                const st = m.status || "active";
                return (
                  <div
                    key={m.id}
                    className="flex flex-wrap items-center justify-between gap-4 px-5 py-3.5 text-xs"
                  >
                    <div>
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-semibold text-white">{m.display_name}</span>
                        <span className="font-mono text-slate-400">@{m.username}</span>
                        <StatusBadge status={st} />
                        {currentUser?.username === m.username && (
                          <span className="rounded bg-sky-500/15 px-1.5 py-0.5 text-[10px] text-sky-300">
                            当前账号
                          </span>
                        )}
                      </div>
                      <div className="mt-1 flex flex-wrap items-center gap-2 text-[11px] text-slate-400">
                        <span>{m.department || "未分配部门"}</span>
                        <span>·</span>
                        <span className="text-slate-300">
                          {teamNameMap[m.team_id || ""] || m.team_id || "未分组"}
                        </span>
                        <span>·</span>
                        <span className="text-slate-500">{m.email}</span>
                      </div>
                    </div>

                    <div className="flex flex-wrap items-center gap-2">
                      {assignRoles && st === "active" && roles.length ? (
                        <select
                          aria-label={`修改${m.display_name}的角色`}
                          value={m.role}
                          disabled={changingRole !== null || (m.id === currentUser?.id && currentUser.role !== "platform_admin")}
                          onChange={(e) => void changeMemberRole(m, e.target.value)}
                          className={`max-w-52 rounded-lg border px-2 py-1 text-xs font-medium disabled:opacity-60 ${getRoleMeta(m.role, roles).color}`}
                        >
                          {roles.map((role) => (
                            <option className="bg-slate-900 text-white" key={role.code} value={role.code}>{role.name}</option>
                          ))}
                        </select>
                      ) : (
                        <span className={`rounded-md border px-2 py-0.5 text-[11px] font-medium ${getRoleMeta(m.role, roles).color}`}>
                          {getRoleMeta(m.role, roles).label}
                        </span>
                      )}

                      {manageMembers && <>
                      {st === "active" ? (
                        <>
                          <button
                            onClick={() => handleSetMemberStatus(m, "departed")}
                            className="inline-flex items-center gap-1 rounded-lg border border-rose-500/30 bg-rose-500/10 px-2.5 py-1 text-[11px] text-rose-300 hover:bg-rose-500/20"
                            title="模拟离职，自动检测孤儿服务并阻断其主责服务的生产发布"
                          >
                            <UserMinus className="h-3 w-3" />
                            标记离职
                          </button>
                          <button
                            onClick={() => handleSetMemberStatus(m, "transferred")}
                            className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-2.5 py-1 text-[11px] text-amber-300 hover:bg-amber-500/20"
                          >
                            标记转组
                          </button>
                        </>
                      ) : (
                        <>
                          {canHandover && handoverAny && <button
                            onClick={() => {
                              setHandoverFrom(m.display_name);
                              setShowHandoverForm(true);
                            }}
                            className="inline-flex items-center gap-1 rounded-lg bg-amber-500 px-2.5 py-1 text-[11px] font-semibold text-slate-950 hover:bg-amber-400"
                          >
                            <ArrowRightLeft className="h-3 w-3" />
                            一键交接名下服务
                          </button>}
                          <button
                            onClick={() => handleSetMemberStatus(m, "active")}
                            className="inline-flex items-center gap-1 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-2.5 py-1 text-[11px] text-emerald-300 hover:bg-emerald-500/20"
                          >
                            <UserCheck className="h-3 w-3" />
                            恢复在职
                          </button>
                        </>
                      )}

                      <button aria-label="移除权限"
                        onClick={() => handleDeleteMember(m.id, m.display_name)}
                        className="rounded p-1 text-slate-500 hover:bg-slate-800 hover:text-rose-400"
                        title="移除权限"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                      </>}
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
        </div>
      )}

      {/* ==================== TAB 4: ORPHAN RADAR, GLOBAL FREEZE & AUDIT LOGS ==================== */}
      {section === "audit" && (
        <div className="space-y-5">
          {/* Orphan Service Radar Card */}
          <div
            className={`rounded-2xl border p-5 ${
              orphans.length > 0
                ? "border-rose-500/50 bg-rose-500/10"
                : "border-emerald-500/30 bg-[#0f1629]"
            }`}
          >
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div>
                <div className="flex items-center gap-2">
                  {orphans.length > 0 ? (
                    <AlertTriangle className="h-5 w-5 text-rose-400" />
                  ) : (
                    <CheckCircle2 className="h-5 w-5 text-emerald-400" />
                  )}
                  <h2 className="text-base font-semibold text-white">
                    孤儿服务待认领雷达（人员离职 / 转组护栏）
                  </h2>
                  <span
                    className={`rounded-full px-2.5 py-0.5 text-xs font-semibold ${
                      orphans.length > 0
                        ? "bg-rose-500/20 text-rose-300"
                        : "bg-emerald-500/15 text-emerald-300"
                    }`}
                  >
                    {orphans.length > 0 ? `${orphans.length} 个服务待认领` : "0 个孤儿服务 · 健康"}
                  </span>
                </div>
                <p className="mt-1.5 text-xs text-slate-400">
                  当某位成员在 HR/LDAP 同步或后台被标记为「已离职 / 已转组」时，系统自动扫描其名下主责服务并<strong>拦截生产审批与常规生产发布</strong>（紧急回滚仍放行），直到指定新的在职负责人认领。
                </p>
              </div>
              <Link
                href="/governance/members"
                className="rounded-lg border border-slate-700 px-3 py-1.5 text-xs text-slate-300 hover:border-sky-500/40 hover:text-white"
              >
                前往成员页体验离职交接 →
              </Link>
            </div>

            {orphans.length > 0 && (
              <div className="mt-4 divide-y divide-rose-500/20 rounded-xl border border-rose-500/30 bg-slate-950/60">
                {orphans.map((o) => (
                  <div
                    key={o.app_code}
                    className="flex flex-wrap items-center justify-between gap-4 px-4 py-3 text-xs"
                  >
                    <div>
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="rounded bg-rose-500/20 px-1.5 py-0.5 font-mono text-[10px] font-bold text-rose-300">
                          {o.tier}
                        </span>
                        <Link
                          href={`/apps/${o.app_code}`}
                          className="font-semibold text-white hover:text-sky-300"
                        >
                          {o.app_name}
                        </Link>
                        <span className="font-mono text-slate-400">{o.app_code}</span>
                        <span className="rounded bg-slate-800 px-2 py-0.5 text-[11px] text-slate-300">
                          主责组：{o.primary_team_name}
                        </span>
                      </div>
                      <div className="mt-1 text-rose-300">{o.reason}</div>
                    </div>

                    <div className="flex flex-wrap items-center gap-2">
                      <select
                        value={claimTargets[o.app_code] || ""}
                        onChange={(e) =>
                          setClaimTargets((prev) => ({
                            ...prev,
                            [o.app_code]: e.target.value,
                          }))
                        }
                        className="rounded-lg border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs text-white"
                      >
                        {activeMembers.map((m) => (
                          <option key={m.id} value={m.display_name}>
                            指派给：{m.display_name}（{teamNameMap[m.team_id || ""] || "在职"}）
                          </option>
                        ))}
                      </select>
                      <button
                        onClick={() => handleClaimOrphan(o)}
                        className="rounded-lg bg-emerald-500 px-3.5 py-1.5 text-xs font-semibold text-slate-950 hover:bg-emerald-400"
                      >
                        立即认领生效
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>

          {/* Global Freeze Card */}
          <div
            className={`rounded-2xl border p-5 ${
              freeze?.enabled
                ? "border-rose-500/50 bg-rose-500/10"
                : "border-slate-800 bg-[#0f1629]"
            }`}
          >
            <div className="flex flex-wrap items-center justify-between gap-4">
              <div>
                <div className="flex items-center gap-2">
                  {freeze?.enabled ? (
                    <Lock className="h-5 w-5 text-rose-400" />
                  ) : (
                    <Unlock className="h-5 w-5 text-emerald-400" />
                  )}
                  <h2 className="text-base font-semibold text-white">
                    全局生产封网控制（大促 / 重大保障护栏）
                  </h2>
                  <span
                    className={`rounded-full px-2.5 py-0.5 text-xs font-medium ${
                      freeze?.enabled
                        ? "bg-rose-500/20 text-rose-300"
                        : "bg-emerald-500/15 text-emerald-300"
                    }`}
                  >
                    {freeze?.enabled ? "封网生效中" : "正常开放"}
                  </span>
                </div>
                <p className="mt-1.5 text-xs text-slate-400">
                  开启封网后，全公司所有应用的常规生产审批与发布均会被自动拦下，但「一键紧急回滚」仍保持放行。仅平台管理员可操作。
                </p>
              </div>

              {freeze?.enabled ? (
                <button
                  onClick={() => handleToggleFreeze(false)}
                  className="inline-flex items-center gap-1.5 rounded-xl bg-emerald-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-emerald-400"
                >
                  <Unlock className="h-4 w-4" />
                  解除全局封网
                </button>
              ) : (
                <button
                  onClick={() => handleToggleFreeze(true)}
                  className="inline-flex items-center gap-1.5 rounded-xl bg-rose-500/80 px-4 py-2 text-xs font-semibold text-white hover:bg-rose-500"
                >
                  <Lock className="h-4 w-4" />
                  一键开启生产封网
                </button>
              )}
            </div>
            {!freeze?.enabled && (
              <div className="mt-3">
                <input
                  value={freezeReason}
                  onChange={(e) => setFreezeReason(e.target.value)}
                  className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white"
                  placeholder="填写封网公告原因（将全站横幅展示给所有研发）"
                />
              </div>
            )}
          </div>

          {/* Audit Logs */}
          <div className="rounded-2xl border border-slate-800 bg-[#0f1629] p-5">
            <div className="mb-3 flex items-center justify-between">
              <h3 className="text-sm font-semibold text-white">
                全链路不可篡改审计日志 ({filteredAuditLogs.length})
              </h3>
              <span className="text-[11px] text-slate-400">
                记录所有团队更名/合并、离职交接、发布审批以及被安全护栏拦截的越权操作
              </span>
            </div>
            <div className="mb-3 flex flex-wrap items-center gap-2 text-xs">
              {(["actor", "action", "status"] as const).map((key) => (
                <label key={key} className="flex items-center gap-1">
                  {{ actor: "操作人", action: "操作", status: "状态" }[key]}
                  <select className="rounded-lg border border-slate-700 bg-slate-900 p-2" value={auditFilters[key]}
                    onChange={(event) => setAuditFilters({ ...auditFilters, [key]: event.target.value })}>
                    <option value="">全部</option>
                    {[...new Set(auditLogs.map((log) => log[key]))].sort().map((value) => <option key={value}>{value}</option>)}
                  </select>
                </label>
              ))}
              {(["csv", "json"] as const).map((format) => (
                <button key={format} type="button" disabled={exporting} onClick={() => exportAudit(format)}
                  className="rounded-lg border border-slate-700 px-3 py-2 text-sky-300 disabled:opacity-50">
                  导出 {format.toUpperCase()}
                </button>
              ))}
            </div>
            {exportToast}
            <div className="divide-y divide-slate-800/80">
              {filteredAuditLogs.map((log) => (
                <div
                  key={log.id}
                  className="flex flex-wrap items-start justify-between gap-3 py-3 text-xs"
                >
                  <div className="space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span
                        className={`inline-flex items-center gap-1 rounded px-2 py-0.5 text-[11px] font-medium ${
                          log.status === "blocked"
                            ? "bg-rose-500/15 text-rose-300"
                            : "bg-emerald-500/15 text-emerald-300"
                        }`}
                      >
                        {log.status === "blocked" ? (
                          <ShieldAlert className="h-3 w-3" />
                        ) : (
                          <CheckCircle2 className="h-3 w-3" />
                        )}
                        {log.status === "blocked" ? "已拦截" : "已放行"}
                      </span>
                      <span className="font-semibold text-white">{log.actor}</span>
                      <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-300">
                        {log.action}
                      </span>
                      <span className="font-mono text-sky-300">{log.resource}</span>
                    </div>
                    <p className="text-slate-400">{log.detail}</p>
                  </div>
                  <span className="font-mono text-[11px] text-slate-500">#{log.id}</span>
                </div>
              ))}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
