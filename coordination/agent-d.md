# Agent D (2026-12-31, Update 126, based on dev 5e665b7)
- Done: per-service cloud upload switches (api/cloud_off.go, cloud-off.json in the data folder, POST /api/cloud/enabled, Cloud.svelte), tests, install/rollback scripts, rebuilt screen files.
- Passed (amd64): go vet, go test, race test for Cloud tests, eslint, vitest (107), build.
- Not tried: real cloud accounts, real server, ARM64, browser look.
- Seen, not changed: cloudRead treats a read error as "nothing connected"; cloudSave and the sign-in callback can overwrite each other.

# Agent D (2027-01-01, Phase 1 release, based on dev 992137c)
- Done: `scripts/install.sh`, `rollback.sh`, `release-lib.sh`, `test-release.sh`; `deploy/mcpanel.service.example`; `docs/INSTALLATION.md`, `docs/RESTIC.md`; Backups note; `web/dist` rebuilt. Deleted: `backend/internal/web/dist/assets/index-Cxfpa5FD.js`.
- For B (already done, please note): the plan and D's task include the Backups note, so D changed that one sentence in `frontend/src/lib/Backups.svelte`.
- **For A, Phase 2 (not fixed):** in `api/cloud.go` the upload goroutine clears `cloudState.Running` before it writes the audit line and `cloud.last`. Write them first, or clear Running last, so "not running" means fully finished and a new upload cannot start in that gap.
- Checks (Linux amd64, Go 1.22.2, Node 22, restic 0.16.4, normal user for Go): `gofmt -l` clean; `go vet ./...` and `go test ./...` passed; race tests passed for `auth`, `store` and all 153 `api` tests (run in parts); `npm ci`, eslint, vitest (22 files, 109 tests), `npm audit --omit=dev` (0), build passed; shellcheck on the scripts; `test-release.sh` 83 checks passed; real u126 -> u127 install, both rollbacks and a broken new build behaved correctly (systemctl was a stand-in).
- NOT run: ARM64, real systemd, real server, browser or phone, real cloud accounts. `setfacl` line in INSTALLATION.md not tried.

## Phase 1 close
- A: per-service history (survives restart, failed or skipped keeps last success, no tokens or raw errors, no "done" when nothing sent), fixes C, D, E, I, J: present with tests.
- B: one line per service: present with tests. Phone layout checked by code only.
- C: one service failing, one off, restart, disconnect/reconnect and each fix are covered by tests; review found no blocking bug.
- D: done (above). Phase 1 is complete; owner's install and click test are still to come.
