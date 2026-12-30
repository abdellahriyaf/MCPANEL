<script>
  import Progress from './Progress.svelte';
  import { api } from '../api.js';
  import Confirm from './Confirm.svelte';
  import CurseForge from './CurseForge.svelte';
  export let inst; export let canOperate; export let canConfig;
  let source = 'modrinth', q = '', hits = [], err = '', msg = '', loading = false, searched = false, installed = [], ask = null, busy = false;
  let type = '', sort = 'downloads', category = '', total = 0, packs = [], missing = [], open = '', versions = [], pick = '', loadingVersions = false, seq = 0;
  const kinds = [['mod', 'Mods'], ['plugin', 'Plugins'], ['datapack', 'Datapacks'], ['modpack', 'Modpacks']];
  const sorts = [['relevance', 'Best match'], ['downloads', 'Most downloaded'], ['follows', 'Most followed'], ['updated', 'Recently updated'], ['newest', 'Newest']];
  const categories = ['adventure', 'decoration', 'economy', 'equipment', 'food', 'game-mechanics', 'library', 'magic', 'management', 'minigame', 'mobs', 'optimization', 'storage', 'technology', 'transportation', 'utility', 'worldgen'];
  $: plugins = ['paper', 'spigot', 'bukkit', 'purpur', 'folia'].includes(inst.loader);
  async function loadInstalled() {
    try {
      installed = (await api('GET', `/api/instances/${inst.id}/mods`)).mods;
    } catch (e) { installed = []; err = e.message; }
    try { packs = (await api('GET', `/api/instances/${inst.id}/datapacks`)).packs; } catch { packs = []; }
  }
  async function search(more = false) {
    const mine = ++seq;
    loading = true; err = ''; searched = true; open = '';
    try {
      const p = new URLSearchParams({ q, type, sort, category, offset: more ? String(hits.length) : '0' });
      const r = await api('GET', `/api/instances/${inst.id}/catalog?${p}`);
      if (mine === seq) { hits = more ? [...hits, ...r.hits] : r.hits; total = r.total; }
    } catch (e) { if (mine === seq) { err = e.message; hits = []; total = 0; } } finally { if (mine === seq) loading = false; }
  }
  function choose(k) { type = k; category = ''; hits = []; search(); }
  async function showVersions(project) {
    if (open === project) { open = ''; return; }
    open = project; versions = []; pick = ''; loadingVersions = true; err = '';
    try {
      const r = await api('GET', `/api/instances/${inst.id}/catalog/${project}/versions?type=${type}`);
      if (open === project) { versions = r.versions; pick = (versions.find((v) => v.channel === 'release') || versions[0])?.id || ''; }
    } catch (e) { err = e.message; } finally { loadingVersions = false; }
  }
  $: chosen = versions.find((v) => v.id === pick);
  const deps = (v, kind) => (v?.dependencies || []).filter((d) => d.type === kind);
  function depNote(r) {
    const fresh = (r.dependencies || []).filter((d) => !d.alreadyInstalled).map((d) => d.file);
    const had = (r.dependencies || []).filter((d) => d.alreadyInstalled).map((d) => d.file);
    let s = '';
    if (fresh.length) s += ` Required dependencies installed too: ${fresh.join(', ')}.`;
    if (had.length) s += ` Already present: ${had.join(', ')}.`;
    if (!fresh.length && !had.length && r.requiredDependencies && r.requiredDependencies.length) s += ' It needs other mods too.';
    return s;
  }
  async function go() {
    const a = ask; ask = null; busy = true; err = ''; msg = '';
    try {
      if (a.kind === 'update') {
        const r = await api('POST', `/api/instances/${inst.id}/mods`, { project: a.project, replace: a.id, confirm: true });
        updates = {};
        msg = `Updated to ${r.file}. The old file is kept, switched off. Safety backup ${r.preInstallBackup}.` + depNote(r);
      } else if (a.kind === 'install' && a.type === 'modpack') {
        const r = await api('POST', `/api/instances/${inst.id}/modpacks`, { project: a.id, version: a.version, confirm: true });
        msg = `Modpack added: ${r.added} files, ${r.kept} already there and kept, ${r.skipped} skipped. Safety backup ${r.preInstallBackup}.`;
      } else if (a.kind === 'install') {
        const r = await api('POST', `/api/instances/${inst.id}/mods`, { project: a.id, version: a.version, type: a.type, confirm: true });
        msg = `Installed ${r.file} (version ${r.version}); safety backup ${r.preInstallBackup}.` + depNote(r) + (r.restartNeeded ? ' Restart the server to load it.' : '');
      } else {
        const r = await api('DELETE', `/api/instances/${inst.id}/${a.pack ? 'datapacks' : 'mods'}`, { name: a.id, confirm: true });
        msg = `Removed ${a.id}.` + (r.restartNeeded ? ' Restart the server to apply.' : '');
      }
      await loadInstalled();
    } catch (e) { err = e.message; } finally { busy = false; }
  }
  let updates = {}, checking = false;
  async function check() {
    checking = true; err = ''; msg = '';
    try {
      const r = await api('GET', `/api/instances/${inst.id}/mods/updates`);
      updates = Object.fromEntries(r.updates.map((u) => [u.name, u]));
      missing = r.missing || [];
      msg = `Checked ${r.checked} mods: ${r.updates.length} can be updated, ${missing.length} required dependencies missing.`;
    } catch (e) { err = e.message; } finally { checking = false; }
  }
  async function toggle(name) {
    busy = true; err = ''; msg = '';
    try {
      await api('POST', `/api/instances/${inst.id}/mods/toggle`, { name });
      await loadInstalled();
    } catch (e) { err = e.message; } finally { busy = false; }
  }
  $: id = inst.id;
  $: id, reset();
  function reset() {
    ask = null; updates = {}; missing = []; hits = []; searched = false; msg = ''; err = ''; open = '';
    type = ''; loadInstalled();
  }
  $: if (!type && inst) { type = plugins ? 'plugin' : 'mod'; search(); }
</script>
<div class="page-head"><div><h1>Mods &amp; Plugins</h1><p class="page-sub">Installs need a stopped server and make a safety backup first.</p></div></div>
<Progress />
{#if err}<div class="err" role="alert">{err}</div>{/if}{#if msg}<div class="ok" role="status">{msg}</div>{/if}
{#each missing as d}<div class="card card-head"><span><b>{d.title}</b> is missing (needed by {d.neededBy})</span><button class="mc-btn xs" disabled={!canOperate || busy} on:click={() => (ask = { kind: 'install', id: d.project, title: d.title })}>Install</button></div>{/each}
<h2>Installed ({installed.length})</h2>
<p><button on:click={check} disabled={checking || busy}>{checking ? 'Checking…' : 'Check for updates'}</button></p>
<div class="cards">{#each installed as m}<div class="card card-head"><label class="truncate"><input type="checkbox" checked={!m.name.endsWith('.disabled')} disabled={!canConfig || busy} on:click|preventDefault={() => toggle(m.name)} /> <b>{m.name.replace('.disabled', '')}</b></label>{#if updates[m.name]}<button class="mc-btn xs" disabled={!canConfig || busy} on:click={() => (ask = { kind: 'update', id: m.name, project: updates[m.name].project, title: updates[m.name].version })}>Update to {updates[m.name].version}</button>{/if}<button class="mc-btn xs mc-btn-danger" disabled={!canConfig || busy} on:click={() => (ask = { kind: 'remove', id: m.name })}>Remove</button></div>{:else}<p class="card empty">No mod files found.</p>{/each}</div>
{#if packs.length}<h2>Datapacks ({packs.length})</h2>
<div class="cards">{#each packs as p}<div class="card card-head"><b class="truncate">{p}</b><button class="mc-btn xs mc-btn-danger" disabled={!canConfig || busy} on:click={() => (ask = { kind: 'remove', id: p, pack: true })}>Remove</button></div>{/each}</div>{/if}
<h2>Add content</h2>
<div class="row" role="group" aria-label="Source"><button class:primary={source === 'modrinth'} aria-pressed={source === 'modrinth'} on:click={() => (source = 'modrinth')}>Modrinth</button>{#if canConfig}<button class:primary={source === 'curseforge'} aria-pressed={source === 'curseforge'} on:click={() => (source = 'curseforge')}>CurseForge</button>{/if}</div>
{#if source === 'curseforge' && canConfig}<CurseForge {inst} onInstalled={loadInstalled} />{:else}
<div class="card">
  <p class="mute">Only files for this server are shown: {inst.loader} {inst.mcVersion} (detected automatically).</p>
  <div class="row" role="group" aria-label="Content type">{#each kinds as [k, label]}<button class:primary={type === k} aria-pressed={type === k} on:click={() => choose(k)}>{label}</button>{/each}</div>
  <form class="row" on:submit|preventDefault={() => search()}>
    <input class="search" aria-label="Search" placeholder="Search…" bind:value={q} maxlength="100" />
    <label>Sort <select bind:value={sort} on:change={() => search()}>{#each sorts as [v, label]}<option value={v}>{label}</option>{/each}</select></label>
    <label>Category <select bind:value={category} on:change={() => search()}><option value="">All</option>{#each categories as c}<option value={c}>{c}</option>{/each}</select></label>
    <button class="primary" disabled={loading}>Search</button>
  </form>
  {#if type === 'modpack'}<p class="mute">A modpack adds its server mods and configs. Files you already have are kept.</p>{/if}
</div>
{#if searched && !loading && !hits.length && !err}<div class="empty">Nothing found for this server.</div>{/if}
{#each hits as h (h.project_id)}
  <div class="card mod">{#if h.icon_url}<img src={h.icon_url} alt="" />{:else}<img alt="" />{/if}
    <div><h2>{h.title}</h2><p>{h.description}</p><p class="mute">by {h.author} · {h.downloads.toLocaleString()} downloads</p>
      <button aria-expanded={open === h.project_id} on:click={() => showVersions(h.project_id)}>Versions</button>
      {#if open === h.project_id}
        {#if loadingVersions}<p class="spin">Loading versions…</p>
        {:else if !versions.length}<p class="mute">No version fits this server.</p>
        {:else}
          <div class="row"><select aria-label="Version" bind:value={pick}>{#each versions as v}<option value={v.id}>{v.number} · {v.channel} · {v.date.slice(0, 10)}</option>{/each}</select>
          <button class="primary" disabled={!canOperate || busy} on:click={() => (ask = { kind: 'install', id: h.project_id, title: `${h.title} ${chosen.number}`, version: pick, type })}>Install</button></div>
          {#if deps(chosen, 'required').length}<p>Installed with it: {deps(chosen, 'required').map((d) => d.title).join(', ')}</p>{/if}
          {#if deps(chosen, 'incompatible').length}<p class="err">Does not work with: {deps(chosen, 'incompatible').map((d) => d.title).join(', ')}</p>{/if}
          {#if deps(chosen, 'optional').length}<div class="row"><span class="mute">Suggested:</span>{#each deps(chosen, 'optional') as d}<button class="mc-btn xs" disabled={!canOperate || busy} on:click={() => (ask = { kind: 'install', id: d.project, title: d.title, type })}>+ {d.title}</button>{/each}</div>{/if}
        {/if}
      {/if}</div></div>
{/each}
{#if loading}<p class="spin">Searching…</p>{:else if hits.length && hits.length < total && hits.length <= 1000}<p><button on:click={() => search(true)}>Show more</button></p>{/if}
{/if}
{#if ask}<Confirm title={ask.kind === 'install' ? `Install ${ask.title}?` : ask.kind === 'update' ? `Update to ${ask.title}?` : `Remove ${ask.id}?`}
  body={ask.kind === 'install' ? 'This adds third-party code to your server. The matching version is downloaded to a private staging area and SHA-512 verified. The server must be stopped and a Restic safety backup must succeed before the JAR is applied. Required dependencies from Modrinth are downloaded, verified and installed automatically with it. If a required dependency cannot be found for this server, nothing is installed.' : ask.kind === 'update' ? `A safety backup is made, ${ask.id} is switched off and the new version is added. Required dependencies from Modrinth are installed automatically too. The server must be stopped.` : 'The mod file is deleted from the server.'}
  action={ask.kind === 'install' ? 'Install' : ask.kind === 'update' ? 'Update' : 'Remove'} danger={ask.kind === 'remove'} onYes={go} onNo={() => (ask = null)} />{/if}
