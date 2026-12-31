<script>
  import { api } from '../api.js';
  import Confirm from './Confirm.svelte';
  export let inst; export let canConfig; export let refresh;
  let worlds = [], err = '', msg = '', loading = true, pick = null, sim = false, fresh = '';
  async function load() {
    loading = true; err = '';
    try { const r = await api('GET', `/api/instances/${inst.id}/worlds`); worlds = r.worlds; sim = r.simulated; }
    catch (e) { err = e.message; } finally { loading = false; }
  }
  async function sw() {
    const w = pick; pick = null; err = ''; msg = '';
    try { await api('POST', `/api/instances/${inst.id}/worlds/switch`, { world: w, confirm: true }); msg = `Next start will use “${w}”.`; await load(); await refresh(); }
    catch (e) { err = e.message; }
  }
  async function create() {
    err = ''; msg = '';
    const world = fresh.trim();
    try { await api('POST', `/api/instances/${inst.id}/worlds/switch`, { world, create: true, confirm: true }); msg = `Start the server to create “${world}”.`; fresh = ''; await refresh(); }
    catch (e) { err = e.message; }
  }
  $: id = inst.id;
  $: id, load();
  let gone = '';
  async function drop() {
    const name = gone; gone = ''; err = ''; msg = '';
    try { await api('POST', `/api/instances/${inst.id}/worlds/delete`, { world: name, confirm: true }); window.location.reload(); }
    catch (e) { err = e.message; }
  }
</script>
<div class="page-head"><div><h1>Worlds</h1><p class="page-sub">One world is active at a time. Stop the server to switch.</p></div></div>
{#if sim}<div class="banner">Simulated worlds (development fixture).</div>{/if}
{#if err}<div class="err" role="alert">{err}</div>{/if}{#if msg}<div class="ok" role="status">{msg}</div>{/if}
<div class="cards">
  {#each worlds as w}<div class="card"><div class="card-head"><h3>{w.name}</h3>{#if w.active}<span class="mc-badge accent">ACTIVE</span>{/if}</div>
    <p class="mute">{w.pending ? 'Created on next start' : 'World folder'}</p>
    {#if !w.active}<div class="row"><button class="mc-btn sm mc-btn-primary" disabled={!canConfig || inst.state !== 'inactive'} on:click={() => (pick = w.name)}>Use this world</button><button class="mc-btn sm mc-btn-danger" disabled={!canConfig || inst.state !== 'inactive'} on:click={() => (gone = w.name)}>Delete</button></div>{/if}</div>
  {:else}<p class="card empty">{loading ? 'Loading…' : 'No worlds found.'}</p>{/each}
  <div class="card"><h3>New world</h3><p><input bind:value={fresh} placeholder="New world name" aria-label="New world name" /></p>
    <button class="mc-btn sm" disabled={!canConfig || inst.state !== 'inactive' || !fresh.trim()} on:click={create}>New world</button></div>
</div>
{#if pick}<Confirm title="Switch world?" body={`The server will load “${pick}” the next time it starts. Nothing is deleted.`} action="Switch world" danger={false} onYes={sw} onNo={() => (pick = null)} />{/if}

{#if gone}<Confirm title={`Delete world ${gone}?`} body="It moves to the trash. You can restore it for 7 days." action="Delete" onYes={drop} onNo={() => (gone = '')} />{/if}
