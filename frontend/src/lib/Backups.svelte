<script>
  import Cloud from './Cloud.svelte';
  import { api, formatSize } from '../api.js';
  import Confirm from './Confirm.svelte';
  import Commands from './Commands.svelte';
  export let inst; export let canOperate; export let canConfig;
  let list = [], err = '', msg = '', loading = true, busy = false, ask = null, sim = false, limit = null, leftOut = [];
  async function load() {
    loading = true; err = '';
    try { const r = await api('GET', `/api/instances/${inst.id}/backups`); list = r.backups; sim = r.simulated; limit = r.limit || r.keep || 7; }
    catch (e) { err = e.message; } finally { loading = false; }
  }
  async function saveLimit() {
    err = ''; msg = '';
    try { await api('PUT', `/api/instances/${inst.id}/backups/keep`, { keep: Number(limit) }); msg = `Saved. After the next backup, only the newest ${Number(limit)} are kept.`; }
    catch (e) { err = e.message; }
  }
  async function create() {
    busy = true; err = ''; msg = '';
    try { const r = await api('POST', `/api/instances/${inst.id}/backups`, {});
      msg = 'Backup created.' + (r.serverWasRunning ? ' The server was running, so very recent changes may be missing.' : ''); await load(); }
    catch (e) { err = e.message; } finally { busy = false; }
  }
  async function doAsk() {
    const a = ask; ask = null; busy = true; err = ''; msg = ''; leftOut = [];
    try {
      if (a.kind === 'restore') { const r = await api('POST', `/api/instances/${inst.id}/backups/restore`, { name: a.id, confirm: true }); msg = `Restored. Your previous state was saved as ${r.safetyBackup}.`; leftOut = r.leftOut || []; }
      else { await api('DELETE', `/api/instances/${inst.id}/backups`, { name: a.id, confirm: true }); msg = 'Backup deleted.'; }
      await load();
    } catch (e) { err = e.message; } finally { busy = false; }
  }
  $: id = inst.id;
  $: id, (ask = null, leftOut = [], msg = '', limit = null, load());
</script>
<div class="page-head"><div><h1>Backups</h1><p class="page-sub">Encrypted Restic snapshots. Stop the server to restore.</p></div>
  <button class="mc-btn mc-btn-primary" on:click={create} disabled={!canOperate || busy}>{busy ? 'Working…' : '+ Create backup now'}</button></div>
{#if sim}<div class="banner">Simulated server files (development fixture).</div>{/if}
{#if err}<div class="err" role="alert">{err}</div>{/if}{#if msg}<div class="ok" role="status">{msg}</div>{/if}
{#if leftOut.length}<div class="banner" role="status">These shortcuts pointed outside the server folder, so they were not restored:
  <ul>{#each leftOut as path}<li>{path}</li>{/each}</ul></div>{/if}
{#if canConfig}<div class="card"><label for="keep">Most backups to keep (1 to 200)</label> <input id="keep" type="number" min="1" max="200" bind:value={limit} disabled={limit === null && (loading || !!err)}> <button disabled={!limit} on:click={saveLimit}>Save limit</button>
  {#if limit === null && !loading}<p class="mute" role="status">Couldn’t load this setting.</p>{/if}
  <p class="mute">Older backups are removed after the next backup. Safety copies made before a restore or mod install don’t count toward this limit. Those older than 30 days are cleared at the first normal backup after that.</p></div>{/if}
<div class="mc-card table-wrap"><table class="mc-table stack-sm"><thead><tr><th>Snapshot</th><th>Size</th><th>Timestamp</th><th class="right">Actions</th></tr></thead><tbody>
  {#each list as b}<tr><td data-label="Snapshot" class="font-mono text-accent">{b.name}</td><td data-label="Size">{formatSize(b.size)}</td><td data-label="Time">{b.time ? new Date(b.time).toLocaleString() : '—'}</td><td data-label="Actions" class="right"><span class="row-actions">
    {#if canConfig}<a class="mc-btn xs" href={`/api/instances/${inst.id}/backups/${b.id || b.name}/download`} download>Download</a>{/if}
    <button class="mc-btn xs" disabled={!canConfig || busy || inst.state !== 'inactive'} on:click={() => (ask = { kind: 'restore', id: b.id || b.name })}>Restore</button>
    <button class="mc-btn xs mc-btn-danger" disabled={!canConfig || busy} on:click={() => (ask = { kind: 'delete', id: b.id || b.name })}>Delete</button></span></td></tr>
  {:else}<tr><td colspan="4" class="mute">{loading ? 'Loading…' : 'No backups yet.'}</td></tr>{/each}
</tbody></table></div>
<Commands {inst} owner={canConfig} />
{#if ask}<Confirm title={ask.kind === 'restore' ? 'Restore this snapshot?' : 'Delete this snapshot?'}
  body={ask.kind === 'restore' ? 'Restic restores this snapshot after making a safety snapshot of the current stopped server directory.' : 'This snapshot will be forgotten and Restic may prune unreferenced data from the repository.'}
  action={ask.kind === 'restore' ? 'Restore' : 'Delete'} onYes={doAsk} onNo={() => (ask = null)} />{/if}

{#if canConfig}<Cloud {inst} />{/if}
