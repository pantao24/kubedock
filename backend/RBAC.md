# Stage 1 RBAC and cluster console API

All paths below are relative to `/api/v1`. Use the existing authenticated session. The server derives the actor from that session. Errors have shape `{"error":"…"}`. An unauthenticated request gets 401, a policy denial gets 403 and invalid RBAC input gets 400.

## Frontend contract

| Method and path | Access | Request | Success |
| --- | --- | --- | --- |
| GET /rbac/catalog | Authenticated | — | 200 `{"permissions": Permission[]}` |
| GET /roles | Authenticated | — | 200 `{"roles": Role[]}` |
| POST /roles | org:manage | Role input | 201 Role |
| PUT /roles/{code} | org:manage | Role input with optional code | 200 Role |
| DELETE /roles/{code} | org:manage | — | 204 empty |
| PUT /members/{id}/role | org:manage | `{"role_code":"developer"}` | 200 existing TeamMember object with updated `role` |
| GET /clusters/{id}/permissions | Authenticated | — | 200 ClusterPermissionSummary |
| GET /clusters/{id}/grants | cluster:admin or org:manage | — | 200 `{"grants": Grant[]}` including expired grants |
| POST /clusters/{id}/grants | cluster:admin or org:manage | Grant input | 201 Grant |
| DELETE /clusters/{id}/grants/{grantId} | cluster:admin or org:manage | — | 204 empty |

```ts
type Timestamp = string // RFC 3339
type Permission = {
  code: string
  group: "apps" | "cluster_nonprod" | "cluster_prod" | "governance"
  group_label: string
  label: string
  description: string
}
type RoleInput = {
  code: string
  name: string
  description: string
  permissions: string[]
}
type Role = RoleInput & {
  is_builtin: boolean
  created_at: Timestamp
  updated_at: Timestamp
}
type GrantInput = {
  namespace: string
  subject_type: "member" | "team"
  subject_id: string // username or immutable team ID
  role_code: string
  reason: string
  ttl_hours?: number
  expires_at?: Timestamp | null
}
type Grant = Omit<GrantInput, "ttl_hours" | "expires_at"> & {
  id: number
  cluster_id: number
  cluster_name: string
  subject_name: string
  granted_by: string
  created_at: Timestamp
  expires_at: Timestamp | null
  expired: boolean
}
type ClusterPermissionSummary = {
  cluster_id: number
  cluster_name: string
  actor: string
  role_code: string
  role_name: string
  permissions: string[] // base role
  is_cluster_admin: boolean
  all_namespaces: boolean
  namespaces: Record<string, {
    namespace: string
    env_tier: "nonprod" | "prod" | "system"
    sources: ("admin" | "team" | "owner" | "project" | "grant")[]
    can_read: boolean
    can_logs: boolean
    can_exec: boolean
    can_edit_config: boolean
    can_workload_ops: boolean
    can_apply_delete: boolean
    expires_at: Timestamp | null
  }>
}
```

Role codes are immutable and match `^[a-z][a-z0-9_-]{1,31}$`. Send the full name, description and selected permission codes for edits. An explicit empty permission array removes all rights from a non-administrator role. The platform administrator must retain all 23 permissions. Built-ins, roles assigned to any member, and roles referenced by grants cannot be deleted. Revoke grant references first. Existing member creation takes `role` as before.

The grant path determines the cluster. Pass either a positive integer `ttl_hours` or a future `expires_at`. Omitting both creates an indefinite grant. A namespace's `expires_at` gives the earliest pending expiry. Refresh the summary then, since other sources can still provide access.

## Policy decisions

- Use the namespace capabilities for controls. Cluster administrators also have access to unlisted namespaces when `all_namespaces` is true. The live namespace list remains the source of actual namespace names. The summary can include configured namespaces before creation.
- Organization scope comes from primary or collaborating teams, primary or backup ownership, and an exact project code with applicable cluster bindings. A wildcard project scope alone gives no cluster namespace rights. A grant contributes the granted role's namespace permissions only. It cannot assign global administration or carry unrelated base privileges into a grant-only namespace.
- The production tier applies to production clusters, names beginning with `prod-`, or namespaces bound to a production app environment on that cluster. Production ConfigMap editing uses `cluster:prod:apply_delete`. Non-production ConfigMap editing uses `cluster:nonprod:edit_config`.
- System namespaces are read/log only for cluster admins and inaccessible to everyone else. The `default/kubernetes` Service cannot be applied or deleted. An explicit inaccessible namespace yields 403. An empty or `all` collection query returns filtered results. Cluster health and nodes stay visible.
- Exec tickets are single-use and checked again at consumption. Active terminals recheck every five seconds. SSE checks active log traffic every five seconds and idle connections every fifteen seconds. These periods bound the delay in observing revocations during a stream.
- The deployment client keeps the configured Kubernetes identity. Writes stamp the authenticated username and UTC operation time. The platform audit records authorization outcomes without request bodies, terminal input, log content or secret values.
- Stage 1 covers the cluster console, roles, grants and member role changes. App reads and creation check their catalog permissions and existing scope. The developer seed lacks `app:create`. Existing delivery, approval, and platform settings workflows retain their separate policy checks. The catalog alone does not enable those workflows for custom roles.

## Implementation and verification

All files are relative to `backend/`.

| Area | Created | Modified |
| --- | --- | --- |
| Policy and persistence | `internal/service/rbac.go`, `internal/service/rbac_test.go` | Under `internal/service/` — `auth.go`, `cluster_console.go`, `cluster_console_test.go`, `clusters.go`, `governance.go`, `integrations.go`, `kubedock.go`, `org_teams.go` |
| HTTP and streaming | `internal/handler/rbac.go`, `internal/handler/rbac_test.go` | Under `internal/handler/` — `auth.go`, `auth_test.go`, `cluster_stream.go`, `http.go` |
| Kubernetes | — | Under `internal/engine/cd/` — `cluster_ops.go`, `cluster_ops_test.go`, `cluster_stream_test.go`, `cluster_write.go`, `cluster_write_test.go` |
| API design and handoff | `RBAC.md` | — |

The existing service snapshot in `integrations.go` stores `roles`, `cluster_grants` and `last_grant_id`. A missing or empty role list loads the four built-ins. No PostgreSQL schema migration is needed.

The following commands ran in `/Users/pan/projects/kubedock/backend` using fake Kubernetes clients and in-process HTTP tests.

```sh
go test -count=1 -race -v ./internal/engine/cd/... -run 'Test.*Write|Test.*Stream|Test.*Operator'
# PASS, 3 tests, 1.689s

go test -count=1 -race -v ./internal/service/... -run 'Test.*RBAC|TestCluster'
# PASS, 10 tests, 1.865s

go test -count=1 -race ./... && go vet ./...
# Exit 0, 10 packages passed, 2 without tests, no vet diagnostics
```

The full race run passed for db (1.473s), engine/cd (1.465s), engine/ci (3.486s), engine/dag (1.434s), handler (1.744s), provider/gitwebhook (1.341s), provider/notify (1.368s), provider/registry (1.464s), service (4.659s) and template (1.331s). The cmd/server and internal/realtime packages had no test files. No live cluster or background server was used.
