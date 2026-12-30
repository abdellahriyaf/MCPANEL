<script>
  import { onDestroy } from 'svelte';
  import { api } from '../api.js';
  export let inst;
  let samples = [], err = '';
  async function load() {
    try { samples = (await api('GET', '/api/history')).samples || []; err = ''; } catch (e) { err = e.message; }
  }
  load();
  const timer = setInterval(() => { if (!document.hidden) load(); }, 60000);
  onDestroy(() => clearInterval(timer));
  const line = (v) => v.map((y, i) => `${(i / Math.max(1, v.length - 1)) * 100},${40 - (Math.min(100, y) / 100) * 40}`).join(' ');
  $: series = [
    { name: 'Memory used', cls: 'spark-mem', values: samples.map((s) => s.mem), warn: 90 },
    { name: 'Disk used', cls: 'spark-disk', values: samples.map((s) => s.disks[inst.id] ?? 0), warn: 85 },
  ];
  $: now = samples[samples.length - 1]?.tps?.[inst.id];
  $: measured = samples.some((s) => s.tps?.[inst.id] != null);
  // Times without a reading stay as gaps in the graph.
  $: parts = samples.reduce((all, s, i) => {
    const v = s.tps?.[inst.id];
    if (v == null) all.push([]);
    else all[all.length - 1].push(`${(i / Math.max(1, samples.length - 1)) * 100},${40 - (Math.min(20, v) / 20) * 40}`);
    return all;
  }, [[]]).filter((p) => p.length);
  $: last = samples[samples.length - 1];
  $: alerts = last ? series.filter((s) => s.values[s.values.length - 1] >= s.warn) : [];
</script>
<div class="card">
  <h2>History (up to 24 hours)</h2>
  {#if err}<div class="err" role="alert">{err}</div>{/if}
  {#each alerts as a}<div class="err" role="alert">Warning: {a.name.toLowerCase()} is at {Math.round(a.values[a.values.length - 1])}%.</div>{/each}
  {#if samples.length < 2}<p class="mute">Collecting data. A graph appears after about two minutes.</p>
  {:else}{#each series as s}
    <p class="history-metric">{s.name}: {Math.round(s.values[s.values.length - 1])}%</p>
    <svg class="spark" viewBox="0 0 100 40" preserveAspectRatio="none" role="img" aria-label={`${s.name} over time`}>
      <polyline class="spark-line {s.cls}" points={line(s.values)} />
    </svg>
  {/each}{/if}
  {#if measured}<p class="history-metric">TPS (20 is normal): {now == null ? '—' : now.toFixed(1)}</p>
    <svg class="spark" viewBox="0 0 100 40" preserveAspectRatio="none" role="img" aria-label="TPS over time">{#each parts as p}<polyline class="spark-line spark-tps" points={(p.length > 1 ? p : [p[0], p[0]]).join(' ')} />{/each}</svg>
  {:else}<p class="mute">TPS appears after about two minutes on a running server with RCON.</p>{/if}
  <p class="mute">Recorded once a minute in memory; it starts again when the panel restarts. Warnings show on this page only. Live readings every 3 seconds are kept for 24 hours and saved per day under Maintenance.</p>
</div>
