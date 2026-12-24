export const workbench = [
  { label: "工作台", items: [{ href: "/", label: "总览" }] },
  { label: "应用交付", items: [
    { href: "/apps", label: "应用总览" }, { href: "/runs", label: "流水线运行" },
    { href: "/releases", label: "发布与灰度" }, { href: "/swimlanes", label: "特性泳道" },
  ] },
  { label: "基础设施", items: [
    { href: "/clusters", label: "K8s 集群" }, { href: "/infra/environments", label: "标准环境目录" },
  ] },
  { label: "工单与变更", items: [
    { href: "/itsm/tickets", label: "统一工单池" },
    { href: "/itsm/workflows", label: "流程编排与触发绑定" },
    { href: "/itsm/scripts", label: "运维脚本库" },
    { href: "/itsm/policies", label: "审批策略" },
    { href: "/itsm/freeze", label: "变更日历与封网" },
  ] },
  { label: "资产中心 (CMDB)", items: [
    { href: "/cmdb/projects", label: "项目管理" }, { href: "/cmdb/teams", label: "部门与团队" },
    { href: "/cmdb/orphans", label: "无主资产认领" },
  ] },
];

export const administration = [
  { label: "身份与权限 (IAM)", items: [
    { href: "/admin/iam/users", label: "用户与组" },
    { href: "/admin/iam/groups", label: "用户组管理" },
    { href: "/admin/iam/tokens", label: "机器账号与 Token" },
    { href: "/admin/iam/sources", label: "身份源与同步" },
    { href: "/admin/iam/roles", label: "角色管理" }, { href: "/admin/iam/permissions", label: "权限字典" },
    { href: "/admin/iam/bindings", label: "授权绑定" },
  ] },
  { label: "审计与系统集成", items: [
    { href: "/admin/system/audit", label: "安全审计日志" },
    { href: "/admin/system/integrations", label: "外部连接器" },
  ] },
];

export const adminPermissions = ["member:manage", "member:create", "role:define", "grant:manage", "audit:read", "iam:manage"];
export const isAdminPath = (pathname: string) => pathname === "/admin" || pathname.startsWith("/admin/");
export const matchesPage = (pathname: string, href: string) =>
  pathname === href || (href !== "/" && pathname.startsWith(href + "/"));

export const legacyRoutes: Record<string, string> = {
  "/approvals": "/itsm/tickets",
  "/governance": "/cmdb/projects",
  "/governance/projects": "/cmdb/projects",
  "/governance/teams": "/cmdb/teams",
  "/governance/members": "/admin/iam/users",
  "/governance/roles": "/admin/iam/roles",
  "/governance/approval-policies": "/itsm/policies",
  "/governance/audit": "/admin/system/audit",
  "/settings": "/infra/environments",
  "/settings/environments": "/infra/environments",
  "/settings/clusters": "/clusters",
  "/settings/registries": "/admin/system/integrations?tab=registries",
  "/settings/git": "/admin/system/integrations?tab=git",
  "/settings/notifications": "/admin/system/integrations?tab=notifications",
};
