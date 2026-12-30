# AI Minecraft Operations Agent: owner's brief (2026-12-23)

Status: DESIGN PROPOSED in [`AI-AGENT-DESIGN.md`](AI-AGENT-DESIGN.md) (2026-12-24); NOT BUILT; awaiting owner approval. Condensed from the owner's prompt. Server address and SSH details are
left out on purpose (see HANDOFF.local.md).

## Goal
An AI that manages, diagnoses, maintains and repairs the server itself, not one that only explains. It must save the
owner work, not create another project to manage.

## Gate
First deliverable is design only. No agent code until the owner approves the architecture and plan. Before designing:
read HANDOFF.md, repository, docs, security rules and release notes; check existing MCP; do not trust that documented
features exist; list conflicts with earlier decisions and propose updates to them.

## Capabilities
- Mods: scan, find incompatible/outdated/wrong versions and dependency problems, mod-caused crashes, mod/world-data
  conflicts, read/edit configs, install/update/remove with compatibility check and verification. Modrinth per existing rules.
- World and folders: world, region, player, entity data, mod configs, datapacks, dimensions, server config, backups.
  Find unusual files, corruption, excess storage; safe repairs.
- Player data: corruption, missing items, bad states, mod add/remove problems; backup and confirmation before risk.
- Regions: scan, find suspicious/corrupt regions and chunks, sizes; back up, regenerate or replace selected ones.
  Never casually delete or overwrite world data.
- Chunky: configure, start, stop, pause, resume, monitor, detect stalls, do not overload the server.
- Troubleshooting: logs, crash reports, TPS/MSPT, RAM, CPU, disk, entities/chunks; recommend and apply safe
  optimizations; explain finding, cause, change.

## Permissions (enforced by the backend, not by prompts)
- Automatic: all inspection, diagnostics, reports, safe Chunky operations, non-destructive maintenance.
- Controlled: mod changes, config edits, player-data repair, world changes, region regeneration, restores, anything
  affecting players or destroying data. Steps: explain, name exact files, make and verify backup, propose,
  owner approves, execute, verify, audit log.
- No root, no unrestricted shell or SSH, nothing outside the instance, no secrets in context/logs/results/repo,
  no public OpenCode API or MCP endpoint.

## One run
One request becomes one workflow ("investigate the crash and fix it"): plan, batch read-only checks, no repeated
reads or needless model calls, structured results instead of raw logs, keep context, survive interruption and
recover, try safe alternatives, stop only at real permission boundaries. One final report: problem, checks,
diagnosis and evidence, changes, files, backup status, verification, unresolved. Never claim unverified success.
Study how OpenCode handles sessions, parallel tools, context, model choice/fallback, tokens, timeouts, recovery.

## Interface
Agent has an on/off toggle; normal panel keeps working without it; both use one backend and permission system; agent
testable on its own. Compare A (assistant inside panel) and B (AI-first, panel optional): recommend one, list what
removing the panel would lose, and a safe migration. Do not delete or rewrite the panel.

## Architecture to investigate
OpenCode as the agent engine (if suitable), MCP, Minecraft tools, Modrinth, Chunky, Spark, world/region
maintenance, backups, secure file access, approvals, action log.

## Required design output
1 repository assessment, 2 architecture, 3 access/permissions, 4 tool catalogue with permission levels, 5 security
analysis, 6 one-run design, 7 token/latency analysis, 8 interface comparison, 9 small-phase roadmap with tests,
10 deployment plan. Mark each feature: exists / needs change / build.

## Working with the owner
He is not an experienced programmer: plain language, small steps, say what you need and what he will see. Explain
major decisions. Production changes only with his explicit approval; test server first; never touch the Crafty server.
