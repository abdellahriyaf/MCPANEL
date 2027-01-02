<script>
  import { onDestroy } from 'svelte';
  import { api } from '../api.js';
  import Inventory from './Inventory.svelte';
  import { setArtServer } from '../items.js';
  import Confirm from './Confirm.svelte';
  export let inst;
  export let canView = false, canOp = false;
  let d = null, err = '', loading = true, iv = null, who = '', ivErr = '', custom = [], find = '', stamp = '', timer, sel = '';
  let reg = null, regErr = '', queue = [], qErr = '';
  async function loadReg(id = inst.id) {
    try { const r = await api('GET', `/api/instances/${id}/registry`); if (id === inst.id) { reg = r; regErr = ''; } }
    catch (e) { if (id === inst.id) { reg = null; regErr = e.message; } }
  }
  async function loadQueue(s, u) {
    try {
      const q = await api('GET', `/api/instances/${s}/players/${u}/effect-queue`);
      if (s === inst.id && u === sel && who) { queue = q.entries || []; qErr = ''; }
    } catch (e) { if (s === inst.id && u === sel && who) { queue = []; qErr = e.message; } }
  }
  async function inv(p) {
    if (sel === p.uuid && who) { close(); return; }
    iv = null; ivErr = ''; who = p.name; sel = p.uuid; queue = []; qErr = ''; reg = null; regErr = '';
    loadReg(inst.id);
    await again(true);
  }
  function close() { who = ''; sel = ''; iv = null; ivErr = ''; queue = []; qErr = ''; }
  // read the open inventory; ignore the answer if another player or server was picked meanwhile
  async function again(withPics = false) {
    const u = sel, s = inst.id, mine = ++asked;
    reading += 1;
    try {
      const next = await api('GET', `/api/instances/${s}/players/${u}/inventory`);
      if (mine === asked && u === sel && s === inst.id && who) { iv = next; ivErr = ''; loadQueue(s, u); if (withPics) pictures(s); }
    } catch (e) { if (mine === asked && u === sel && who && !iv) ivErr = e.message; }
    finally { reading -= 1; }
  }
  // item pictures load on their own, so the slots are not kept waiting for them
  async function pictures(s) {
    setArtServer(s);
    const pics = await api('GET', `/api/item-assets?server=${s}`).catch(() => null);
    if (pics && s === inst.id) custom = pics;
  }
  let asked = 0, reading = 0, ticks = 0, hands = false; // drop late answers; do not refresh under a held item
  // the timer never starts a read while one is running, or a slow server would never get an answer shown
  function poll() {
    if (who && !hands && !reading && onlineNames.has(who)) again(++ticks % 6 === 0);
  }
  async function magic(b) {
    const r = await api('POST', `/api/instances/${inst.id}/players/${sel}/magic`, b);
    await again();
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
  // silent = refresh in the background without the Loading text, so the page does not flicker
  async function load(silent = false) {
    if (!silent) { loading = true; err = ''; }
    try { d = await api('GET', `/api/instances/${inst.id}/players`); err = ''; stamp = new Date().toLocaleTimeString(); }
    catch (e) { if (!silent || !d) err = e.message; } finally { loading = false; }
  }
  $: id = inst.id;
  $: id, (d = null, who = '', act = null, note = '', reg = null, regErr = '', queue = [], qErr = '', load());
  $: if (typeof document !== 'undefined') { clearInterval(timer); timer = inst.state === 'active' ? setInterval(() => { if (!document.hidden) { load(true); poll(); } }, 5000) : null; }
  onDestroy(() => clearInterval(timer));
  let act = null, note = '', failed = '';
  async function moderate() {
    const a = act; act = null; note = ''; failed = '';
    try { await api('POST', `/api/instances/${inst.id}/console`, { command: `${a.cmd} ${a.name}`, confirm: true }); note = `${a.cmd} ${a.name}: sent.`; }
    catch (e) { failed = e.message; }
  }
  const names = (l) => (l || []).map((x) => x.name).join(', ') || '—';
  $: live = d && d.bridgeFresh ? d.livePlayers || [] : [];
  $: onlineNames = new Set([...live.map((p) => p.name), ...((d && d.online && d.online.sample) || [])]);
  $: ops = new Set(((d && d.ops) || []).map((x) => x.name));
  $: white = new Set(((d && d.whitelist) || []).map((x) => x.name));
  $: shown = ((d && d.known) || []).filter((p) => p.name.toLowerCase().includes(find.trim().toLowerCase()))
    .sort((a, b) => onlineNames.has(b.name) - onlineNames.has(a.name) || a.name.localeCompare(b.name));
  const liveOf = (n) => live.find((p) => p.name === n);
</script>
<div class="page-head"><div><h1>Players</h1><p class="page-sub">Updates by itself while the server runs. {stamp ? `Updated ${stamp}.` : ''}</p></div>
  <div class="row"><input class="pfind" bind:value={find} placeholder="Search player…" aria-label="Search players"><button class="mc-btn sm" on:click={() => { load(); if (who) again(true); }} disabled={loading}>Refresh</button></div></div>
{#if d && d.simulated}<div class="banner">Simulated players (development fixture).</div>{/if}
{#if note}<div class="ok" role="status">{note}</div>{/if}{#if failed}<div class="err" role="alert">{failed}</div>{/if}
{#if loading && !d}<p class="empty">Loading…</p>{:else if err}<div class="err" role="alert">{err}</div>
{:else if d}
  {#if inst.state === 'active' && !live.length && onlineNames.size}<p class="mute">No live readings. They need a player online and remote control (RCON) reachable.</p>{/if}
  <div class="mc-card table-wrap"><table class="mc-table stack-sm">
    <thead><tr><th>Player</th><th>Status</th><th>Coordinates</th><th>HP / Food</th><th class="right">Actions</th></tr></thead>
    <tbody>
    {#each shown as p (p.name)}
      {@const lv = liveOf(p.name)}
      <tr>
        <td data-label="Player"><div class="row">{#if p.uuid}<img class="pface" src={`/api/instances/${inst.id}/players/${p.uuid}/head`} alt="" loading="lazy" on:error={(e) => (e.currentTarget.style.visibility = 'hidden')}>{/if}<b>{p.name}</b>{#if ops.has(p.name)}<span class="mc-badge warn">Operator</span>{/if}{#if white.has(p.name)}<span class="mc-badge">Whitelisted</span>{/if}</div></td>
        <td data-label="Status"><span class="mc-badge" class:accent={onlineNames.has(p.name)}>{onlineNames.has(p.name) ? 'Online' : 'Offline'}</span></td>
        <td data-label="Coordinates" class="font-mono">{lv ? `${lv.dimension} ${Math.floor(lv.x)}, ${Math.floor(lv.y)}, ${Math.floor(lv.z)}` : '—'}</td>
        <td data-label="HP / Food" class="font-mono">{lv && lv.health ? `${Math.round(lv.health)} / ${lv.food}` : '—'}</td>
        <td data-label="Actions" class="right"><span class="row-actions">
          {#if p.uuid}<button class="mc-btn xs" disabled={!canView} aria-expanded={sel === p.uuid} on:click={() => inv(p)}>{sel === p.uuid ? 'Close' : 'Inv'}</button>{/if}
          <button class="mc-btn xs mc-btn-warn" disabled={!canView || !onlineNames.has(p.name)} on:click={() => (act = { cmd: 'kick', name: p.name })}>Kick</button>
          <button class="mc-btn xs mc-btn-danger" disabled={!canView || inst.state !== 'active'} on:click={() => (act = { cmd: 'ban', name: p.name })}>Ban</button>
        </span></td>
      </tr>
    {:else}<tr><td colspan="5" class="mute">{d.known.length ? 'No player matches.' : 'No players yet.'}</td></tr>{/each}
    </tbody></table></div>
  {#if who}<div class="card"><div class="card-head"><h2>{who}'s inventory</h2><button class="mc-btn sm" on:click={close}>Close</button></div>
    {#if ivErr}<div class="err" role="alert">{ivErr}</div>{:else if !iv}<p class="empty">Loading…</p>
    {:else}{#key sel}<Inventory bind:hands {iv} {custom} mcVersion={d.mcVersion || ''} {reg} {regErr} {queue} {qErr} server={inst.id} inspect={canOp}
      onmagic={canOp ? magic : null} onremove={canOp ? removeExport : null} oncancel={canOp ? cancelEntry : null}
      onset={iv.readOnly ? null : async (b) => { try { await api('POST', `/api/instances/${inst.id}/players/${sel}/inventory`, b); } finally { await again(); } }} />{/key}{/if}</div>{/if}
  <div class="grid-2"><div class="card"><h2>Whitelist</h2><p>{names(d.whitelist)}</p></div><div class="card"><h2>Operators</h2><p>{names(d.ops)}</p></div></div>
{/if}
{#if act}<Confirm title={`${act.cmd === 'ban' ? 'Ban' : 'Kick'} ${act.name}?`} body={act.cmd === 'ban' ? 'They cannot join again until you unban them.' : 'They are disconnected and can join again.'} action={act.cmd === 'ban' ? 'Ban' : 'Kick'} onYes={moderate} onNo={() => (act = null)} />{/if}
