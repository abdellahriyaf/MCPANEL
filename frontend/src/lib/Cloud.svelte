<script>
  import { onDestroy } from 'svelte';
  import { api } from '../api.js';
  import Confirm from './Confirm.svelte';
  import Progress from './Progress.svelte';
  export let inst = null;
  const services = [
    ['google', 'Google Drive', {}],
    ['mega', 'MEGA', { user: 'Email', pass: 'Password' }],
    ['dropbox', 'Dropbox', {}],
    ['b2', 'Backblaze B2', { account: 'Key ID', key: 'Application key' }]
  ];
  const hints = {
    google: 'In Google Cloud, enable the Google Drive API, create a Web application OAuth client, and add the redirect address above as an authorized redirect URI.',
    dropbox: 'At dropbox.com/developers/apps create a Scoped access app (Full Dropbox or App folder), add the redirect address above under OAuth2 redirect URIs, and enable account_info.read, files.content.read, files.content.write, files.metadata.write and sharing.write under Permissions.',
    mega: 'Use your MEGA email and password. Accounts with two-step verification may not be accepted by rclone.',
    b2: 'Use a Backblaze B2 Application Key. The panel creates or uses a bucket named mcpanel-backup; the key needs list, read and write access (a key limited to a bucket must allow mcpanel-backup).'
  };
  const nameOf = (id) => services.find((s) => s[0] === id)?.[1] || id;
  const fmt = (t) => (t ? new Date(t).toLocaleString() : '');
  // Latest try for one service. A failed or skipped try never hides the last success.
  function tryState(st) {
    if (!st || !st.lastTry || !st.result) return null;
    if (st.result === 'ok') return { word: 'Done', tone: 'accent' };
    if (st.result === 'failed') return { word: 'Failed', tone: 'bad' };
    if (st.result === 'skipped') return { word: 'Skipped', tone: 'warn' };
    return null;
  }
  let appId = '', appSecret = '', info = null, pick = '', values = {}, err = '', ok = '', busy = false, ask = null, leave = '';
  async function load() { try { info = await api('GET', '/api/cloud'); } catch (e) { err = e.message; } }
  async function run(fn) { busy = true; err = ''; ok = ''; try { await fn(); await load(); } catch (e) { err = e.message; } finally { busy = false; } }
  function choose(id) { pick = id; values = {}; appId = ''; appSecret = ''; err = ''; ok = ''; }
  const save = () => run(async () => { await api('POST', '/api/cloud', { provider: pick, values }); values = {}; pick = ''; ok = 'Connected.'; });
  const remove = (provider) => run(() => api('POST', '/api/cloud', { provider, remove: true }));
  const setOn = (provider, enabled) => run(() => api('POST', '/api/cloud/enabled', { provider, enabled }));
  const upload = () => run(async () => { await api('POST', '/api/cloud/upload'); ok = 'Upload started.'; });
  const redirect = location.origin + '/oauth/cloud';
  const signIn = () => run(async () => {
    const r = await api('POST', '/api/cloud/oauth', { provider: pick, id: appId, secret: appSecret, origin: location.origin });
    location.assign(r.url);
  });
  async function doRestore() {
    const a = ask; ask = null;
    await run(async () => {
      await api('POST', `/api/instances/${inst.id}/backups/from-cloud`, { provider: a.provider, confirm: true });
      ok = `Restoring from ${nameOf(a.provider)}. Keep the server stopped until it finishes.`;
    });
  }
  $: off = info?.off || [];
  $: anyOn = !info?.switchError && info?.connected.some((c) => !off.includes(c));
  $: sid = inst?.id;
  $: sid, (ask = null);
  $: oauth = pick === 'google' || pick === 'dropbox';
  $: chosen = services.find((s) => s[0] === pick);
  $: active = info?.status.running || info?.status.restoring;
  const timer = setInterval(() => { if (!document.hidden && (info?.status.running || info?.status.restoring)) load(); }, 4000);
  onDestroy(() => clearInterval(timer));
  load();
</script>
<h2>Online backup</h2>
{#if err}<div class="err" role="alert">{err}</div>{/if}{#if ok}<div class="ok" role="status">{ok}</div>{/if}
<div class="card">
  <p class="mute">Your encrypted backups are copied to every connected service that is switched on, once a day or when you press the button. Keep a copy of the backup password file: without it the copies cannot be restored.</p>
  {#if info && !info.installed}<p class="err">Install rclone on the server first: sudo apt install -y rclone</p>{/if}
  <div class="row">{#each services as [id, label]}<button class:primary={pick === id} aria-pressed={pick === id} on:click={() => choose(id)}>{label}{info?.connected.includes(id) ? ' ✓' : ''}</button>{/each}</div>
  {#if oauth}
    <p>Sign in on the {chosen[1]} website. The first time, create your own app there and use this as its redirect address:</p><p><code>{redirect}</code></p>
    {#if hints[pick]}<p class="mute">{hints[pick]}</p>{/if}
    <p><label for="app-id">Client ID (only the first time)</label> <input id="app-id" autocomplete="off" bind:value={appId}></p>
    <p><label for="app-secret">Client secret (only the first time)</label> <input id="app-secret" type="password" autocomplete="off" bind:value={appSecret}></p>
    <button class="primary" disabled={busy || location.protocol !== 'https:'} on:click={signIn}>Connect with {chosen[1]}</button>
    {#if location.protocol !== 'https:'}<p class="err">This needs the panel's https:// address.</p>{/if}
    {#if info?.connected.includes(pick)}<button disabled={busy} on:click={() => (leave = pick)}>Disconnect</button>{/if}
  {:else if chosen}
    {#if hints[pick]}<p class="mute">{hints[pick]}</p>{/if}
    {#each Object.entries(chosen[2]) as [field, label]}<p><label for={`cloud-${field}`}>{label}</label>
      {#if field === 'pass' || field === 'key'}<input id={`cloud-${field}`} type="password" autocomplete="off" bind:value={values[field]}>
      {:else}<input id={`cloud-${field}`} type="text" autocomplete="off" bind:value={values[field]}>{/if}</p>{/each}
    <button class="primary" disabled={busy} on:click={save}>Connect</button>
    {#if info?.connected.includes(pick)}<button disabled={busy} on:click={() => (leave = pick)}>Disconnect</button>{/if}
  {/if}
  {#if info?.switchError}<p class="err" role="alert">The upload switches could not be read, so nothing is uploaded.</p>
  {:else if info?.connected.length}
    <p>Upload to:</p>
    <div class="mc-card table-wrap"><table class="mc-table stack-sm">
      <thead><tr><th>Service</th><th>Uploads</th><th>Last success</th><th>Last try</th></tr></thead>
      <tbody>
      {#each info.connected as c}
        {@const st = info.services?.[c]}
        {@const on = !off.includes(c)}
        {@const last = tryState(st)}
        <tr>
          <td data-label="Service"><b>{nameOf(c)}</b></td>
          <td data-label="Uploads"><label class="row"><input type="checkbox" checked={on} disabled={busy} aria-label={`Upload to ${nameOf(c)}`} on:change={(e) => setOn(c, e.currentTarget.checked)}> {on ? 'On' : 'Off'}</label></td>
          <td data-label="Last success">{st?.lastSuccess ? fmt(st.lastSuccess) : 'Never'}</td>
          <td data-label="Last try">{#if last}<span><span class="mc-badge {last.tone}">{last.word}</span> <span class="mute">{fmt(st.lastTry)}</span></span>{:else}Never{/if}</td>
        </tr>
      {/each}
      </tbody>
    </table></div>
    <p class="mute">A switched-off service keeps its existing copy, which gets older. You can still restore from it. "Skipped" means the service was switched off before its turn in an upload. History is kept when the panel restarts or a service is disconnected.</p>
    {#if !anyOn}<p class="err" role="alert">All services are switched off. Nothing is being uploaded.</p>{/if}
  {/if}
  {#if info?.connected.length}<p><button class="primary" disabled={busy || active || !info.installed || !anyOn} on:click={upload}>{info.status.running ? 'Uploading…' : 'Upload now'}</button></p>{/if}
  {#if info?.status.at}<p class="mute">Last upload {fmt(info.status.at)}: {info.status.result === 'ok' ? 'done.' : info.status.result}</p>{/if}
  {#if info?.status.restoreAt}<p class={info.status.restoreResult === 'ok' ? 'ok' : 'err'} role="status">Last cloud restore {fmt(info.status.restoreAt)} from {nameOf(info.status.restoreProvider)}{info.status.restoreSnapshot ? ` (${info.status.restoreSnapshot})` : ''}: {info.status.restoreResult === 'ok' ? 'done.' : info.status.restoreResult}</p>{/if}
  {#if info?.status.restoreLeftOut?.length}<div class="banner" role="status">These shortcuts pointed outside the server folder, so they were not restored:
    <ul>{#each info.status.restoreLeftOut as path}<li>{path}</li>{/each}</ul></div>{/if}
</div>
{#if info?.connected.length && inst}
<div class="card">
  <h2>Restore from a cloud copy</h2>
  <p class="mute">Stop the server first. Restoring downloads the full copy from the chosen service, checks it, saves a safety backup on the server, and then replaces this server's folder with the newest backup in that copy.</p>
  {#each info.connected as c}
    <div class="row"><span>{nameOf(c)}</span><button disabled={busy || active || inst.state !== 'inactive'} on:click={() => (ask = { provider: c })}>Restore from {nameOf(c)}</button></div>
  {/each}
  {#if inst.state !== 'inactive'}<p class="mute">The server is running. Stop it first to enable restore.</p>{/if}
</div>
{/if}
{#if ask}<Confirm title={`Restore from ${nameOf(ask.provider)}?`}
  body={`This downloads the ${nameOf(ask.provider)} copy of your backups, picks the newest backup of this server in it, saves a safety backup on the server, and then replaces the stopped server folder.`}
  action="Restore from cloud" onYes={doRestore} onNo={() => (ask = null)} />{/if}
<Progress />
{#if leave}<Confirm title={`Disconnect ${nameOf(leave)}?`} body="The panel forgets this sign-in and stops uploading there. Files already in the cloud stay." action="Disconnect" onYes={() => { const p = leave; leave = ''; remove(p); }} onNo={() => (leave = '')} />{/if}
