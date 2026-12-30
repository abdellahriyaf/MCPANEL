<script>
  import { api } from '../api.js';
  import Confirm from './Confirm.svelte';
  export let inst; export let onInstalled = () => {};
  const kinds = [['mod', 'Mods'], ['plugin', 'Plugins'], ['datapack', 'Datapacks'], ['modpack', 'Modpacks'], ['map', 'Maps']];
  let type = ['paper', 'spigot', 'bukkit', 'purpur'].includes(inst.loader) ? 'plugin' : 'mod';
  $: installable = ['mod', 'plugin', 'datapack', 'map', 'modpack'].includes(type);
  function choose(k) { type = k; category = '0'; hits = null; more = false; open = 0; loadCategories(); search(); }
  function loadCategories() {
    const k = type;
    categories = [];
    api('GET', `/api/curseforge/categories?type=${k}`).then((r) => { if (k === type) categories = (r.categories || []).filter((c) => !c.isClass); }).catch(() => {});
  }
  let ready = false, key = '', q = '', hits = null, err = '', ok = '', busy = false, ask = null;
  api('GET', '/api/curseforge').then((r) => (ready = r.configured)).catch((e) => (err = e.message));
  async function run(fn) { busy = true; err = ''; ok = ''; try { await fn(); } catch (e) { err = e.message; } finally { busy = false; } }
  const saveKey = () => run(async () => { await api('PUT', '/api/curseforge', { key }); key = ''; ready = true; ok = 'Key saved.'; });
  let sort = 'downloads', category = '0', categories = [], more = false, target = '', open = 0, files = [], pick = 0;
  let started = false;
  $: if (ready && !started) { started = true; loadCategories(); search(); }
  const search = (next = false) => run(async () => {
    const p = new URLSearchParams({ q, type, sort, category, offset: next ? String(hits.length) : '0' });
    const r = await api('GET', `/api/instances/${inst.id}/curseforge/search?${p}`);
    const got = r.hits || [];
    hits = next ? [...hits, ...got] : got; more = got.length === 20; open = 0; target = `${r.loader} ${r.mcVersion}`.trim();
  });
  const showFiles = (mod) => run(async () => {
    if (open === mod) { open = 0; return; }
    const list = (await api('GET', `/api/instances/${inst.id}/curseforge/${mod}/files?type=${type}`)).files || [];
    files = list; open = mod; pick = (list.find((f) => f.channel === 'release') || list[0])?.id || 0;
  });
  $: chosen = files.find((f) => f.id === pick);
  const deps = (f, kind) => (f?.dependencies || []).filter((d) => d.type === kind);
  function install() {
    const a = ask; ask = null;
    run(async () => {
      const r = await api('POST', `/api/instances/${inst.id}/curseforge/install`, { mod: a.id, file: a.file || 0, type, confirm: true });
      ok = r.world ? `Map added as the world "${r.world}". Open the Worlds page to switch to it.` : `Installed ${r.files.join(', ')}. Safety backup ${r.preInstallBackup}.`; onInstalled();
    });
  }
  $: id = inst.id;
  $: id, reset();
  function reset() { ask = null; hits = null; open = 0; started = false; }
</script>
{#if err}<div class="err" role="alert">{err}</div>{/if}{#if ok}<div class="ok" role="status">{ok}</div>{/if}
<div class="card">
  {#if ready}
    <div class="row" role="group" aria-label="Content type">{#each kinds as [k, label]}<button class:primary={type === k} aria-pressed={type === k} disabled={busy} on:click={() => choose(k)}>{label}</button>{/each}</div>
    <form class="row" on:submit|preventDefault={() => search()}>
      <input class="search" aria-label="Search CurseForge" placeholder="Search CurseForge…" bind:value={q} maxlength="100">
      <label>Sort <select bind:value={sort} on:change={() => search()}><option value="downloads">Most downloaded</option><option value="popular">Most popular</option><option value="updated">Recently updated</option><option value="newest">Newest</option></select></label>
      <label>Category <select bind:value={category} on:change={() => search()}><option value="0">All</option>{#each categories as c}<option value={String(c.id)}>{c.name}</option>{/each}</select></label>
      <button class="primary" disabled={busy}>Search</button>
    </form>
    {#if target}<p class="mute">Showing only files for this server: {target} (detected automatically).</p>{/if}
  {/if}
  <details open={!ready}>
    <summary>{ready ? 'Change the API key' : 'Set up CurseForge'}</summary>
    <ol><li>Open console.curseforge.com and sign in.</li><li>Open "API keys" and copy your key.</li><li>Paste it here and press Save key. It stays on your server.</li></ol>
    <p><input type="password" aria-label="CurseForge API key" bind:value={key} autocomplete="off"> <button on:click={saveKey} disabled={busy || !key}>Save key</button></p>
  </details>
</div>
{#if busy}<p class="spin">Working…</p>{/if}
{#if hits && !hits.length}<div class="empty">Nothing found for this version and loader.</div>{/if}
{#each hits || [] as h (h.id)}
  <div class="card"><h3>{h.name}</h3><p>{h.summary}</p><p class="mute">{Math.round(h.downloadCount).toLocaleString()} downloads</p>
    <button aria-expanded={open === h.id} disabled={busy} on:click={() => showFiles(h.id)}>Versions</button>
    {#if open === h.id}
      {#if !files.length}<p class="mute">No file fits this server.</p>
      {:else}
        <div class="row"><select aria-label="Version" bind:value={pick}>{#each files as f}<option value={f.id}>{f.name} · {f.channel} · {f.date.slice(0, 10)}</option>{/each}</select>
        {#if installable}<button class="primary" disabled={busy} on:click={() => (ask = { id: h.id, file: pick, name: chosen.name })}>Install</button>{/if}</div>
        {#if deps(chosen, 'required').length}<p>Installed with it: {deps(chosen, 'required').map((d) => d.name).join(', ')}</p>{/if}
        {#if deps(chosen, 'incompatible').length}<p class="err">Does not work with: {deps(chosen, 'incompatible').map((d) => d.name).join(', ')}</p>{/if}
        {#if deps(chosen, 'optional').length}<div class="row"><span class="mute">Suggested:</span>{#each deps(chosen, 'optional') as d}<button class="mc-btn xs" disabled={busy} on:click={() => (ask = { id: d.mod, name: d.name })}>+ {d.name}</button>{/each}</div>{/if}
      {/if}
    {/if}
  </div>
{/each}
{#if more}<p><button disabled={busy} on:click={() => search(true)}>Show more</button></p>{/if}
{#if ask}<Confirm title={`Install ${ask.name}?`} body="This adds third-party code to your server. The server must be stopped. A safety backup is made first, and mods it requires are installed too." action="Install" danger={false} onYes={install} onNo={() => (ask = null)} />{/if}
