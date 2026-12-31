# Contributing

## Change control

- The project is on GitHub (https://github.com/abdellahriyaf/MCPANEL). Start from `dev`. Agents never change `main` and never push.
- Changes are delivered as a TAR archive (no `.git`, no `node_modules`); the owner reviews and approves them.
- Keep changes small. Include tests and explain security effects and behaviour changes.
- Preserve the standard-library-only Go module policy. SQLite remains cgo against the host `libsqlite3`; new runtime dependencies require a written rationale and explicit owner approval.
- Never use real servers, production credentials, private keys, player data, or production backups for development or CI. Use synthetic fixtures or disposable test instances only.
- Do not add a terminal, root file editor, in-panel AI/chat, public MCP endpoint, arbitrary executable, user-facing RCON access (the panel uses RCON internally, on localhost, with fixed commands), or unrestricted file/process service.
- Do not commit Minecraft server JARs, mod/plugin binaries, credentials, Restic repositories, databases, logs, or personal player data.

## Required checks

Every delivery must pass these checks:

```sh
cd backend
GOPROXY=off GOFLAGS=-mod=mod go vet ./...
GOPROXY=off GOFLAGS=-mod=mod go test ./...
GOPROXY=off GOFLAGS=-mod=mod go test -race ./internal/api ./internal/auth ./internal/store
cd ../frontend
npm ci
npx eslint .
npx vitest run
npm audit --omit=dev
npm run build
```

The build must regenerate `backend/internal/web/dist` from the frontend source before a release binary is produced. If a check cannot run, say why and do not call the change verified. Server smoke tests (`scripts/compat-smoke.sh`) and real systemd/polkit, Fabric/Forge/Paper or ARM64 tests run only on disposable servers, after accepting the Minecraft EULA.

## Review expectations

Check authorization boundaries, path validation, argv-only process execution, CSP/CSRF/origin handling, token handling, concurrency, parser bounds, logs/audit redaction, and test coverage. Any profile marked `verified` must cite realistic/real fixture or server evidence for the exact OS, architecture, loader, Minecraft and Java versions. Never infer broad compatibility from one passing profile.

## Releases

Releases are pre-release until the owner approves a release process. Build natively on the target architecture using `make release`, inspect the output, run `sha256sum -c SHA256SUMS`, and keep the source archive and build report. Do not ship a stale binary or claim that a frontend bundle matches source unless it was rebuilt and checked in the same build.
