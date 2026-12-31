# Agent D (2026-12-31, Update 126, based on dev 5e665b7)
- Done: per-service cloud upload switches (api/cloud_off.go, cloud-off.json in the data folder, POST /api/cloud/enabled, Cloud.svelte), tests, install/rollback scripts, rebuilt screen files.
- Passed (amd64): go vet, go test, race test for Cloud tests, eslint, vitest (107), build.
- Not tried: real cloud accounts, real server, ARM64, browser look.
- Seen, not changed: cloudRead treats a read error as "nothing connected"; cloudSave and the sign-in callback can overwrite each other.
