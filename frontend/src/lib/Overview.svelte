<script>
  import { api, formatMem, formatSize, formatUptime, pct } from '../api.js';
  import { onMount, onDestroy } from 'svelte';
  import Bar from './Bar.svelte';
  import Live from './Live.svelte';
  import CrashReport from './CrashReport.svelte';
  export let inst; export let go = () => {}; export let isOwner = false; export let canLogs = true;
  let h = null, last = null;
  onMount(() => { api('GET', '/api/health').then((r) => (h = r)).catch(() => { /* health is optional */ }); });
  let loadedFor = '';
  $: if (inst.id !== loadedFor) loadBackups(inst.id);
  async function loadBackups(id) {
    loadedFor = id; last = null;
    try { const r = await api('GET', `/api/instances/${id}/backups`); const t = (r.backups || []).map((b) => new Date(b.time)).sort((a, b) => b - a); if (id === loadedFor) last = t[0] || 'none'; }
    catch { /* shown as unavailable */ }
  }
  // Players and TPS. The answer for a server that is no longer selected is dropped.
  let who = null, tps = null;
  async function live(id) {
    const [p, hist] = await Promise.allSettled([api('GET', `/api/instances/${id}/players`), api('GET', '/api/history')]);
    if (id !== inst.id) return;
    who = (p.status === 'fulfilled' && p.value && p.value.online) || null;
    const all = (hist.status === 'fulfilled' && hist.value && hist.value.samples) || [];
    const t = all.length ? all[all.length - 1].tps?.[id] : null;
    tps = typeof t === 'number' ? t : null;
  }
  $: id = inst.id;
  $: id, inst.state, (who = null, tps = null, live(id));
  const timer = setInterval(() => { if (!document.hidden) live(inst.id); }, 30000);
  onDestroy(() => clearInterval(timer));
  $: running = inst.state === 'active';
  $: disk = h && h.disks.find((d) => d.id === inst.id);
  $: memUsed = h ? pct(h.memTotalKB - h.memAvailKB, h.memTotalKB) : 0;
  $: diskUsed = disk ? pct(disk.totalBytes - disk.freeBytes, disk.totalBytes) : 0;
  let activity = [];
  async function extra() {
    if (isOwner) { try { const r = await api('GET', '/api/audit'); activity = Array.isArray(r) ? r.slice(-3).reverse() : []; } catch { activity = []; } }
  }
  onMount(extra);
  let note = '', saving = false;
  async function saveWorld() {
    if (saving) return;
    saving = true; note = 'Saving the world…';
    try { await api('POST', `/api/instances/${inst.id}/console`, { command: 'save-all', confirm: false }); note = 'World save requested.'; }
    catch (e) { note = e.message; }
    finally { saving = false; }
  }
  $: load = h ? Math.min(100, Math.round((h.load[0] / (h.cpus || 1)) * 100)) : 0;
</script>
<div class="page-head"><div><h1>Overview</h1><p class="page-sub">Live data for <code>{inst.name}</code> · {inst.loader || 'loader unknown'} {inst.mcVersion || ''}</p></div>
  {#if h}<span class="mc-pill"><span class="font-pixel mute" style:font-size="8px">UPTIME</span><span class="font-pixel text-accent" style:font-size="8px">{formatUptime(h.uptimeSec)}</span></span>{/if}</div>
{#if inst.simulated}<div class="banner">Simulated data — development mode, no real Minecraft service is connected.</div>{/if}
{#if inst.error}<div class="err">{inst.error}</div>{/if}
<div class="kpi-grid">
  <section class="mc-card kpi-card" aria-label="TPS"><div class="kpi-lbl">Server TPS</div><div class="kpi-val">{running && tps !== null ? tps.toFixed(1) : '—'}</div><Bar value={running && tps !== null ? tps * 5 : 0} /></section>
  <section class="mc-card kpi-card" aria-label="Players"><div class="kpi-lbl">Players online</div><div class="kpi-val">{running && who ? `${who.online} / ${who.max}` : '—'}</div><Bar value={running && who && who.max ? pct(who.online, who.max) : 0} />
    <span class="mute">{!running ? 'Server is not running' : !who ? 'Not available' : who.sample?.length ? who.sample.join(', ') : who.online ? 'Names not shared' : 'Nobody online'}</span></section>
  <section class="mc-card kpi-card"><div class="kpi-lbl">Server memory</div><div class="kpi-val">{formatMem(inst.rssKB)}</div><Bar value={h && inst.rssKB ? pct(inst.rssKB, h.memTotalKB) : 0} /></section>
  <section class="mc-card kpi-card"><div class="kpi-lbl">CPU load</div><div class="kpi-val">{h ? `${load}%` : '—'}</div><Bar value={load} /></section>
</div>
{#if inst.state === 'failed'}<CrashReport {inst} />{/if}
<div class="overview-split">
  <section class="mc-card card-pad"><div class="card-head"><div><h2>Live performance</h2><p class="page-sub">TPS, memory and CPU load · saved every 3 seconds</p></div></div>
    <Live {inst} embedded /></section>
  <section class="mc-card card-pad"><h2>Quick actions</h2>
    <div class="quick-grid">
      <button class="mc-btn quick-btn" on:click={() => go('backups')}><strong>Backup</strong><span>Make or restore</span></button>
      {#if canLogs}<button class="mc-btn quick-btn" on:click={() => go('console')}><strong>Console</strong><span>Run command</span></button>{/if}
      <button class="mc-btn quick-btn" disabled={!isOwner || !running || saving} on:click={saveWorld}><strong>Save World</strong><span>{saving ? 'Saving…' : !isOwner ? 'Owner only' : !running ? 'Server is off' : 'save-all'}</span></button>
      <button class="mc-btn quick-btn" on:click={() => go('map')}><strong>World Map</strong><span>See the world</span></button>
    </div>
    {#if note}<p class="mute" role="status">{note}</p>{/if}
    {#if activity.length}<hr class="divider"><div class="kpi-lbl">Recent activity</div><div class="activity-list">{#each activity as a}<div class="activity-item"><span class="text-accent">{a.user}</span><span class="truncate">{a.action}</span></div>{/each}</div>{/if}
  </section>
</div>
{#if h}
<section class="mc-card card-pad" aria-label="Health"><div class="card-head"><h2>Host health</h2><span class="mc-badge" class:warn={memUsed > 85 || diskUsed > 90}>{memUsed > 85 || diskUsed > 90 ? 'CHECK' : 'HEALTHY'}</span></div>
  <div class="health-grid">
    <div><span class="mute">Machine memory</span><div><b>{memUsed}% used</b></div><Bar value={memUsed} /><span class="mute2">{formatMem(h.memAvailKB)} free</span></div>
    <div><span class="mute">Processor load</span><div><b>{h.load[0].toFixed(2)}</b></div><span class="mute2">{h.cpus || '?'} cores</span></div>
    <div><span class="mute">Last backup</span><div><b>{last === null ? '—' : last === 'none' ? 'Never' : last.toLocaleDateString()}</b></div>{#if disk}<span class="mute2">{formatSize(disk.freeBytes)} disk free</span>{/if}</div>
    <div><span class="mute">Java</span><div><b>{inst.javaVersion || '—'}</b></div><span class="mute2">Expected: {inst.expectedJavaRange || 'unknown'}</span></div>
  </div></section>
{/if}
