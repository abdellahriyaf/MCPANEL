# Provenance and review record

## Imported prototype

The source for this repository was imported from `mcpanel-final (2).zip` on 2026-12-20. The archive contained no Git history, signed release metadata, per-file authorship record, or reproducible source-to-binary statement. The original backend, Svelte frontend, Fabric mod, deployment examples, documentation, and tests therefore have **unknown individual origin**. The available design/review note is `CODE-REVIEW-mcpanel-prototype.md` (supplied separately with the import); it describes a 114-file prototype, but cannot establish which person or agent authored individual lines.

The initially shipped `dist/mcpanel-linux-amd64` did not reproduce from source in the independent review. It was treated as untrusted, removed from the release tree, and replaced with a binary built from this repository's Go source in the current sandbox. The current binary's embedded JavaScript still comes from the imported frontend bundle because npm package installation failed; see `REPORT.md`.

## Areas independently reviewed before this release work

The supplied independent review explicitly reported the following checks against the **imported prototype**, not against every change made afterward:

- `go vet ./...`, Go tests, and race tests for the API, auth, and store packages passed in the reviewer's environment.
- Frontend dependency installation, lint, 30 tests, and the production dependency audit passed in that environment.
- `go.mod` had no third-party Go modules; SQLite used cgo and the system `libsqlite3`.
- A project-wide pattern scan found no secrets or personal data; the reviewer reported only the Modrinth API/CDN as embedded external hosts.
- The reviewer inspected and called out the anchored console allowlist, fixed-argv process execution, exact-unit polkit example, proposal state machine, SSH-stdio MCP boundary, Modrinth SHA-512/host checks, browser security controls, filesystem limits, and Restic restore checks as sound baseline controls.
- The review found the imported binary was not reproducible from source and explicitly rejected it for release use.

Those findings are a historical review record. They are not a security certification and do not independently review the new F1–F4 fixes, profile detection/parsers, CI smoke script, release workflow, or frontend edits in this repository.

## Areas explicitly not reviewed by the independent reviewer

The review stated that it had not fully reviewed `fleet.go` instance create/update/delete beyond path checks, world switching, properties writing, Crafty migration, the NBT-to-inventory reader beyond limits, the health handler, Svelte components, most documentation, or actual Java mod runtime behavior. These remain open review areas unless a later review record is added.

## Changes in this repository

Git history begins with `29a381f chore: import prototype baseline`. Subsequent commits isolate the bridge listener, add trusted-proxy-aware login identity, retarget the Fabric mod, add server profiles and bounded parsers, add the compatibility smoke harness, tighten the bridge bind to literal loopback addresses, repair the smoke restore fixture, and add native release packaging. These commits provide a record of changes made in this repository; they do not authenticate the origin of imported source files.

All newly added profile definitions and parser fixtures are authored in this change series. The compatibility smoke script and workflow are authored in this change series but remain unexecuted against downloaded server software. The Fabric metadata and Java edits are changes to imported mod code and have not been compiled here. The current frontend source changes are recorded in Git, but they have not been compiled into the embedded JavaScript bundle because npm registry access failed with DNS `EAI_AGAIN`.

## Required future provenance

Every future contributor or agent must submit changes through a pull request. One designated integrator must review and merge each PR. Do not accept unattributed generated binaries, undocumented dependency changes, secrets, or commits that bypass the required checks. See `CONTRIBUTING.md` and `.github/pull_request_template.md`.
