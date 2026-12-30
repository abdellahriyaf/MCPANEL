# AI operations agent: design proposal (2026-12-24)

Status: DESIGN ONLY, awaiting owner approval. Nothing from this document is built yet.
This answers the brief in [`AI-AGENT-BRIEF.md`](AI-AGENT-BRIEF.md).

## 1. Repository assessment

What exists today (checked in the Update 61 tree):

| Piece | Status | Where |
|---|---|---|
| Go backend with roles, CSRF, confined paths, audit log, operation lock | exists | `backend/internal/api`, `mc`, `audit`, `store` |
| Power control through named systemd units only | exists | `backend/internal/svc` |
| Modrinth search, install, update, remove, SHA-512 verify, pre-install backup, automatic required dependencies | exists (auto dependencies new in Update 62) | `api/ops.go`, `api/modupdates.go`, `internal/modrinth` |
| Crash hints from crash-reports and logs | exists (new in Update 62) | `api/crash.go` |
| Restic backups and restore, schedules, alerts, map, files, inventory | exists | `internal/api`, `internal/restic` |
| MCP over private SSH stdio: read-only tools plus three power proposals | exists | `api/mcpstdio.go`, `api/proposals.go`, `docs/MCP-SECURITY.md` |
| OpenCode-style agent loop, internal tool calling, agent UI | does not exist | build |
| Chunky / Spark integration | does not exist | build later, optional |
| Typed actions beyond power proposals | does not exist | build |

Conflicts with earlier decisions that need the owner's approval:

1. `docs/LIMITATIONS.md` says there is no in-panel AI chat. The brief changes that; approve updating the line.
2. Existing MCP proposals allow only `server.start`, `server.stop`, `server.restart`. The brief wants more controlled
   actions (mods, config, worlds). We propose adding new typed proposal types instead of opening a shell.
3. The brief mentions Chunky and Spark. Neither is installed by the panel. The agent must detect them on a server and
   treat installing them as a normal, approved mod change.

## 2. Architecture

Recommended: **Option A, an assistant inside the panel**, built on the same backend and permission checks.

- A new Go package `internal/agent` holds the agent runner, tool definitions and prompts.
- The panel runs the runner as a short-lived child process (OpenCode engine or a small internal loop) with no network
  listener, a per-run temporary folder and a minimal environment. Only the model endpoint is reachable.
- All tools call Go functions in the backend, not shell commands and not HTTP loopback. They reuse the same
  confinement, validation and audit code as the web UI.
- Runs and their steps are stored in SQLite (new tables, additive migration): request, plan, tool calls, results,
  approvals, final report. The panel shows them in a new **Assistant** page behind an owner toggle.
- Controlled actions are persisted as typed **agent proposals**. The owner approves them in the panel, exactly like
  the existing MCP proposals. Approval executes through existing handlers, with fresh state checks.
- The existing MCP endpoint stays private and read-only plus power proposals. It is not reused as the agent's network
  transport and nothing new listens publicly.

Why not Option B (AI-first, panel optional): every safety rule lives in the panel backend; removing the panel would
lose approval screens, audit visibility, schedules, map/files UI and the owner's normal controls, and would mean
building a second operations product. The brief also says not to rewrite the panel.

## 3. Access and permissions

Enforced in the backend, never in prompts:

| Level | Examples | Rule |
|---|---|---|
| Automatic | read status, logs, crash hints, disk/region scans, mod compatibility report, TPS/memory summaries, Chunky status/pause/resume if Chunky is already installed | no approval; still audited |
| Controlled | install/update/remove mod, edit allowlisted config, edit a config file, repair player data, regenerate/replace chunks, restore backup, change server settings | owner sees exact files, change and reason; verified backup first; approve; execute; verify; audit |
| Forbidden | root, shell, arbitrary SSH, tasks outside instance folders, reading secrets/tokens/passwords, public listeners, touching the Crafty server | refused by the tool layer |

The agent runs with the panel user's rights. It cannot do more than the owner could do in the UI. Secrets (model key,
Restic password, bridge token, bot tokens) are never returned by any tool and never placed in prompts or logs.

## 4. Tool catalogue (first version)

| Tool | Level | Exists? |
|---|---|---|
| `list_servers`, `server_status`, `health`, `live_perf`, `history` | automatic | exists as backend functions |
| `read_logs`, `crash_report` | automatic | exists (`TailLog`, `api/crash.go` analyzer) |
| `list_mods`, `mod_updates`, `mod_search` | automatic | exists |
| `mod_install`, `mod_update`, `mod_remove`, `mod_toggle` | controlled | exists as owner endpoints; wrap as proposals |
| `read_server_properties` | automatic | exists |
| `write_server_properties` | controlled | exists for safe keys; keep the same allowlist |
| `read_file`, `list_files` | automatic | exists; same size limits, no secrets filter bypass |
| `write_file` | controlled | exists; backup, diff shown before approval |
| `backup_list`, `backup_create` | automatic create / controlled restore | exists |
| `regions_scan`, `chunks_summary` | automatic | build (read-only region header scan; export already exists) |
| `region_backup`, `region_regenerate`, `region_replace` | controlled | build in phase 2 |
| `player_data_scan`, `player_data_fix` | automatic scan / controlled fix | build in phase 2 |
| `chunky_status`, `chunky_start/stop/pause/resume` | automatic once Chunky is installed; start/stop rate-limited | build in phase 3 |
| `propose_action`, `execute_approved` | controlled | exists for power; extend typed list |

No tool accepts raw commands. Console commands remain the existing allowlist.

## 5. Security analysis

- Prompt injection from logs, mod descriptions or file contents is untrusted text. It cannot raise permissions: every
  controlled call becomes a typed proposal checked by Go code and approved by the owner.
- Approval binds to the exact action (type, server, files, hashes/diff, expiry). Changed state or files invalidate it.
- Safe repairs are limited to verified patterns (for example removing a single corrupt region after a new backup);
  anything else stops and asks the owner.
- Operation lock prevents the agent, web UI and schedules from mutating the same server at once.
- Audit records include run ID, requester, tool, target and result without secret values.
- Token and cost limits per run, wall-clock timeout, maximum tool calls and a kill switch.
- If the model endpoint is unreachable the panel keeps working; the agent toggle is off by default.

## 6. One-run design

1. Owner request creates a run with a budget and the server id.
2. Runner plans, then batches read-only tool calls in parallel where independent. Results are structured (counts,
   findings, short excerpts), not whole logs.
3. On a risky step it creates a proposal with a plain-language explanation, exact files and backup plan, then stops.
4. After approval the run resumes, executes that one step, verifies the result (status, new log lines, crash hints)
   and records evidence.
5. Checkpoints after every step; a panel restart resumes from the last completed step and never repeats an executed
   mutation.
6. Final report: problem, checks, diagnosis with evidence, changes, files, backup status, verification, unresolved
   items. Unverified results are marked as not checked.

## 7. Token and latency

- Model sees compact tool schemas and structured summaries; log text is searched locally with patterns first and
  only short excerpts enter context.
- Caching avoids repeated reads during one run; a "server snapshot" is fetched once and refreshed only when state
  changes.
- Per-run caps: e.g. 12 model turns, 30 tool calls, 10 MB of tool output, 10 minutes. Hitting a cap ends with a
  partial report instead of looping.
- Small local models may suffice for read-only triage; controlled steps use the same loop with no extra model calls
  for deterministic validation.

## 8. Interface comparison

| | A: assistant inside panel (recommended) | B: AI-first, panel optional |
|---|---|---|
| Safety reuse | direct reuse of backend checks and approvals | needs a second permission and UI layer |
| Owner visibility | run history, proposals, audit beside existing pages | separate surface, easy to miss |
| Migration risk | low, new page behind toggle | high, replaces daily controls |
| Offline use | panel fully works without agent/model | degrades to unusable if model/service is down |

Removing the panel would lose approvals, audit browsing, schedules, alerts, backups, map, files, inventory and
power controls. If headless use is ever wanted, an optional `mcpanel agent` CLI can later call the same runner and
print the same proposals; it would not replace the panel.

## 9. Phased roadmap with tests

- **Phase 0 (approval):** owner approves this design and the conflict changes above. No code.
- **Phase 1 read-only diagnosis:** `internal/agent` tool registry over existing backend functions; `Assistant` page
  with on/off toggle; run log; crash, mod and health triage without any mutation. Tests: tool permission matrix,
  no-secret-leak tests, fake model loop, timeout/cancel, existing API tests unchanged.
- **Phase 2 controlled actions:** typed agent proposals for mods and config/files using existing handlers; diff and
  backup check before approval; execute/verify. Tests: proposal cannot be replayed, forged target, expired, changed
  file hash, viewer cannot approve; rollback on failed apply.
- **Phase 3 maintenance:** region scan and safe region repair, player data scan/fix, optional Chunky tools, Spark
  summary if detected. Tests with synthetic region/NBT fixtures; every destructive step requires proposal and backup.
- **Phase 4 optional scheduler:** scheduled diagnosis runs (for example nightly health report) with alerts, off by
  default; tests for quiet hours, caps and no concurrent runs.

## 10. Deployment plan

- Same binary, new subcommand or in-process runner; one additive SQLite migration; no new open port.
- Model provider key in a root-owned, panel-readable file referenced by config (e.g. `agentApiKeyFile`), never in the
  repository or API responses; agent enabled only when configured and the owner switch is on.
- Rollout on the test server `/srv/minecraft/main` first; never the Crafty server on port 25565.
- Back up the old binary, deploy, run `go test ./internal/agent ./internal/api`, try read-only runs first, then one
  backed-up controlled change (for example installing a required dependency or editing `motd`).
- Rollback: turn the toggle off or install the previous binary; agent tables are additive and can stay.

## Decisions needed from the owner

1. Approve Option A and the three conflict changes in section 1.
2. Choose the model provider and where its key will be stored.
3. Approve Phase 1 only, or Phase 1 and 2 together.
