import test from "node:test";
import assert from "node:assert/strict";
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
