<script>
  import { api, validId, validVersion } from '../api.js';
  import Confirm from './Confirm.svelte';
  export let instances = []; export let refresh; export let canConfig = false; export let canLogs = true; export let createEnabled = false; export let installEnabled = false;
  export let go = () => {}; export let select = () => {}; export let sel = '';
  let kind = 'fabric', versions = [];
  $: if (installEnabled && !versions.length) api('GET', '/api/versions').then((v) => (versions = Array.isArray(v) ? v : [])).catch(() => {});
  let install = true, port = 25567, memoryGB = 2, acceptEula = false;
  let f = { id: '', name: '', mcVersion: '' }, err = '', ok = '', busy = false, edit = null, ask = null;
  $: idBad = f.id !== '' && !validId(f.id);
  $: verBad = f.mcVersion !== '' && !validVersion(f.mcVersion);
  $: canSubmit = validId(f.id) && f.name.trim() && (!f.mcVersion || validVersion(f.mcVersion)) && !busy && (!(installEnabled && install) || (f.mcVersion && acceptEula));
  async function create() {
    busy = true; err = ''; ok = '';
    try { await api('POST', '/api/instances', installEnabled && install ? { ...f, install: { type: kind, java: Number(java), port: Number(port), memoryGB: Number(memoryGB), acceptEula } } : f); ok = `Server "${f.name}" added.`; f = { id: '', name: '', mcVersion: '' }; await refresh(); }
    catch (e) { err = e.message; } finally { busy = false; }
  }
  async function save() {
    busy = true; err = ''; ok = '';
    try {
      await api('PATCH', `/api/instances/${edit.id}`, { name: edit.name, mcVersion: edit.mcVersion, logFile: edit.logFile, commandFifo: edit.commandFifo, backupKeep: Number(edit.backupKeep) || 0 });
      ok = 'Saved.'; edit = null; await refresh();
    } catch (e) { err = e.message; } finally { busy = false; }
  }
  let sure = null, left = [], re = null, wipe = null, java = 0;
  async function scan() { try { const l = await api('GET', '/api/leftovers'); left = Array.isArray(l) ? l : []; } catch { left = []; } }
  $: if (canConfig && instances) scan();
  async function clean(names) {
    busy = true; err = ''; ok = ''; wipe = null;
    try { for (const name of names) await api('POST', '/api/leftovers/delete', { name, confirm: true }); ok = 'Moved to the trash.'; }
    catch (e) { err = e.message; } finally { busy = false; await scan(); }
  }
  async function destroy(id) {
    busy = true; err = ''; ok = ''; ask = null;
    try { const r = await api('DELETE', `/api/instances/${id}`, { confirm: true, deleteFiles: true }); ok = r.note; } catch (e) { err = e.message; } finally { busy = false; await refresh(); }
  }
  async function rebuild() {
    const r = sure; sure = null; busy = true; err = ''; ok = '';
    try { await api('POST', `/api/instances/${r.id}/rebuild`, { confirm: true, mcVersion: r.mcVersion, install: { type: r.type, port: Number(r.port), memoryGB: Number(r.memoryGB), java: Number(r.java), acceptEula: r.eula } }); ok = 'Rebuilt. Press Start. The old files are listed under Cleanup.'; re = null; }
    catch (e) { err = e.message; } finally { busy = false; await refresh(); }
  }
  const change = (i) => (re = { id: i.id, type: i.loader || 'fabric', mcVersion: i.mcVersion || '', java: 0, port: 25567, memoryGB: 2, eula: false });
  async function remove(id, confirm = false) {
    busy = true; err = ''; ok = ''; ask = null;
    try { const r = await api('DELETE', `/api/instances/${id}`, { confirm }); ok = r.note; await refresh(); }
    catch (e) { if (e.code === 'confirmation_required') ask = id; else err = e.message; } finally { busy = false; }
  }
  const open = (i) => (edit = { id: i.id, name: i.name, mcVersion: i.mcVersion, logFile: i.logFile || 'logs/latest.log', commandFifo: i.commandFifo || '', backupKeep: i.backupKeep || 0 });
</script>
<div class="page-head"><div><h1>Servers Fleet</h1><p class="page-sub">Panel-added servers can be edited or removed; config-file servers only in the file.</p></div>
  <span class="mc-badge">{instances.filter((i) => i.state === 'active').length} / {instances.length} ONLINE</span></div>
{#if err}<div class="err" role="alert">{err}</div>{/if}{#if ok}<div class="ok" role="status">{ok}</div>{/if}
<div class="grid-2">
  {#each instances as i}
    <article class="mc-card card-pad stack">
      <div class="card-head" style:margin="0"><div><h3><span class="px-lamp" class:online={i.state === 'active'}></span> {i.name}</h3><div class="font-mono mute">{i.loader || 'auto'} {i.mcVersion || ''} · {i.id}</div></div><span class="mc-badge">{i.managed ? 'PANEL' : 'CONFIG'}</span></div>
      <div class="row">
        {#if canLogs}<button class="mc-btn sm" on:click={() => { select(i.id); go('console'); }}>Console</button>{/if}
        <button class="mc-btn sm" class:mc-btn-primary={sel !== i.id} class:mc-btn-active={sel === i.id} on:click={() => select(i.id)}>{sel === i.id ? 'Active' : 'Select'}</button>
        {#if i.managed}<button class="mc-btn sm" disabled={!canConfig || busy} on:click={() => open(i)}>Settings</button>{#if installEnabled}<button class="mc-btn sm" disabled={!canConfig || busy} on:click={() => change(i)}>Change version</button>{/if}<button class="mc-btn sm mc-btn-danger" disabled={!canConfig || busy} on:click={() => remove(i.id)}>Remove</button>{/if}
      </div>
    </article>
  {:else}<p class="card empty">No servers yet.</p>{/each}
</div>
{#if re}
  <form class="card" on:submit|preventDefault={() => (sure = { ...re })}><h2>Change version of {re.id}</h2>
    <p class="mute">This installs a fresh server. The world and mods are not carried over; the old folder is kept under Cleanup.</p>
    <label for="r-type">Server type</label><select id="r-type" bind:value={re.type}>{#each ['vanilla', 'fabric', 'paper', 'quilt', 'forge', 'neoforge'] as t}<option value={t}>{t}</option>{/each}</select>
    <label for="r-ver">Minecraft version</label><input id="r-ver" list="mc-all" bind:value={re.mcVersion}><datalist id="mc-all">{#each versions as v}<option value={v}></option>{/each}</datalist>
    <label for="r-java">Java</label><select id="r-java" bind:value={re.java}><option value={0}>Automatic (recommended)</option>{#each [8, 17, 21, 25] as j}<option value={j}>Java {j}</option>{/each}</select>
    <label for="r-port">Port</label><input id="r-port" type="number" min="1024" max="65535" bind:value={re.port}>
    <label for="r-mem">Memory in GB</label><input id="r-mem" type="number" min="1" max="64" bind:value={re.memoryGB}>
    <label><input type="checkbox" bind:checked={re.eula}> I accept the Minecraft EULA</label>
    <div class="row"><button class="primary" disabled={busy || !re.eula || !re.mcVersion}>Rebuild server</button><button type="button" on:click={() => (re = null)}>Cancel</button></div>
  </form>
{/if}
{#if canConfig && left.length}
  <div class="card"><div class="card-head"><h2>Cleanup</h2><button class="mc-btn sm mc-btn-danger" disabled={busy} on:click={() => (wipe = left.map((l) => l.name))}>Delete all</button></div>
    <p class="mute">Folders left behind by removed or rebuilt servers.</p>
    {#each left as l}<div class="row"><span class="font-mono">{l.name}</span><span class="mute">{(l.bytes / 1048576).toFixed(1)} MB</span><button class="mc-btn xs mc-btn-danger" disabled={busy} on:click={() => (wipe = [l.name])}>Delete</button></div>{/each}
  </div>
{/if}
{#if wipe}<Confirm title="Move to trash?" body={`${wipe.join(', ')}: these folders move to the trash. You can restore them for 7 days.`} action="Delete" onYes={() => clean(wipe)} onNo={() => (wipe = null)} />{/if}
{#if sure}<Confirm title={`Rebuild ${sure.id}?`} body="This installs a fresh server. The world and mods are not carried over; the old folder is kept under Cleanup." action="Rebuild" onYes={rebuild} onNo={() => (sure = null)} />{/if}
{#if edit}
<div class="card"><h2>Settings for {edit.id}</h2>
  <label for="e-name">Name</label><input id="e-name" bind:value={edit.name} maxlength="60">
  <label for="e-ver">Minecraft version override (optional; detected automatically)</label><input id="e-ver" bind:value={edit.mcVersion}>
  <label for="e-keep">Backups to keep (0 = default; a limit saved on the Backups page wins)</label><input id="e-keep" type="number" min="0" max="200" bind:value={edit.backupKeep}>
  <label for="e-log">Log file (inside the server folder)</label><input id="e-log" bind:value={edit.logFile}>
  <label for="e-fifo">Console command pipe (optional, absolute path)</label><input id="e-fifo" bind:value={edit.commandFifo}>
  <p class="row"><button class="primary" disabled={busy} on:click={save}>Save</button><button on:click={() => (edit = null)}>Cancel</button></p>
</div>
{/if}
<div class="card"><h2>Add a server</h2>
  {#if !createEnabled}<p class="mute">Adding servers from the panel is off. The owner turns it on by setting <code>instancesRoot</code> in the config file.</p>
  {:else}
  <label for="n-id">Short id (letters, numbers, dashes)</label><input id="n-id" bind:value={f.id} aria-invalid={idBad}>{#if idBad}<p class="mute" role="alert">Use a-z, 0-9 and dashes only.</p>{/if}
  <label for="n-name">Name</label><input id="n-name" bind:value={f.name} maxlength="60">
  {#if installEnabled}<label><input type="checkbox" bind:checked={install}> Install a server, ready to start</label>{/if}
  {#if installEnabled && install}<label for="n-type">Server type</label><select id="n-type" bind:value={kind}>
    {#each [['vanilla', 'Vanilla'], ['fabric', 'Fabric'], ['paper', 'Paper'], ['quilt', 'Quilt'], ['forge', 'Forge'], ['neoforge', 'NeoForge']] as [v, n]}<option value={v}>{n}</option>{/each}
  </select>{/if}
  <label for="n-ver">{installEnabled && install ? 'Minecraft version (for example 1.21.1)' : 'Minecraft version override (optional; detected automatically)'}</label><input id="n-ver" list="mc-versions" bind:value={f.mcVersion} aria-invalid={verBad}>{#if verBad}<p class="mute" role="alert">Use a version like 1.21.1.</p>{/if}
  {#if installEnabled && install}
    <datalist id="mc-versions">{#each versions as v}<option value={v}></option>{/each}</datalist>
    <label for="n-java">Java</label><select id="n-java" bind:value={java}><option value={0}>Automatic (recommended)</option>{#each [8, 17, 21, 25] as j}<option value={j}>Java {j}</option>{/each}</select>
    <label for="n-port">Port (not 25565)</label><input id="n-port" type="number" min="1024" max="65535" bind:value={port}>
    <label for="n-mem">Memory in GB (the machine is shared with your other servers)</label><input id="n-mem" type="number" min="1" max="64" bind:value={memoryGB}>
    <label><input type="checkbox" bind:checked={acceptEula}> I accept the <a href="https://aka.ms/MinecraftEULA" target="_blank" rel="noreferrer">Minecraft EULA</a></label>
    <p class="mute">The whitelist starts on: add your name in the console after the first start. The port must also be open in the machine's firewall.</p>
  {:else}
  <p class="mute">This creates an empty server directory and panel metadata only. It does not download a Minecraft server JAR, accept the EULA, or create a systemd unit. An operator must provision and review those separately before power controls can work (<code>minecraft-{f.id || 'id'}.service</code>).</p>
  {/if}
  <p><button class="primary" disabled={!canSubmit || !canConfig} on:click={create}>Add server</button></p>
  {/if}
</div>
{#if ask}<div class="modal-bg"><div class="modal" role="alertdialog" aria-label="Remove server"><h2>Remove {ask}?</h2>
  <p><b>Remove</b> only takes it off the list: its files, worlds and backups stay on disk. <b>Delete everything</b> moves its files, world and mods to the trash for 7 days. Restic backups are not deleted.</p>
  <div class="row"><button on:click={() => remove(ask, true)}>Remove</button><button class="danger" on:click={() => destroy(ask)}>Delete everything</button><button on:click={() => (ask = null)}>Cancel</button></div></div></div>{/if}
