<script>
  import Confirm from './Confirm.svelte';
  import { onDestroy, tick } from 'svelte';
  import { api, csrfToken, checkAuth } from '../api.js';
  export let inst;
  let world = '', cells = [], shown = 0, failed = 0, box = '0 0 1 1', err = '', loading = true, run = 0, truncated = false, notice = '', noticeOk = false;
  let folder = '';
  const base = (i) => `/api/instances/${i}`;
  export let canConfig = true;
  const icons = { pin: '📍', home: '🏠', bed: '🛏️', portal: '🌀', spawner: '⚙️', villager: '🧑‍🌾', blaze: '🔥', skeleton: '💀', zombie: '🧟', spider: '🕷️', cave_spider: '🕸️', pillager: '🏹' };
  const label = (k) => k.replace('_', ' ').replace('cave spider', 'poison spider');
  let extra = [], level = null, levelText = null, dim = 'overworld', biomes = false, marks = [], markErr = '', edit = null, spot = null, kind = 'pin', copied = '', saved = '', size = { w: 0, h: 0 }, editCard, hidden = {}, view = null, svg, drag = null, moved = false, at = null, exporting = false;
  async function loadMarks(id) {
    try { const r = await api('GET', `${base(id)}/marks`); if (id === inst.id) marks = r.marks || []; markErr = ''; }
    catch (e) { markErr = e.message; }
  }
  async function send(body) {
    saved = '';
    try { marks = (await api('POST', `${base(inst.id)}/marks`, body)).marks; edit = null; markErr = ''; saved = body.delete ? 'Mark deleted.' : 'Mark saved.'; }
    catch (e) { markErr = e.message; }
  }
  let grid = false, picking = false, sel = [];
  function toggleChunk(p) {
    const x = Math.floor(p.x / 16), z = Math.floor(p.z / 16), k = `${x},${z}`;
    sel = sel.some((c) => c.k === k) ? sel.filter((c) => c.k !== k) : [...sel, { k, x, z }];
  }
  async function downloadChunks() {
    exporting = true; notice = ''; noticeOk = false;
    try {
      const xs = sel.map((c) => c.x), zs = sel.map((c) => c.z);
      const x0 = Math.min(...xs), z0 = Math.min(...zs);
      const w = (Math.max(...xs) - x0 + 1) * 16, h = (Math.max(...zs) - z0 + 1) * 16;
      const k = Math.min(8, 4096 / Math.max(w, h));
      const cv = document.createElement('canvas');
      cv.width = Math.ceil(w * k); cv.height = Math.ceil(h * k);
      const g = cv.getContext('2d');
      g.imageSmoothingEnabled = false;
      let missing = 0;
      for (const c of cells) {
        const mine = sel.filter((s) => Math.floor(s.x / 32) === c.x && Math.floor(s.z / 32) === c.z);
        if (!mine.length) continue;
        const img = new Image();
        img.src = tile(c);
        try { await img.decode(); } catch { missing += 1; continue; }
        for (const s of mine) g.drawImage(img, (s.x - c.x * 32) * 16, (s.z - c.z * 32) * 16, 16, 16, (s.x - x0) * 16 * k, (s.z - z0) * 16 * k, 16 * k, 16 * k);
      }
      const blob = await new Promise((yes) => cv.toBlob(yes, 'image/png'));
      if (!blob) throw new Error('The picture could not be made.');
      const a = document.createElement('a');
      a.href = URL.createObjectURL(blob); a.download = `chunks-${dim}.png`; a.click();
      setTimeout(() => URL.revokeObjectURL?.(a.href), 1000);
      if (missing) notice = `${missing} areas are missing from the picture.`;
    } catch (e) { notice = e.message; }
    exporting = false;
  }
  // The selected chunks as region files in a zip, to copy into another world.
  async function exportChunks() {
    exporting = true; notice = ''; noticeOk = false;
    try {
      const res = await fetch(`${base(inst.id)}/map/export`, {
        method: 'POST', credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrfToken() },
        body: JSON.stringify({ dim, chunks: sel.map((c) => [c.x, c.z]) }),
      });
      checkAuth(res);
      if (!res.ok) {
        let msg = `Request failed (${res.status})`;
        try { msg = (await res.json()).error || msg; } catch { /* not JSON */ }
        throw new Error(msg);
      }
      const blob = await res.blob();
      const a = document.createElement('a');
      a.href = URL.createObjectURL(blob); a.download = `chunks-${dim}.zip`; a.click();
      setTimeout(() => URL.revokeObjectURL?.(a.href), 1000);
      const miss = Number(res.headers.get('X-Chunks-Missing') || 0);
      notice = miss ? `Chunks exported, but ${miss} selected ${miss === 1 ? 'chunk was' : 'chunks were'} not found in the world files.` : 'Chunks exported as a zip of region files.';
      noticeOk = true;
    } catch (e) { notice = e.message; }
    exporting = false;
  }
  const nums = (b) => b.split(' ').map(Number);
  // Expand a view rectangle to the map box's shape, so the map and its grid fill the box
  // from border to border instead of leaving empty strips on the sides.
  function fitBox(r, a) {
    if (!a || !(r[2] > 0) || !(r[3] > 0)) return r;
    const [x, y, w, h] = r;
    if (w / h < a) { const nw = h * a; return [x - (nw - w) / 2, y, nw, h]; }
    if (w / h > a) { const nh = w / a; return [x, y - (nh - h) / 2, w, nh]; }
    return r;
  }
  function zoom(f, c) {
    const [x, y, w, h] = view ? nums(view) : full;
    const k = Math.min(Math.max(f, 64 / w), (full[2] * 2) / w);
    const px = c ? c.x : x + w / 2, py = c ? c.z : y + h / 2;
    view = `${px - (px - x) * k} ${py - (py - y) * k} ${w * k} ${h * k}`;
  }
  function world_(e) {
    const m = svg.getScreenCTM?.();
    if (!m) return null;
    return { x: Math.floor((e.clientX - m.e) / m.a), z: Math.floor((e.clientY - m.f) / m.d) };
  }
  function wheel(e) { e.preventDefault(); zoom(e.deltaY > 0 ? 1.25 : 0.8, world_(e)); }
  // Two fingers zoom around the point between them.
  let fingers = new Map(), gap = 0;
  const spread = () => { const [a, b] = [...fingers.values()]; return { d: Math.hypot(a.x - b.x, a.y - b.y), clientX: (a.x + b.x) / 2, clientY: (a.y + b.y) / 2 }; };
  function lift(e) { fingers.delete(e.pointerId); drag = null; gap = 0; }
  function down(e) {
    if (e.pointerType === 'touch') {
      if (e.isPrimary) fingers.clear();
      fingers.set(e.pointerId, { x: e.clientX, y: e.clientY });
      if (fingers.size === 2) { gap = spread().d; drag = null; moved = true; return; }
    }
    // Mouse: the middle button moves the map, the left button only clicks.
    if (e.pointerType === 'mouse') { moved = false; if (e.button === 1) drag = { x: e.clientX, y: e.clientY }; return; }
    if (e.button > 0) return; drag = { x: e.clientX, y: e.clientY }; moved = false; }
  function move(e) {
    if (fingers.has(e.pointerId)) {
      fingers.set(e.pointerId, { x: e.clientX, y: e.clientY });
      if (fingers.size === 2) {
        const s = spread(), c = world_(s);
        if (gap && s.d) zoom(gap / s.d, c);
        gap = s.d;
        return;
      }
    }
    at = world_(e);
    const m = svg.getScreenCTM?.();
    if (!drag || !m) return;
    const dx = e.clientX - drag.x, dy = e.clientY - drag.y;
    if (!moved && Math.hypot(dx, dy) < 4) return;
    const [x, y, w, h] = view ? nums(view) : full;
    view = `${x - dx / m.a} ${y - dy / m.d} ${w} ${h}`;
    drag = { x: e.clientX, y: e.clientY }; moved = true;
  }
  // A click that was not a drag picks the spot and offers what to do there.
  function click(e) {
    const p = world_(e);
    if (moved || !p) return;
    if (picking || e.ctrlKey || e.metaKey) { toggleChunk(p); spot = null; return; }
    spot = p; copied = '';
  }
  async function newMark(m) {
    edit = { id: '', dim, comment: '', ...m }; spot = null;
    await tick();
    editCard?.scrollIntoView?.({ block: 'nearest', behavior: 'smooth' });
  }
  async function copy(text) {
    try { await navigator.clipboard.writeText(text); copied = 'Copied.'; return; } catch { /* plain http has no clipboard */ }
    const t = document.createElement('textarea');
    t.value = text; document.body.appendChild(t); t.select();
    let ok = false;
    try { ok = document.execCommand('copy'); } catch { /* not supported */ }
    t.remove();
    copied = ok ? 'Copied.' : 'Could not copy. Select the numbers above instead.';
  }
  // The size of the map on screen, so that marks can stay the same size at every zoom.
  function measure(node) {
    const read = () => { const r = node.getBoundingClientRect(); size = { w: r.width, h: r.height }; };
    read();
    if (!window.ResizeObserver) return {};
    const o = new ResizeObserver(read);
    o.observe(node);
    return { destroy: () => o.disconnect() };
  }
  // A white badge with a dark edge and a shadow, so a mark shows on any ground.
  function badge(g, x, y, s, icon, name) {
    g.textAlign = 'center'; g.textBaseline = 'middle';
    g.beginPath(); g.arc(x + 2 * s, y + 3 * s, 14 * s, 0, 2 * Math.PI); g.fillStyle = 'rgba(0,0,0,.45)'; g.fill();
    g.beginPath(); g.arc(x, y, 13 * s, 0, 2 * Math.PI); g.fillStyle = '#fff'; g.fill();
    g.lineWidth = 2.5 * s; g.strokeStyle = '#111'; g.stroke();
    g.font = `${16 * s}px sans-serif`; g.fillStyle = '#000'; g.fillText(icon, x, y + s);
    g.font = `bold ${13 * s}px sans-serif`; g.lineWidth = 4 * s; g.lineJoin = 'round';
    g.strokeText(name, x, y + 25 * s); g.fillStyle = '#fff'; g.fillText(name, x, y + 25 * s);
  }
  // The other side of a Nether portal: Overworld / 8 = Nether. The End has no link.
  const other = (d, x, z) => d === 'overworld' ? `Nether ${Math.floor(x / 8)}, ${Math.floor(z / 8)}` : d === 'nether' ? `Overworld ${x * 8}, ${z * 8}` : '';
  const chunk = (x, z) => `chunk ${Math.floor(x / 16)}, ${Math.floor(z / 16)}`;
  function setLevel(v) {
    if (v !== null && !(Number.isInteger(v) && v >= -2032 && v <= 2031)) { err = 'Y must be a whole number from -2032 to 2031.'; return; }
    level = v; levelText = v;
  }
  function goto(m) { if (m.dim !== dim) { level = levelText = null; } dim = m.dim; const w = 512; view = `${m.x - w / 2} ${m.z - w / 2} ${w} ${w}`; }
  async function download() {
    exporting = true; notice = ''; noticeOk = false;
    let missing = 0;
    try {
      const xs = cells.reduce((a, c) => [Math.min(a[0], c.x), Math.min(a[1], c.z), Math.max(a[2], c.x), Math.max(a[3], c.z)], [Infinity, Infinity, -Infinity, -Infinity]);
      const w = (xs[2] - xs[0] + 1) * 512, h = (xs[3] - xs[1] + 1) * 512;
      const k = Math.min(1, 4096 / Math.max(w, h));
      const cv = document.createElement('canvas');
      cv.width = Math.ceil(w * k); cv.height = Math.ceil(h * k);
      const g = cv.getContext('2d');
      g.imageSmoothingEnabled = false;
      for (const c of cells) {
        const img = new Image();
        img.src = tile(c);
        try { await img.decode(); } catch { missing += 1; continue; }
        g.drawImage(img, (c.x - xs[0]) * 512 * k, (c.z - xs[1]) * 512 * k, 512 * k, 512 * k);
      }
      const s = Math.min(Math.max(Math.max(cv.width, cv.height) / 1200, 1), 3);
      for (const m of shownMarks) badge(g, (m.x - xs[0] * 512) * k, (m.z - xs[1] * 512) * k, s, icons[m.kind], m.name);
      const blob = await new Promise((ok) => cv.toBlob(ok, 'image/png'));
      if (!blob) throw new Error('The picture could not be made.');
      const a = document.createElement('a');
      a.href = URL.createObjectURL(blob); a.download = `map-${dim}${biomes ? '-biomes' : level === null ? '' : `-y${level}`}.png`; a.click();
      setTimeout(() => URL.revokeObjectURL?.(a.href), 1000);
      if (missing) notice = `The picture was saved, but ${missing} of ${cells.length} areas are missing from it.`;
    } catch (e) { notice = e.message; }
    exporting = false;
  }
  const tile = (c) => `${base(inst.id)}/map/tile?x=${c.x}&z=${c.z}&v=${c.modTime}&w=${encodeURIComponent(world)}&dim=${dim}${!biomes && level !== null ? `&y=${level}` : ''}${biomes ? '&biomes=1' : ''}`;
  async function load(id, d) { // also run again when the level changes, to redraw
    const mine = ++run;
    err = ''; cells = []; shown = 0; failed = 0; loading = true; truncated = false; notice = ''; noticeOk = false;
    try {
      const r = await api('GET', `${base(id)}/map${d === 'overworld' ? '' : `?dim=${d}`}`);
      if (mine !== run) return;
      world = r.world; folder = r.folder || ''; extra = r.dimensions || []; truncated = r.truncated;
      // Areas near spawn are drawn first.
      cells = [...r.regions].sort((a, b) => Math.hypot(a.x + 0.5, a.z + 0.5) - Math.hypot(b.x + 0.5, b.z + 0.5));
      if (cells.length) {
        // A loop, not Math.min(...list): a huge world has too many areas to pass as arguments.
        let x = Infinity, z = Infinity, maxX = -Infinity, maxZ = -Infinity;
        for (const c of cells) {
          x = Math.min(x, c.x); z = Math.min(z, c.z);
          maxX = Math.max(maxX, c.x); maxZ = Math.max(maxZ, c.z);
        }
        const w = maxX - x + 1, h = maxZ - z + 1;
        box = `${x * 512} ${z * 512} ${w * 512} ${h * 512}`;
      }
    } catch (e) { if (mine === run) err = e.message; }
    if (mine === run) loading = false;
  }
  // Tiles are asked for one after another, so the rest of the panel stays responsive.
  function next(bad) { shown += 1; if (bad) failed += 1; }
  let players = [], unmark = null;
  $: if (unmark && unmark.sid !== inst.id) unmark = null;
  async function track() {
    if (document.hidden) return;
    if (inst.state && inst.state !== 'active') { players = []; return; }
    try {
      const r = await api('GET', `${base(inst.id)}/players`);
      players = r.bridgeFresh ? (r.livePlayers || []).filter((p) => p.dimension === (dim === 'overworld' ? 'minecraft:overworld' : dim.includes(':') ? dim : `minecraft:the_${dim}`)) : [];
    } catch { players = []; }
  }
  const timer = setInterval(track, 5000);
  onDestroy(() => clearInterval(timer));
  $: id = inst.id;
  $: id, (players = [], track());
  $: level, biomes, load(id, dim);
  $: loadMarks(id);
  $: id, (view = null, edit = null, spot = null);
  $: dim, (spot = null);
  $: id, dim, (sel = []);
  $: step = px <= 2 ? 16 : 512;
  // Axis numbers: a round spacing of at least 90 screen pixels.
  $: gap_ = 16 * 2 ** Math.max(0, Math.ceil(Math.log2((90 * px) / 16)));
  const ticks = (from, len, g) => Array.from({ length: Math.min(60, Math.floor(len / g) + 1) }, (_, i) => (Math.ceil(from / g) + i) * g).filter((v) => v <= from + len);
  $: shownMarks = marks.filter((m) => m.dim === dim && !hidden[m.kind]);
  // Map blocks per screen pixel.
  $: shape = nums(view || box);
  $: full = size.w && size.h ? fitBox(nums(box), size.w / size.h) : nums(box);
  $: vis = size.w && size.h ? fitBox(shape, size.w / size.h) : shape;
  // Map blocks per screen pixel.
  $: px = size.w && size.h ? vis[2] / size.w : shape[2] / 800;
</script>
<svelte:window on:keydown={(e) => e.key === 'Escape' && (spot = null)} />
<h1>Map</h1><p class="mute">Explored areas seen from above. Hold the middle mouse button (or drag with a finger) to move, scroll to zoom, click a spot for its coordinates and marks. To pick chunks for a picture or a chunk file, press Select chunks and click them. The Biomes button colours the map by biome instead of blocks. North is up. Changes appear after the server saves.</p>
<div class="card">
  <p class="row">
    <select bind:value={dim} on:change={() => { view = null; level = levelText = null; }} aria-label="Dimension"><option value="overworld">Overworld</option><option value="nether">Nether</option><option value="end">End</option>{#each extra as d}<option value={d}>{d}</option>{/each}</select>
    <button on:click={() => load(id, dim)} disabled={loading}>Refresh</button>
    <button class:primary={biomes} aria-pressed={biomes} title="Colour the map by biome instead of blocks" on:click={() => (biomes = !biomes)}>Biomes</button>
    <button on:click={() => zoom(0.7)} aria-label="Zoom in">+</button><button on:click={() => zoom(1.4)} aria-label="Zoom out">−</button>
    <button on:click={() => (view = null)}>Show all</button>
    {#if canConfig}<button on:click={() => newMark({ kind: 'pin', x: 0, z: 0, name: '' })}>Add by coordinates</button>{/if}
    <button on:click={download} disabled={!cells.length || shown < cells.length || exporting}>{exporting ? 'Making picture…' : 'Download image'}</button>
    <label><input type="checkbox" bind:checked={grid} /> Grid</label>
    <button class:primary={picking} aria-pressed={picking} on:click={() => { picking = !picking; spot = null; }}>Select chunks</button>
    {#if sel.length}<span class="mute">{sel.length} selected</span>
      <button on:click={downloadChunks} disabled={exporting}>Download picture</button>
      {#if canConfig}<button on:click={exportChunks} disabled={exporting}>Export chunks (.zip)</button>{/if}
      <button on:click={() => copy(sel.map((c) => c.k).join('; '))}>Copy chunk list</button><button on:click={() => (sel = [])}>Clear</button><span class="mute">{copied}</span>{/if}
  </p>
  <form class="row level" on:submit|preventDefault={() => setLevel(levelText)}>
    <label>Height (Y) <input type="number" min="-2032" max="2031" step="1" bind:value={levelText} placeholder="surface" disabled={biomes} /></label>
    <button disabled={biomes || levelText === null}>Show level</button>
    <button type="button" on:click={() => setLevel(null)} disabled={biomes || level === null}>Surface</button>
    {#if biomes}<span class="mute">Biome colours ignore height.</span>{:else}<span class="mute">{level === null ? '' : `Showing Y ${level} and below. Darker means further down.`}</span>{/if}
  </form>
  {#if err}<div class="err" role="alert">{err}</div>
  {:else if loading}<div class="empty">Reading the world…</div>
  {:else if !cells.length}<div class="empty">No explored areas yet.{#if folder} The panel looked for saved chunks in {folder}.{/if}</div>
  {:else}
    {#if notice}<div class={noticeOk ? 'ok' : 'err'} role={noticeOk ? 'status' : 'alert'}>{notice}</div>{/if}
    <p class="mute" aria-live="polite">{shown < cells.length ? `Drawing area ${shown + 1} of ${cells.length}. The first time can take a few minutes.` : `World “${world}”: ${cells.length} ${cells.length === 1 ? 'area' : 'areas'}.`}{failed ? ` ${failed} could not be drawn.` : ''}</p>
    {#if truncated}<p class="mute">This world is very large. Only the {cells.length} areas nearest its middle are shown.</p>{/if}
    <!-- svelte-ignore a11y-click-events-have-key-events a11y-no-noninteractive-element-interactions -->
    <div class="mapwrap">
    <svg bind:this={svg} use:measure viewBox={vis.join(' ')} preserveAspectRatio="xMidYMid meet" class="map" role="img" aria-label="Explored areas" style:touch-action="none" style:cursor="crosshair" style:image-rendering="pixelated" on:wheel={wheel} on:pointerdown={down} on:mousedown={(e) => e.button === 1 && e.preventDefault()} on:pointermove={move} on:pointerup={lift} on:pointerleave={lift} on:pointercancel={lift} on:click={click}>
      {#each cells.slice(0, shown + 1) as c (`${dim} ${level} ${biomes} ${world} ${c.x} ${c.z} ${c.modTime}`)}
        <image href={tile(c)} x={c.x * 512} y={c.z * 512} width="512" height="512" on:load={() => next(false)} on:error={() => next(true)}><title>x {c.x * 512} to {c.x * 512 + 511}, z {c.z * 512} to {c.z * 512 + 511}</title></image>
      {/each}
      {#if grid}<defs><pattern id="mapgrid" x="0" y="0" width={step} height={step} patternUnits="userSpaceOnUse"><path d="M{step} 0H0V{step}" fill="none" stroke="#000" stroke-opacity=".5" stroke-width={px}></path></pattern></defs>
        <rect x={vis[0]} y={vis[1]} width={vis[2]} height={vis[3]} fill="url(#mapgrid)" pointer-events="none"></rect>
        <g pointer-events="none" font-size={11 * px} fill="#fff" stroke="#000" stroke-width={3 * px} paint-order="stroke">
        {#each ticks(vis[0], vis[2], gap_) as v}<text x={v} y={vis[1] + 13 * px} text-anchor="middle">X {v}</text>{/each}
        {#each ticks(vis[1] + 20 * px, vis[3] - 20 * px, gap_) as v}<text x={vis[0] + 3 * px} y={v}>Z {v}</text>{/each}</g>{/if}
      <rect x={vis[0]} y={vis[1]} width={vis[2]} height={vis[3]} class="map-frame" pointer-events="none"></rect>
      {#each sel as c (c.k)}<rect x={c.x * 16} y={c.z * 16} width="16" height="16" fill="#ffd54a" fill-opacity=".4" stroke="#fff" stroke-width={px} pointer-events="none"></rect>{/each}
      {#each players as p (p.uuid)}<g><title>{p.name}: x {Math.floor(p.x)}, z {Math.floor(p.z)}</title>
        <circle cx={p.x} cy={p.z} r={7 * px} fill="#ff5d5d" stroke="#fff" stroke-width={2 * px}></circle>
        {#if p.uuid}<image href={`${base(inst.id)}/players/${p.uuid}/head`} x={p.x - 11 * px} y={p.z - 11 * px} width={22 * px} height={22 * px} on:error={(e) => e.currentTarget.remove()}></image>{/if}
        <text x={p.x} y={p.z + 24 * px} text-anchor="middle" font-size={11 * px} fill="#fff" stroke="#000" stroke-width={3 * px} paint-order="stroke">{p.name}</text></g>{/each}
      {#each shownMarks as k (k.id)}<g class="mark" transform="translate({k.x} {k.z}) scale({px})"><title>{k.name} ({k.x}, {k.z}{k.y == null ? '' : `, Y ${k.y}`})</title>
        <circle cx="2" cy="3" r="14" fill="#000" opacity=".45" /><circle r="13" fill="#fff" stroke="#111" stroke-width="2.5" />
        <text y="1" font-size="16" text-anchor="middle" dominant-baseline="middle">{icons[k.kind]}</text></g>{/each}
      {#if spot}<g class="spot" transform="translate({spot.x + 0.5} {spot.z + 0.5}) scale({px})" pointer-events="none">
        <path d="M-12 0H-4M4 0H12M0-12V-4M0 4V12" stroke="#000" stroke-width="5" /><path d="M-11 0H-5M5 0H11M0-11V-5M0 5V11" stroke="#fff" stroke-width="2" /></g>{/if}
    </svg>
    {#if spot}<div class="spotbox" role="group" aria-label="Selected spot">
      <p><b>X {spot.x}, Z {spot.z}</b> <span class="mute">{chunk(spot.x, spot.z)}{other(dim, spot.x, spot.z) ? ` · ${other(dim, spot.x, spot.z)}` : ''}</span></p>
      {#if canConfig}<p class="row"><select bind:value={kind} aria-label="Mark type">{#each Object.keys(icons) as k}<option value={k}>{icons[k]} {label(k)}</option>{/each}</select>
        <button on:click={() => newMark({ kind, y: level, x: spot.x, z: spot.z, name: label(kind) })}>Add mark here</button></p>{/if}
      <p class="row"><button on:click={() => copy(`${spot.x}, ${spot.z}`)}>Copy coordinates</button><button on:click={() => (spot = null)}>Close</button><span class="mute" aria-live="polite">{copied}</span></p>
    </div>{/if}
    </div>
    <p class="mute">{#if at}Block {at.x}, {at.z} · {chunk(at.x, at.z)} · region {Math.floor(at.x / 512)}, {Math.floor(at.z / 512)}{other(dim, at.x, at.z) ? ` · ${other(dim, at.x, at.z)}` : ''}{:else}Point at the map to see coordinates.{/if}</p>
    <p class="mute">{players.length ? `Players on the map: ${players.map((p) => p.name).join(', ')}` : 'No live player positions right now (turn on RCON in server.properties).'}</p>
  {/if}
</div>
{#if edit}
<div class="card" bind:this={editCard}><h2>{edit.id ? 'Edit mark' : 'New mark'}</h2>
  <p class="row"><select bind:value={edit.kind} aria-label="Type">{#each Object.keys(icons) as k}<option value={k}>{icons[k]} {label(k)}</option>{/each}</select>
    <select bind:value={edit.dim} aria-label="Mark dimension"><option value="overworld">Overworld</option><option value="nether">Nether</option><option value="end">End</option></select></p>
  <p class="row"><label>X <input type="number" bind:value={edit.x} /></label><label>Z <input type="number" bind:value={edit.z} /></label><label>Y (optional) <input type="number" bind:value={edit.y} /></label></p>
  <p class="row"><input bind:value={edit.name} maxlength="60" placeholder="Name" aria-label="Name" /><input bind:value={edit.comment} maxlength="500" placeholder="Comment" aria-label="Comment" /></p>
  <p class="row"><button disabled={!edit.name.trim()} on:click={() => send({ mark: edit })}>Save mark</button><button on:click={() => (edit = null)}>Cancel</button></p>
</div>{/if}
<div class="card"><h2>My marks</h2>
  {#if markErr}<div class="err" role="alert">{markErr}</div>{/if}{#if saved}<div class="ok" role="status">{saved}</div>{/if}
  <p class="row">{#each Object.keys(icons).filter((k) => marks.some((m) => m.kind === k)) as k}<label><input type="checkbox" checked={!hidden[k]} on:change={() => (hidden = { ...hidden, [k]: !hidden[k] })} /> {icons[k]} {label(k)}</label>{/each}</p>
  {#each marks as m (m.id)}
    <div class="row"><b>{icons[m.kind]} {m.name}</b><span class="mute">{m.dim}: {m.x}, {m.z}{m.y == null ? '' : `, Y ${m.y}`} · {chunk(m.x, m.z)}{other(m.dim, m.x, m.z) ? ` · ${other(m.dim, m.x, m.z)}` : ''}{m.comment ? ` · ${m.comment}` : ''}</span>
      <button on:click={() => goto(m)}>Show</button>{#if canConfig}<button on:click={() => (edit = { ...m })}>Edit</button><button on:click={() => (unmark = { id: m.id, sid: inst.id })}>Delete</button>{/if}</div>
  {:else}<p class="mute">No marks yet.</p>{/each}
</div>
{#if unmark}<Confirm title="Delete this mark?" body="It cannot be brought back." action="Delete" onYes={() => { const m = unmark; unmark = null; send({ delete: m.id }); }} onNo={() => (unmark = null)} />{/if}
