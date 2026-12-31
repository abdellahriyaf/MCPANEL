# Agent C (2026-12-28)
- Done: review of A and B off-server (amd64). go vet, go test, race tests (run in parts), eslint, vitest (98), npm audit and build passed. Each of A's five fix tests fails when its fix is switched off. No blocking bug found.
- Done: `scripts/test-servers.sh` (vanilla 1.12.2, 1.16.5, 1.20.1, 1.21.1, 1.21.11, newest). Dry-run with stand-ins only; Owner ran it on the ARM server: all six PASS.
- Done: pre-generation spike PASS on the ARM server (Fabric 1.20.1 + Chunky, radius 500, 2 cores, seed 12345): 4225 chunks in 258 s (about 16 chunks/s), world 6 to 69 MB (about 15 KB per chunk), "Can't keep up" once. Overworld only, no other mods.
- Waiting: owner reads docs/UI-AUDIT.md (Phase 1 gate).
- Not done: screens not looked at in a browser (no browser here).
- For A: rebuild web/dist and add u118 install/rollback scripts; cloud restore should return leftOut. While an upload runs, manual backup and restore are refused: say so in the UI/notes. Add the above to HANDOFF.md.
- For B: after Reconnect, mark the gap in the live log (optional).

# Agent C (2026-12-29, u119 check)
- Done: go vet, go test, race tests for cloud/sign-out/locking, ARM64 cross-build, eslint, vitest (99) passed. Rebuilt web/dist matches the shipped one. u119 scripts read, not run. No blocking bug.
- The "For A" and left-out items above are done.
- Waiting: owner installs u119, tries it, reads docs/UI-AUDIT.md.

# Agent C (2026-12-30, Phase 2)
- Owner installed u121 and passed his click test (HANDOFF/RELEASE-NOTES still say not installed; A to update).
- Checks on u121: go vet, go test, eslint, vitest, build passed; shipped web/dist matches. Unknown versions are covered by mcversion tests. Phone layout not viewed here.
- Added (owner approved a robot player): backend/internal/compat/live_test.go, scripts/item-bot.js, scripts/item-tests.sh. Uses mineflayer 4.39.1 and Node 22 kept in ~/mcpanel-testservers only; nothing added to the panel.
- Covers slot give (live) and slot edit (offline) on vanilla. Not potions, enchants, moves, or other loaders. Robot tops out at 26.1, so 26.4.1 stays unverified.
- Run by the owner, see RESULT below.
- RESULT (owner ran it on the ARM server): item test PASS on 1.12.2, 1.16.5, 1.20.1, 1.21.1, 1.21.11, 26.1.2. Table: docs/COMPATIBILITY-RESULTS.md.
- Owner approved Fabric, Paper, Forge, NeoForge, Quilt runs. item-tests.sh extended (LOADERS).
- Result: 31 PASS, 0 FAIL, 5 skipped (no such server, or NeoForge 1.20.1 not scripted). See docs/COMPATIBILITY-RESULTS.md.
- Next for C: potions, enchants, moving items, ender chest, boxes (owner go-ahead needed).

# Agent C (2026-12-31, review of u125 and trash code, commit 1531da6)
- Passed: go vet, go test (Go 1.22, restic 0.16.4, amd64), eslint, vitest (105), build; rebuilt web/dist matches the committed one.
- No blocking bug in Trash.svelte, api/trash.go or expired(). Owner installed u125: all good.
- Checked on the server: the service may write to /srv/minecraft, and .mcpanel-trash there is private.
- Limit found (reproduced in a test, does NOT affect this server): if ReadWritePaths lists only the server folder, moving to the trash fails ("invalid cross-device link"); nothing is lost.
- Not tried: race tests, ARM64 test run.
- Not approved yet: (1) Backups note: safety copies are cleared at the first normal backup after 30 days; (2) deploy/mcpanel.service.example and INSTALLATION.md: allow the folder above the server.
- Minor, no change planned: the hourly purge and "Delete forever" hold the trash lock while removing large folders.
