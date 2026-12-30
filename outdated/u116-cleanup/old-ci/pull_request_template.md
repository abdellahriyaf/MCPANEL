## Change summary

Describe the behavior changed and the work package this belongs to.

## Provenance

- Author/contributor (including agent, if applicable):
- Source files or external references used:
- Any generated code or binary artifacts:

## Security and compatibility review

- [ ] No new terminal, arbitrary command execution, root file editor, public MCP endpoint, or in-panel AI/chat.
- [ ] Existing CSP, CSRF/origin, secure-cookie, session, argv allowlist, polkit, proposal approval, and download integrity controls are preserved.
- [ ] No credentials, private data, server JARs, or player data are included.
- [ ] Version/loader behavior and unknown/Core fallback are documented.
- [ ] Parser input sizes, archive entry counts and unsafe paths are bounded where applicable.

## Tests

- [ ] `go vet ./...`
- [ ] `go test ./...`
- [ ] `go test -race ./internal/api ./internal/auth ./internal/store`
- [ ] `npx eslint .`
- [ ] `npx vitest run`
- [ ] `npm audit --omit=dev`
- [ ] Frontend bundle rebuilt and embedded assets checked
- [ ] Additional integration tests (list exact commands and environment)

List exact commands run and results. Mark unrun checks as **untested**, with a reason.

## Deployment impact and rollback

Describe config/schema changes, required operator actions, migration behavior, and rollback steps. State explicitly whether any real or disposable server was used.
