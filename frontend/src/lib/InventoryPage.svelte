<script>
  import { api } from '../api.js';
  import Inventory from './Inventory.svelte';
  import { setArtServer } from '../items.js';
  export let inst, canView = false, owner = false;
  let known = [], sel = '', iv = null, custom = [], err = '', mcVersion = '', loaded = '';
  let reg = null, regErr = '';
  let queue = [], qErr = '';
  async function loadReg(id = inst.id) {
    try {
      const r = await api('GET', `/api/instances/${id}/registry`);
      if (id === inst.id) { reg = r; regErr = ''; }
    } catch (e) { if (id === inst.id) { reg = null; regErr = e.message; } }
  }
  async function list(id) {
    sel = ''; iv = null; err = ''; loaded = '';
    reg = null; regErr = ''; queue = []; qErr = '';
    loadReg(id);
    try { const d = await api('GET', `/api/instances/${id}/players`); if (id === inst.id) { known = (d.known || []).filter((p) => p.uuid); mcVersion = d.mcVersion || ''; } }
    catch (e) { err = e.message; }
  }
  async function loadQueue(s, u) {
    try {
      const q = await api('GET', `/api/instances/${s}/players/${u}/effect-queue`);
      if (s === inst.id && u === sel) { queue = q.entries || []; qErr = ''; }
    } catch (e) { if (s === inst.id && u === sel) { queue = []; qErr = e.message; } }
  }
  async function open() {
    const u = sel, s = inst.id; err = '';
    if (!u) { iv = null; loaded = ''; queue = []; qErr = ''; return; }
    if (u !== loaded) iv = null;
    const mine = ++asked;
    try {
      const next = await api('GET', `/api/instances/${s}/players/${u}/inventory`);
      if (mine !== asked || u !== sel || s !== inst.id) return;
      iv = next; loaded = u;
      loadQueue(s, u);
      setArtServer(s);
      api('GET', `/api/item-assets?server=${s}`).then((p) => { if (s === inst.id) custom = p; }).catch(() => {});
    } catch (e) { if (mine === asked) { iv = null; err = e.message; } }
  }
  let asked = 0; // only the newest read is shown
  async function magic(body) {
    const r = await api('POST', `/api/instances/${inst.id}/players/${sel}/magic`, body);
    await open();
    return r;
  }
  async function removeExport() {
    await api('DELETE', `/api/instances/${inst.id}/registry/export`);
    await loadReg(inst.id);
  }
  async function cancelEntry(eid) {
    await api('DELETE', `/api/instances/${inst.id}/players/${sel}/effect-queue/${encodeURIComponent(eid)}`);
    await loadQueue(inst.id, sel);
  }
  let want = '', found = null, searching = false;
  const list_ = (m) => Object.entries(m).map(([id, n]) => `${id.replace('minecraft:', '')} × ${n}`).join(', ');
  async function search() {
    const s = inst.id; searching = true; err = ''; found = null;
    try { const r = await api('GET', `/api/instances/${s}/itemsearch?q=${encodeURIComponent(want)}`); if (s === inst.id) found = r; }
    catch (e) { err = e.message; } finally { searching = false; }
  }
  let rule = null;
  api('GET', '/api/armor-rule').then((r) => (rule = r)).catch(() => {});
  async function setRule(any) {
    try { rule = await api('PUT', '/api/armor-rule', { any }); }
    catch (e) { err = e.message; rule = rule; }
  }
  $: id = inst.id;
  $: id, (found = null);
  $: list(id);
</script>
<div class="page-head"><div><h1>Inventory Inspector</h1><p class="page-sub">Saved inventories from the player files.</p></div>
  <select aria-label="Player" bind:value={sel} on:change={open} disabled={!canView}><option value="">Choose a player</option>{#each known as p}<option value={p.uuid}>{p.name}</option>{/each}</select></div>
{#if err}<div class="err" role="alert">{err}</div>{/if}
<div class="card">
  <form class="row" on:submit|preventDefault={search}><input bind:value={want} aria-label="Find an item" placeholder="Find an item, e.g. diamond" disabled={!canView}><button class="primary" disabled={!canView || searching || want.trim().length < 2}>{searching ? 'Searching…' : 'Who has it?'}</button></form>
  {#if found}
    {#each found.players as p}<div class="row"><button class="mc-btn xs" on:click={() => { sel = p.uuid; open(); }}>{p.name}</button>
      <span>{list_(p.items)}{#if Object.keys(p.enderChest).length} <span class="mute">Ender chest: {list_(p.enderChest)}</span>{/if}</span></div>
    {:else}<p class="mute">None of the {found.searched} known players has it.</p>{/each}
    {#if found.unread}<p class="mute">{found.unread} players have no readable saved data.</p>{/if}
  {/if}
</div>
{#if rule && rule.canChange}
  <div class="card"><label class="row"><input type="checkbox" checked={rule.any} on:change={(e) => setRule(e.currentTarget.checked)}> Anything goes: allow any item in armor slots (all servers)</label></div>
{/if}
<div class="card">{#if iv}{#key sel}<Inventory {iv} {custom} {mcVersion} {reg} {regErr} {queue} {qErr} server={inst.id} inspect={owner}
  onmagic={owner ? magic : null} onremove={owner ? removeExport : null} oncancel={owner ? cancelEntry : null}
  onset={iv.readOnly ? null : async (b) => { try { await api('POST', `/api/instances/${inst.id}/players/${sel}/inventory`, b); } finally { await open(); } }} />{/key}
{:else}<p class="empty">{!canView ? 'Your role cannot view inventories.' : known.length ? 'Pick a player above.' : 'No saved players yet.'}</p>{/if}</div>
