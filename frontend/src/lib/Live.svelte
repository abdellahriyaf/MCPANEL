<script>
  import { onDestroy } from 'svelte';
  import { api } from '../api.js';
  export let inst;
  export let embedded = false;
  const RANGES = [
    ['today', 'Today'], ['12h', '12h'], ['6h', '6h'], ['1h', '1h'],
    ['30m', '30m'], ['10m', '10m'], ['1m', '1m'], ['sec', 'Seconds'],
  ];
  const LABEL = Object.fromEntries(RANGES);
  // Chart box in viewBox units. The frame runs exactly from edge to edge of the plot.
  const VBW = 680, L = 52, R = 648, T = 14, B = 226, PW = R - L, PH = B - T;
  const Y_TICKS = [0, 0.25, 0.5, 0.75, 1];
  const TICK_STEPS = [1, 2, 5, 10, 15, 30, 60, 120, 300, 600, 900, 1800, 3600, 7200, 10800, 21600].map((s) => s * 1000);
  const pad = (n) => String(n).padStart(2, '0');
  const clock = (t) => { const d = new Date(t); return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`; };
  const stamp = (t) => { const d = new Date(t); return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${clock(t)}`; };

  let rangeKey = '1h';
  let samples = [], latest = null, hasTps = false, loaded = false, err = '';
  let tStart = 0, tEnd = 0, zoomF = 1;
  let hover = null, pinned = null, svg = null, timer = null, seq = 0, curId = '', curKey = '';
  let drag = false, dragMoved = false, down = null;

  const pollMs = (k) => (k === 'sec' || k === '1m' ? 3000 : k === '10m' || k === '30m' ? 10000 : k === '1h' ? 30000 : 60000);
  async function read() {
    if (document.hidden) return;
    const mine = ++seq, id = inst.id, key = rangeKey;
    try {
      const r = await api('GET', `/api/instances/${id}/live/history?range=${key}`);
      if (mine !== seq || id !== inst.id || key !== rangeKey) return;
      samples = Array.isArray(r.samples) ? r.samples : [];
      latest = r.latest || null;
      hasTps = !!r.hasTps;
      tStart = r.from || 0; tEnd = r.to || 0;
      loaded = true; err = '';
    } catch (e) {
      if (mine === seq && id === inst.id && key === rangeKey) err = e.message;
    }
  }
  function arm(ms) { if (timer) clearInterval(timer); timer = setInterval(read, ms); }
  $: if (inst.id !== curId || rangeKey !== curKey) {
    curId = inst.id; curKey = rangeKey;
    samples = []; latest = null; hasTps = false; loaded = false; err = '';
    tStart = 0; tEnd = 0; zoomF = 1;
    hover = null; pinned = null; drag = false; down = null; dragMoved = false;
    read();
    arm(pollMs(rangeKey));
  }
  onDestroy(() => { if (timer) clearInterval(timer); });

  $: span = tEnd - tStart;
  $: viewStart = span > 0 ? tEnd - span * zoomF : tStart;
  $: visible = tEnd > tStart ? samples.filter((p) => p.t >= viewStart && p.t <= tEnd) : samples;
  $: top = Math.max(4, visible.reduce((m, p) => (typeof p.load === 'number' && p.load > m ? p.load : m), 0));
  $: series = [
    { name: 'TPS', key: 'tps', top: 20, text: (v) => v.toFixed(1) },
    { name: 'Memory', key: 'mem', top: 100, text: (v) => `${Math.round(v)}%` },
    { name: 'CPU load', key: 'load', top, text: (v) => v.toFixed(2) },
  ];
  $: last = latest || samples[samples.length - 1] || null;
  $: if (pinned !== null && !visible.some((p) => p.t === pinned)) pinned = null;
  $: if (hover !== null && !visible.some((p) => p.t === hover)) hover = null;
  $: selT = pinned ?? hover;
  $: sel = selT == null ? null : visible.find((p) => p.t === selT) || null;
  $: withSec = tEnd > viewStart && tEnd - viewStart <= 10 * 60 * 1000;
  function zoomIn() { zoomF = Math.max(0.04, zoomF * 0.6); hover = null; }
  function zoomOut() { zoomF = zoomF / 0.6 >= 0.999 ? 1 : zoomF / 0.6; hover = null; }
  const durText = (ms) => (ms >= 3600000 ? `${(ms / 3600000).toFixed(1)} h` : ms >= 60000 ? `${(ms / 60000).toFixed(1)} min` : `${Math.max(1, Math.round(ms / 1000))} sec`);
  $: zoomNote = zoomF < 1 && tEnd > viewStart ? `, zoomed to the last ${durText(tEnd - viewStart)}` : '';
  const fmt = (v, s) => (typeof v === 'number' ? s.text(v) : '—');
  const X = (t) => (tEnd > viewStart ? L + ((t - viewStart) / (tEnd - viewStart)) * PW : L);
  const Y = (v, s) => T + (1 - Math.max(0, Math.min(s.top, v)) / s.top) * PH;
  // Time ticks at round local-time intervals chosen for the visible time window.
  $: xTicks = (() => {
    if (!(tEnd > viewStart)) return [];
    const want = (tEnd - viewStart) / 6;
    const step = TICK_STEPS.find((s) => s >= want) || TICK_STEPS[TICK_STEPS.length - 1];
    const off = new Date(viewStart).getTimezoneOffset() * 60000;
    const out = [];
    for (let t = Math.ceil((viewStart - off) / step) * step + off; t <= tEnd; t += step) out.push(t);
    return out.slice(0, 10);
  })();
  function buildPaths(list, pts) {
    return list.map((s) => {
      const segs = []; let cur = [];
      for (const p of pts) {
        if (typeof p[s.key] === 'number') cur.push(`${X(p.t).toFixed(1)},${Y(p[s.key], s).toFixed(1)}`);
        else if (cur.length) { segs.push(cur); cur = []; }
      }
      if (cur.length) segs.push(cur);
      return { ...s, segs };
    });
  }
  $: paths = buildPaths(series, visible);
  $: selX = sel ? X(sel.t) : 0;
  function pickAt(e) {
    if (!visible.length || !(tEnd > viewStart) || !svg) return null;
    const r = svg.getBoundingClientRect();
    if (!r.width) return null;
    const px = ((e.clientX - r.left) / r.width) * VBW;
    if (px < L - 12 || px > R + 12) return null;
    let best = null, dist = Infinity;
    for (const p of visible) {
      const d = Math.abs(X(p.t) - px);
      if (d < dist) { dist = d; best = p; }
    }
    return best;
  }
  function over(e) {
    const p = pickAt(e);
    if (drag) { if (p && p.t !== pinned) { pinned = p.t; dragMoved = true; } return; }
    hover = p ? p.t : null;
  }
  function leave() { if (!drag) hover = null; }
  function downAt(e) {
    const p = pickAt(e); if (!p) return;
    drag = true; dragMoved = false; down = { t: p.t, before: pinned };
    pinned = p.t; hover = null;
    try { svg.setPointerCapture?.(e.pointerId); } catch { /* pointer capture is optional */ }
  }
  function release(e) {
    if (!drag) return;
    drag = false;
    try { svg.releasePointerCapture?.(e.pointerId); } catch { /* pointer capture is optional */ }
  }
  function clickAt(e) {
    const p = pickAt(e); if (!p) return;
    if (dragMoved) { dragMoved = false; down = null; return; }
    if (down && down.t === p.t) {
      if (down.before === p.t) pinned = null; // second click on the pinned point clears it
      down = null;
      return;
    }
    down = null;
    pinned = pinned === p.t ? null : p.t;
  }
  function key(e) {
    if (!visible.length) return;
    if (e.key === 'Escape') { pinned = null; hover = null; return; }
    if (e.key === 'Home') { e.preventDefault(); pinned = visible[0].t; hover = null; return; }
    if (e.key === 'End') { e.preventDefault(); pinned = visible[visible.length - 1].t; hover = null; return; }
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
    e.preventDefault();
    const at = pinned == null ? visible.length : visible.findIndex((p) => p.t === pinned);
    const step = e.key === 'ArrowLeft' ? -1 : 1;
    const i = Math.max(0, Math.min(visible.length - 1, (at < 0 ? visible.length : at) + step));
    pinned = visible[i].t; hover = null;
  }
  const axisLabel = (t) => (withSec ? clock(t) : clock(t).slice(0, 5));
  const rangeNote = (k) => (k === 'sec' ? 'the last 3 minutes' : k === 'today' ? 'today since 00:00' : `the last ${k}`);
</script>
<div class={embedded ? 'perf-embed' : 'card'}>
  {#if !embedded}<div class="card-head"><div><h2>Live performance</h2><p class="page-sub">TPS, memory and CPU load with saved readings.</p></div></div>{/if}
  {#if err}<div class="err" role="alert">{err}</div>{/if}
  <p class="perf-legend" aria-label="Latest values">
    {#each series as s (s.key)}<span class="perf-key perf-{s.key}"><i class="perf-dot"></i>{s.name}: <b>{last && typeof last[s.key] === 'number' ? fmt(last[s.key], s) : '—'}</b></span>{/each}
  </p>
  <div class="perf-bar">
    <div class="perf-presets" role="group" aria-label="Time range">
      {#each RANGES as [key, name] (key)}
        <button class="perf-range" class:active={rangeKey === key} aria-pressed={rangeKey === key} on:click={() => (rangeKey = key)}>{name}</button>
      {/each}
    </div>
    <div class="perf-zoom" role="group" aria-label="Chart zoom">
      <button class="mc-btn xs" aria-label="Zoom out" title="Zoom out" disabled={zoomF >= 1} on:click={zoomOut}>−</button>
      <button class="mc-btn xs" aria-label="Zoom in" title="Zoom in" disabled={zoomF <= 0.05} on:click={zoomIn}>+</button>
    </div>
  </div>
  {#if loaded && !hasTps && samples.length}<p class="mute perf-note">No TPS readings in this range. TPS is recorded while the server runs and RCON is reachable.</p>{/if}
  <div class="perf-chartbox">
    <!-- svelte-ignore a11y-no-noninteractive-tabindex a11y-no-noninteractive-element-interactions -->
    <svg class="perfchart" bind:this={svg} viewBox="0 0 {VBW} 280" role="img" tabindex="0" aria-label={`Live performance chart over ${LABEL[rangeKey]}. Use the left and right arrow keys to read points; press Escape to clear.`}
      on:pointermove={over} on:pointerleave={leave} on:pointerdown={downAt} on:pointerup={release} on:pointercancel={release} on:click={clickAt} on:keydown={key}>
      <rect x={L} y={T} width={PW} height={PH} class="perf-bg" />
      {#each Y_TICKS as f}
        <line x1={L} x2={R} y1={T + (1 - f) * PH} y2={T + (1 - f) * PH} class="perf-grid" />
        <text x={L - 8} y={T + (1 - f) * PH + 3} text-anchor="end" class="perf-axis">{Math.round(f * 100)}%</text>
      {/each}
      {#each xTicks as t (t)}
        <line x1={X(t)} x2={X(t)} y1={T} y2={B} class="perf-grid" />
        <text x={X(t)} y={B + 16} text-anchor="middle" class="perf-axis">{axisLabel(t)}</text>
      {/each}
      <rect x={L} y={T} width={PW} height={PH} class="perf-frame" />
      <text x={(L + R) / 2} y={B + 35} text-anchor="middle" class="perf-axis">Time</text>
      {#each paths as s (s.key)}
        {#each s.segs as g, i (i)}{#if g.length > 1}<polyline points={g.join(' ')} class="perf-line perf-{s.key}" />{:else}<circle cx={g[0].split(',')[0]} cy={g[0].split(',')[1]} r="4" class="perf-point perf-fill-{s.key}" />{/if}{/each}
      {/each}
      {#if !visible.length}<text x={(L + R) / 2} y={(T + B) / 2} text-anchor="middle" class="perf-axis">{loaded ? 'No readings in this range yet.' : 'Loading…'}</text>{/if}
      {#if sel}
        <line x1={selX} x2={selX} y1={T} y2={B} class="perf-guide" />
        {#each series as s (s.key)}
          {#if typeof sel[s.key] === 'number'}<circle cx={selX} cy={Y(sel[s.key], s)} r="4.5" class="perf-point perf-fill-{s.key}" />{/if}
        {/each}
      {/if}
    </svg>
  </div>
    <p class="perf-readout" aria-live="polite">
    {#if sel}
      <b>Selected {stamp(sel.t)}</b>
      {#each series as s (s.key)}<span class="perf-key perf-{s.key}"><i class="perf-dot"></i>{s.name}: <b>{fmt(sel[s.key], s)}</b></span>{/each}
      {#if pinned !== null}<button class="mc-btn xs" on:click={() => (pinned = null)}>Clear</button>{/if}
    {:else}
      <span class="mute">Point at the chart, click or drag to pin a reading, or focus it and use the left and right arrow keys.</span>
    {/if}
    </p>
  <p class="mute perf-sub">Showing {rangeNote(rangeKey)}{zoomNote}. One reading every 3 seconds; each finished day is saved on the panel as <code>perf/YYYY-MM-DD.jsonl</code> (kept 31 days). Memory and CPU are for the whole machine. The shared vertical axis shows memory percent; TPS is scaled to 20 and CPU load to its peak, and exact values appear above.</p>
</div>
