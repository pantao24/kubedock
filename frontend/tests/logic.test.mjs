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
