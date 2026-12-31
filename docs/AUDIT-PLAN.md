# Security audit fixes: APPROVED, use these (owner, 2026-12-31)

Owner accepted all findings. Scheduled in `docs/AGENT-PLAN.md`: C, D, E, I, J in Phase 1; F, G in Phase 2; A, B, H in Phase 3. This replaces the older order and "decide first" wording below.
Re-checked on dev b0d6e4a (2026-12-31): A, B, C, D, E, F still true. G, H, I, J not re-checked.

Note (2026-12-30): the owner reported item/inventory and Paper map bugs from real testing; they are listed in `HANDOFF.md` ("Owner-reported bugs") and should be planned before or alongside this audit, starting with item duplication.

Source: static audit of u119 given by the owner on 2026-12-30. Checked by reading the u121 code on the same day; nothing was run.
Fix = Agent A unless said. Review and tests = Agent C. Each step waits for the owner's go-ahead.

## Step 1: small fixes (confirmed)
- C: `logfile.go` checks a log, then opens it by name. Open once with `mc.OpenInside`.
- D: `cloud.go`/`oauth.go` save settings without one lock; a read error counts as "no settings". Add one lock, a unique temporary file, and fail on read errors.
- E: `account.go`/`users.go` write the whole user record back. Update only the changed fields.
- I: `packs.go`/`cfpack.go` ignore delete errors during rollback. Report the files left behind.
- J: some replies include raw file errors (`cleanup.go`, `ops.go`). Log them; answer in plain words.

## Step 2: server busy states
- F: `BackupServer` checks "stopped", then copies with no lock against starting. Lock per server, also for the MCP process.
- G (not checked): chunk export reads a world that may be changing. Require a stopped server.

## Step 3: separate servers (bigger; decide first)
- B (confirmed): all servers run as one Unix user. Give each its own user. Changes the live install, so try on the test server first. Never touch Crafty.
- A: roles cover every server. Add "which servers may this person use" (B makes the screen). Needed only if other people get logins.

## Later
- H: cloud keys are not encrypted on disk. See `docs/SECRET-STORAGE.md`.
