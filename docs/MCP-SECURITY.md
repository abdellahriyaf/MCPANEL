# MCP transport, read-only tools and owner approvals

## Transport boundary

The panel exposes no network `/mcp` endpoint. The intended private transport is MCP over stdio, launched by an SSH forced command. `deploy/authorized_keys.example` uses a fixed command and OpenSSH `restrict` to disable interactive shells, PTY, port forwarding and agent forwarding. Use a dedicated restricted OS account, a separately managed SSH key, and a reviewed `sshd_config`; the example key is a placeholder.

The MCP process loads the same panel config and SQLite state as the web service. It opens no listening socket. SSH provides transport authentication/encryption. Do not expose `mcp-stdio` as a general-purpose command to arbitrary local users.

## Tools and boundaries

The MCP tools are read-only for server list/status, players, logs, Restic snapshots and installed mods. `propose_action` accepts only:

- `server.start`
- `server.stop`
- `server.restart`

There is no shell, arbitrary command, RCON, file browser, direct world mutation, or unrestricted systemd tool. Submitting a proposal is not an execution path.

## Proposal lifecycle

Each proposal records a random ID, allowlisted operation, target server ID, typed empty parameter object for the supported actions, requester label, creation timestamp and 15-minute expiration. It is persisted as `pending` in SQLite. The MCP request never invokes systemd.

An authenticated user with the current `owner` role must open the MCP area in the panel and explicitly choose **Approve & execute** or **Reject**. On approval, the panel:

1. Revalidates the owner role and session.
2. Checks the pending status and expiration.
3. Revalidates operation and target against the allowlist and current server list.
4. Acquires the shared operation lock.
5. Atomically transitions `pending` to `executing`, preventing replay or duplicate approval.
6. Rechecks the owner session and systemd server state immediately before the fixed systemd action.
7. Stores the terminal result and audits proposal creation, rejection, expiration, approval and execution.

An interrupted process after the `executing` transition may leave a proposal in `executing`. It is not automatically replayed; an owner must inspect service state and the audit log. This is a deliberate fail-closed behavior.

## Identity limitation

The current SSH forced-command integration labels all MCP proposals as `mcp-ssh`; it does not yet plumb the actual public-key fingerprint or SSH principal into the proposal record. Use separate restricted OS accounts/keys and host-level logs when individual requester attribution matters. Do not treat the `mcp-ssh` label as a verified human identity.

## Owner responsibility

Do not approve a proposal unless its operation and target are expected. Keep the panel behind TLS, keep the SSH key private, and review audit events. There is no MCP route that bypasses the authenticated owner approval screen.
