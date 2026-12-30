# mcpanel

See `DESCRIPTION.md`. Test version: try risky things on a spare server.

**Built with:** Go backend, Svelte 4 frontend (packed into the program), SQLite, systemd, Restic. Optional Fabric bridge (1.20.1) and MCP over SSH.

**Roles:** owner, staff, viewer.

## Build and check

Needs Linux, Go 1.22+, a C compiler, SQLite development files and Node 20+.

```sh
cd frontend && npm ci && npm run lint && npm test && npm run build
cd ../backend && go vet ./... && go test ./...
go build -o ../mcpanel ./cmd/mcpanel
```

Local demo with fake servers: `./mcpanel serve -dev`

## Documents

- `HANDOFF.md`: how we work, current state, what is next (start here)
- `RELEASE-NOTES.md`: what changed in each update
- `docs/REVIEW-TASKS.md`: older detailed review
- `docs/INSTALLATION.md`, `CONFIGURATION.md`, `SYSTEMD.md`, `SECURITY.md`, `RESTIC.md`
- `docs/VERSIONS.md`, `COMPATIBILITY.md`, `LIMITATIONS.md` (partly out of date, see task 25)
- `CONTRIBUTING.md`
- `docs/AGENT-PLAN.md`: the current three-phase plan
