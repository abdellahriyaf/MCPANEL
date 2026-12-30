<script>
  import { onMount } from 'svelte';
  import { api } from '../api.js';
  let proposals = [], loading = true, error = '', message = '', busy = '';
  let codes = {}, warnings = {}, acknowledgements = {};
  async function load() {
    loading = true; error = '';
    try { const r = await api('GET', '/api/proposals'); proposals = r.proposals || []; }
    catch (e) { error = e.message; }
    finally { loading = false; }
  }
  async function decide(p, action) {
    busy = p.id; error = ''; message = '';
    const body = action === 'approve'
      ? { code: codes[p.id] || '', acknowledgePlayers: !!acknowledgements[p.id] }
      : {};
    try {
      await api('POST', `/api/proposals/${p.id}/${action}`, body);
      message = action === 'approve' ? `Approved and executed ${p.operation}.` : `Rejected ${p.operation}.`;
      warnings = { ...warnings }; delete warnings[p.id];
      await load();
    } catch (e) {
      error = e.message;
      if (e.code === 'players_online' || e.code === 'players_unknown') {
        warnings = { ...warnings, [p.id]: { code: e.code, message: e.message, online: e.data?.online || 0, players: e.data?.players || [] } };
      }
    } finally { busy = ''; }
  }
  onMount(load);
</script>
<h1>Claude (MCP) access</h1>
<div class="card">
  <p><b>Private SSH stdio transport.</b> The panel opens no network port for Claude. Configure an SSH key with a forced command (see <code>deploy/authorized_keys.example</code>).</p>
  <p>Read-only tools can list servers, inspect status and the number of players, count recent log events (no log text), list Restic snapshots and list mods. The <code>propose_action</code> tool can request only server start, stop or restart.</p>
  <p><b>Proposals never execute when submitted.</b> They remain pending for 15 minutes and require an authenticated owner, a fresh one-time code, and player-risk acknowledgement for stop/restart actions. The operation is revalidated at approval and marked executing before calling systemd to prevent replay.</p>
  <p class="mute">The current SSH forced-command example identifies proposals as <code>mcp-ssh</code>; use separate restricted keys and OS account isolation for distinct requester identities.</p>
  <button on:click={load} disabled={loading || !!busy}>Refresh proposals</button>
  {#if loading}<p class="spin">Loading proposals…</p>{:else if !proposals.length}<div class="empty">No proposals recorded.</div>{:else}
    {#each proposals as p}
      <div class="proposal">
        <div class="row"><b>{p.operation} · {p.target}</b><span class="pill">{p.status}</span></div>
        <p class="mute">Requested by {p.requester} · expires {new Date(p.expiresAt).toLocaleString()}</p>
        {#if p.result}<p>{p.result}</p>{/if}
        {#if p.status === 'pending'}
          <label for={`totp-${p.id}`}>Fresh six-digit authenticator code</label>
          <input id={`totp-${p.id}`} inputmode="numeric" autocomplete="one-time-code" maxlength="6" bind:value={codes[p.id]} />
          {#if warnings[p.id]}
            <div class="err" role="alert">
              <p>{warnings[p.id].message}</p>
              {#if warnings[p.id].players.length}<p>Reported online: {warnings[p.id].players.join(', ')}</p>{/if}
              {#if warnings[p.id].online}<p>Online count: {warnings[p.id].online}</p>{/if}
              <label><input type="checkbox" bind:checked={acknowledgements[p.id]} /> I have considered the player impact and explicitly acknowledge this risk.</label>
            </div>
          {/if}
          <div class="row"><button class="primary" disabled={!!busy || !/^\d{6}$/.test(codes[p.id] || '') || (warnings[p.id] && !acknowledgements[p.id])} on:click={() => decide(p, 'approve')}>{busy === p.id ? 'Working…' : 'Verify & approve'}</button><button disabled={!!busy} on:click={() => decide(p, 'reject')}>Reject</button></div>
        {/if}
      </div><hr>
    {/each}
  {/if}
  {#if error}<div class="err" role="alert">{error}</div>{/if}
  {#if message}<div class="ok" role="status">{message}</div>{/if}
</div>
