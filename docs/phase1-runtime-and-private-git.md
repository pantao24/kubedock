# Phase 1 runtime persistence and private Git

Migration `000003_runtime_persistence.up.sql` adds `pipeline_runs`, `pipeline_steps`, `step_logs`, and `auth_sessions`. Run and step state are committed together. Log order is keyed by run, step, and sequence. Session lookups use a hash of the cookie, and startup removes expired sessions. The existing cookie and origin checks still apply. Without a database, runs, logs, and sessions live in memory.

Startup reloads persisted history and marks unfinished controller executions as failed with the reason `控制面重启中断`. Build Jobs retain their configured Kubernetes deadline and TTL. The new controller does not reconnect to previous Job watches. Snapshot updates compare and increment `kubedock_state.version`. The service retries transient errors using the same expected version. A competing update rejects stale snapshots until the service reloads current state.

Create a Git credential through `POST /api/v1/git-credentials` with either `token` or `ssh_private_key` and `known_hosts`. Supply trusted OpenSSH host entries in `known_hosts`. Configure a stable `KUBEDOCK_SECRET_KEY` of at least 32 bytes before persisting Git secrets. Bind the credential using `git_credential_id` in the application creation payload. The repository must match the credential host. Token checkout requires HTTPS on the same host and port. SSH checkout uses strict validation against the supplied host keys.

The Git checkout init container mounts a Job-owned Secret. The Kaniko container receives the resulting workspace. The CI service account needs Secret creation permission in the build namespace. Kubernetes garbage collection removes the Secret when the owner Job is deleted.
