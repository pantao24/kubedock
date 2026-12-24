import assert from "node:assert/strict";
import test from "node:test";
import { formatAge, formatBytes, formatCores, formatPodUsage, pct } from "../src/components/cluster/format.ts";
import { STATUS_BADGE } from "../src/components/ui/statusBadgeMeta.ts";
import { deploymentApproval } from "../src/components/cluster/inspector/deploymentApproval.ts";
import { canApplyKind, getActionDecision, hasGlobalPermission } from "../src/lib/clusterPermissions.ts";

test("age handles missing and invalid dates", () => {
  assert.equal(formatAge(), "—");
  assert.equal(formatAge("invalid"), "—");
});
test("future ages clamp at zero seconds", () => assert.equal(formatAge(new Date(Date.now() + 60000).toISOString()), "0s"));
for (const [seconds, expected] of [[5, "5s"], [65, "1m"], [3665, "1h"], [90000, "1d"]]) {
  test(`age renders ${expected}`, () => assert.equal(formatAge(new Date(Date.now() - seconds * 1000).toISOString()), expected));
}
test("CPU switches unit at one core", () => {
  assert.equal(formatCores(0), "0m");
  assert.equal(formatCores(999), "999m");
  assert.equal(formatCores(1500), "1.5 Core");
});
test("memory rounds MiB and switches to GiB", () => {
  assert.equal(formatBytes(0), "0 Mi");
  assert.equal(formatBytes(1572864), "2 Mi");
  assert.equal(formatBytes(1610612736), "1.5 Gi");
});
test("percent handles zero capacity, rounding and saturation", () => {
  assert.equal(pct(2, 0), 0);
  assert.equal(pct(2, 3), 67);
  assert.equal(pct(4, 3), 100);
});
test("pod usage handles absent and partial metrics", () => {
  assert.equal(formatPodUsage({}), "-");
  assert.equal(formatPodUsage({ cpu_usage_millis: 15 }), "15m / 0Mi");
  assert.equal(formatPodUsage({ memory_usage_bytes: 1048576 }), "0m / 1Mi");
});
for (const [state, label, color] of [
  ["active", "在职", "emerald"], ["departed", "已离职", "rose"], ["transferred", "已转组", "amber"],
]) {
  test(`badge describes ${state}`, () => {
    assert.equal(STATUS_BADGE[state].label, label);
    assert.match(STATUS_BADGE[state].cls, new RegExp(`text-${color}-300`));
  });
}
const target = { cluster_id: 1, namespace: "team", resource_name: "api" };
const manifest = (...containers) => JSON.stringify({
  kind: "Deployment", metadata: { name: "api" }, spec: { template: { spec: { containers } } },
});
const api = { name: "api" };
const worker = { name: "worker" };
const resources = { requests: { cpu: 1, memory: "64Mi" } };
test("approval emits the changed container and string quantities", () => {
  assert.deepEqual(deploymentApproval(manifest(api, worker), manifest(worker, { ...api, resources }), target, "prod_edit_compute"), {
    ...target, kind: "prod_edit_compute", container: "api", cpu_request: "1", memory_request: "64Mi", cpu_limit: "", memory_limit: "",
  });
});
test("approval carries environment removal", () => {
  assert.deepEqual(deploymentApproval(manifest({ ...api, env: [{ name: "MODE", value: "prod" }] }), manifest(api), target, "prod_edit_env").env_vars, []);
});
test("approval rejects unrelated resource names", () => {
  assert.throws(() => deploymentApproval(manifest(api), manifest(api), { ...target, resource_name: "other" }, "prod_edit_env"), /原 Deployment/);
});
test("approval rejects multiple changed containers", () => {
  assert.throws(() => deploymentApproval(manifest(api, worker), manifest({ ...api, resources }, { ...worker, resources }), target, "prod_edit_compute"), /一个现有容器/);
});
test("approval rejects changes limited to new containers", () => {
  assert.throws(() => deploymentApproval(manifest(api), manifest(api, { ...worker, resources }), target, "prod_edit_compute"), /一个现有容器/);
});
const policy = (decision = "allow", expires_at = null) => ({ decision, expires_at, policy_id: 1, policy_name: "team" });
const permissions = (namespace, actions, is_cluster_admin = false) => ({
  permissions: ["cluster:read"], is_cluster_admin, namespaces: { [namespace]: { namespace, actions } },
});
test("global permissions require an exact code", () => {
  assert.equal(hasGlobalPermission(undefined, "cluster:read"), false);
  assert.equal(hasGlobalPermission(permissions("team", {}), "cluster:read"), true);
  assert.equal(hasGlobalPermission(permissions("team", {}), "cluster"), false);
});
test("namespace decisions default to deny", () => {
  assert.equal(getActionDecision(permissions("team", {}), "other", "resource:read").decision, "deny");
  assert.equal(getActionDecision(permissions("team", {}), "team", "resource:read").decision, "deny");
});
test("expired and invalid temporary grants fail closed", () => {
  for (const expiry of ["2000-01-01", "invalid"]) {
    assert.equal(getActionDecision(permissions("team", { "resource:read": policy("allow", expiry) }), "team", "resource:read").decision, "deny");
  }
});
test("system namespaces only permit admin read and logs", () => {
  const actions = { "resource:read": policy(), "resource:exec": policy() };
  assert.equal(getActionDecision(permissions("kube-system", actions), "kube-system", "resource:read").decision, "deny");
  assert.equal(getActionDecision(permissions("kube-system", actions, true), "kube-system", "resource:read").decision, "allow");
  assert.equal(getActionDecision(permissions("kube-system", actions, true), "kube-system", "resource:exec").decision, "deny");
});
test("YAML requires both apply and kind grants", () => {
  const allowed = permissions("team", { "cluster:yaml_apply": policy(), "resource:service_write": policy() });
  assert.equal(canApplyKind(allowed, "team", "Service"), true);
  assert.equal(canApplyKind(allowed, "team", "Secret"), false);
  assert.equal(canApplyKind(allowed, "team", "Unknown"), false);
});
test("deployment YAML conditionally permits compute approval", () => {
  const actions = Object.fromEntries(["edit_workload_spec", "edit_env", "scale", "restart", "pvc_mount"].map((code) => [`resource:${code}`, policy()]));
  actions["resource:edit_compute"] = policy("approve");
  actions["cluster:yaml_apply"] = policy();
  assert.equal(canApplyKind(permissions("team", actions), "team", "Deployment"), false);
  assert.equal(canApplyKind(permissions("team", actions), "team", "Deployment", true), true);
});

import { isAdminPath, legacyRoutes, matchesPage, workbench, administration } from "../src/lib/navigation.ts";
import { groupPermissions, matchesSearch, ticketQuery } from "../src/lib/workspace.ts";

test("navigation isolates admin paths and matches route segment boundaries", () => {
  assert.equal(isAdminPath("/"), false);
  assert.equal(isAdminPath("/administer"), false);
  assert.equal(isAdminPath("/admin/iam/users"), true);
  assert.equal(workbench.length, 5);
  assert.equal(administration.length, 2);
  assert.ok(workbench.every(group => group.items.every(item => !isAdminPath(item.href))));
  assert.ok(administration.every(group => group.items.every(item => isAdminPath(item.href))));
  assert.equal(matchesPage("/apps/test", "/apps"), true);
  assert.equal(matchesPage("/apps/test", "/"), false);
});

test("every legacy route has a canonical destination", () => {
  assert.deepEqual(legacyRoutes, {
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
  });
});

test("permission grouping preserves actions and handles legacy code prefixes", () => {
  const first = { code: "pod:read", resource_domain: "集群", resource_type: "Pod" };
  const second = { code: "pod:delete", resource_domain: "集群", resource_type: "Pod" };
  const legacy = { code: "release:approve", group_label: "应用交付" };
  assert.deepEqual([...groupPermissions([first, second, legacy])], [
    ["集群 / Pod", [first, second]], ["应用交付 / release", [legacy]],
  ]);
});

test("ticket filters preserve selected scope and URL-encode search", () => {
  const query = new URLSearchParams(ticketQuery("created_by_me", "k8s_change", "pending", "  扩容 & prod  "));
  assert.deepEqual(Object.fromEntries(query), { scope: "created_by_me", category: "k8s_change", status: "pending", q: "扩容 & prod" });
  assert.equal(ticketQuery("pending_mine", "", "", " "), "scope=pending_mine");
  assert.equal(matchesSearch(" PROD ", undefined, "生产 Prod"), true);
  assert.equal(matchesSearch("dev", "prod"), false);
});

import { groupSourceLabel, permissionSources, tokenStatus } from "../src/lib/iam.ts";

test("IAM administration links include groups and tokens in order", () => {
  assert.deepEqual(administration[0].items.map(item => item.href), [
    "/admin/iam/users", "/admin/iam/groups", "/admin/iam/tokens", "/admin/iam/sources",
    "/admin/iam/roles", "/admin/iam/permissions", "/admin/iam/bindings",
  ]);
});

test("group source labels handle directory and legacy sources", () => {
  assert.deepEqual(["local", "ldap", "oa_sync", "oidc", "partner", ""].map(groupSourceLabel),
    ["本地", "LDAP", "OA", "OIDC", "partner", "本地"]);
});

test("token status checks expiry boundaries and gives revocation precedence", () => {
  const now = Date.parse("2026-12-24T00:00:00Z");
  assert.equal(tokenStatus({ expires_at: "2026-12-25T00:00:00Z" }, now), "有效");
  assert.equal(tokenStatus({ expires_at: "2026-12-24T00:00:00Z" }, now), "已过期");
  assert.equal(tokenStatus({ expires_at: "2026-12-23T00:00:00Z", revoked_at: "2026-12-23T00:00:00Z" }, now), "已吊销");
});

test("permission badges map nested and entry-level inheritance and deduplicate", () => {
  assert.deepEqual(permissionSources([
    { subject_type: "user", inherited_from: "direct" },
    { subject_type: "group", subject_id: "2", inherited_from: "group:ops" },
    { subject_type: "team", subject_id: "platform" },
  ]), ["直绑", "继承自组: ops", "继承自团队: platform"]);
  assert.deepEqual(permissionSources([], ["group:ops", "team:platform", "group:ops"]),
    ["继承自组: ops", "继承自团队: platform"]);
  assert.deepEqual(permissionSources([]), ["直绑"]);
});

import {
  EMPTY_SOURCE_CONFIG,
  IDENTITY_SOURCE_KINDS,
  buildLdapUrl,
  buildSourceConfigPayload,
} from "../src/lib/identitySources.ts";

test("identity source catalog exposes all four quick-connect source types", () => {
  assert.deepEqual(IDENTITY_SOURCE_KINDS.map((item) => item.kind), ["ldap", "oa_sync", "oidc", "local"]);
});

test("buildLdapUrl composes protocol, host, port, and respects explicit URLs", () => {
  assert.equal(buildLdapUrl("", "636", true), "");
  assert.equal(buildLdapUrl("ldap.corp.example.com", "", true), "ldaps://ldap.corp.example.com:636");
  assert.equal(buildLdapUrl("ldap.corp.example.com", "389", false), "ldap://ldap.corp.example.com:389");
  assert.equal(buildLdapUrl("ldaps://ad.example.com:636", "389", false), "ldaps://ad.example.com:636");
});

test("buildSourceConfigPayload emits dedicated fields per identity source kind", () => {
  assert.equal(buildSourceConfigPayload("local", EMPTY_SOURCE_CONFIG, ""), undefined);
  assert.deepEqual(
    buildSourceConfigPayload(
      "ldap",
      {
        ...EMPTY_SOURCE_CONFIG,
        host: "ad.example.com",
        port: "636",
        use_tls: true,
        bind_dn: "cn=admin,dc=example,dc=com",
        password: "secret",
        base_dn: "ou=users,dc=example,dc=com",
        user_filter: "(&(objectClass=person)(uid=%s))",
        user_dn_template: "uid=%s,ou=users,dc=example,dc=com",
      },
      "",
    ),
    {
      url: "ldaps://ad.example.com:636",
      host: "ad.example.com",
      port: "636",
      use_tls: true,
      bind_dn: "cn=admin,dc=example,dc=com",
      password: "secret",
      base_dn: "ou=users,dc=example,dc=com",
      user_filter: "(&(objectClass=person)(uid=%s))",
      user_dn_template: "uid=%s,ou=users,dc=example,dc=com",
    },
  );
  assert.deepEqual(
    buildSourceConfigPayload(
      "oa_sync",
      { ...EMPTY_SOURCE_CONFIG, provider: "feishu", sync_url: "https://open.feishu.cn/scim/v2/Users", token: "tok" },
      "",
    ),
    {
      provider: "feishu",
      url: "https://open.feishu.cn/scim/v2/Users",
      sync_url: "https://open.feishu.cn/scim/v2/Users",
      token: "tok",
    },
  );
  assert.deepEqual(
    buildSourceConfigPayload(
      "oidc",
      {
        ...EMPTY_SOURCE_CONFIG,
        issuer_url: "https://sso.example.com",
        client_id: "kd-web",
        client_secret: "sec",
        scopes: "openid profile email",
      },
      "https://kd.example.com/api/v1/auth/oidc/3/callback",
    ),
    {
      url: "https://sso.example.com",
      issuer_url: "https://sso.example.com",
      client_id: "kd-web",
      client_secret: "sec",
      scopes: ["openid", "profile", "email"],
      redirect_uri: "https://kd.example.com/api/v1/auth/oidc/3/callback",
    },
  );
});
