<script>
  import { assetURL, itemIcon } from '../items.js';
  import CREATIVE from '../creative-tabs.json';
  export let reg = null;        // the server's registry (items, tabs, notes)
  export let regErr = '';
  export let custom = [];
  export let server = '';
  export let owner = false;
  export let onmagic = null;
  export let ongrab;            // (id, count, drag) arms or picks up an item
  export let onremove = null;   // removes the uploaded export

  // The game's own creative tabs and order (Minecraft 26.1), used when no export lists them.
  // Only items this server has are shown.
  const ICONS = ['bricks', 'cyan_wool', 'grass_block', 'crafting_table', 'redstone', 'iron_axe', 'golden_sword', 'apple', 'iron_ingot', 'creeper_spawn_egg'];
  const PER_PAGE = 14;
  function groups(list) {
    const have = new Map(list.map((it) => [it.id, it]));
    const used = new Set();
    const out = [];
    Object.entries(CREATIVE).forEach(([name, names], i) => {
      const items = names.map((n) => 'minecraft:' + n).filter((id) => have.has(id));
      items.forEach((id) => used.add(id));
      if (items.length) out.push({ id: 'panel:' + name, name, icon: ICONS[i], mod: false, items });
    });
    const rest = new Map();
    for (const { id } of list) {
      if (used.has(id)) continue;
      const [ns] = id.split(':');
      const key = ns === 'minecraft' ? 'Not in the creative list' : ns;
      if (!rest.has(key)) rest.set(key, { id: 'panel:' + key, name: key, icon: id.split(':')[1], mod: ns !== 'minecraft', items: [] });
      rest.get(key).items.push(id);
    }
    return [...out, ...rest.values()];
  }
  // Vanilla tabs fill the first pages; mod tabs start on a page of their own.
  function chunk(list) {
    const out = [];
    for (const part of [list.filter((t) => !t.mod), list.filter((t) => t.mod)]) {
      for (let i = 0; i < part.length; i += PER_PAGE) out.push(part.slice(i, i + PER_PAGE));
    }
    return out;
  }
  const tabIcon = (t) => assetURL((t.icon || t.items[0] || 'chest').split(':').pop());
  let find = '', count = 1, tabId = '', page = 0, msg = '';
  $: items = (reg && reg.items) || [];
  $: tabs = reg && reg.tabs && reg.tabs.length ? reg.tabs : groups(items);
  $: activeTab = tabs.find((t) => t.id === tabId) || tabs[0] || null;
  $: query = find.trim().toLowerCase();
  $: byId = Object.fromEntries(items.map((it) => [it.id, it]));
  $: pool = query
    ? items.filter((it) => (it.name || '').toLowerCase().includes(query) || it.id.toLowerCase().includes(query))
    : activeTab ? activeTab.items.map((id) => byId[id]).filter(Boolean) : items;
  $: shown = reg && onmagic ? pool.flatMap((it) => expand(it)) : pool;
  $: tabPages = chunk(tabs);
  $: if (page > tabPages.length - 1) page = 0;
  // Variants sit where the plain item was, as in the creative menu. A click gives one to the player.
  const BOTTLES = { 'minecraft:potion': 'potion', 'minecraft:splash_potion': 'splash_potion', 'minecraft:lingering_potion': 'lingering_potion', 'minecraft:tipped_arrow': 'tipped_arrow' };
  const ROMAN = ['', 'I', 'II', 'III', 'IV', 'V'];
  function expand(it) {
    const form = BOTTLES[it.id];
    if (form && reg.potions && reg.potions.length) {
      return reg.potions.map((p) => ({ id: it.id, uid: `${it.id}#${p.id}`, name: `${it.name || form}: ${p.name}`, form, key: p.id, level: 0,
        badge: p.id.includes(':long_') ? '+' : p.id.includes(':strong_') ? 'II' : '',
        fx: assetURL('effect.' + ((p.effects && p.effects[0] && p.effects[0].effect) || p.id).split(':').pop()) }));
    }
    if (it.id === 'minecraft:enchanted_book' && reg.enchantments && reg.enchantments.length) {
      return reg.enchantments.flatMap((e) => Array.from({ length: e.maxLevel || 1 }, (_, i) => ({ id: it.id, uid: `${it.id}#${e.id}#${i}`,
        name: `${e.name} ${ROMAN[i + 1] || i + 1}`, form: 'enchanted_book', key: e.id, level: i + 1,
        badge: e.name.slice(0, 4) + ' ' + (ROMAN[i + 1] || i + 1) })));
    }
    return [it];
  }
  let given = '';
  async function giveVariant(it) {
    given = ''; msg = '';
    try {
      await onmagic({ kind: 'item', form: it.form, key: it.key, level: it.level, count: Math.min(64, Math.max(1, count || 1)) });
      given = `Gave ${it.name}.`;
    } catch (err) { msg = err.message; }
  }
  // Beds and banners have no flat picture in the game files, so the panel draws them.
  const DYE = { white: '#f9fffe', light_gray: '#9d9d97', gray: '#474f52', black: '#1d1d21', brown: '#835432', red: '#b02e26', orange: '#f9801d', yellow: '#fed83d', lime: '#80c71f', green: '#5e7c16', cyan: '#169c9c', light_blue: '#3ab3da', blue: '#3c44aa', purple: '#8932b8', magenta: '#c74ebd', pink: '#f38baa' };
  function drawn(id) {
    const m = /^minecraft:(.+)_(bed|banner)$/.exec(id);
    if (!m || !DYE[m[1]]) return '';
    const c = DYE[m[1]];
    const body = m[2] === 'bed'
      ? `<path fill="#6b4f2a" d="M1 11h2v3H1zM13 11h2v3h-2z"/><path fill="${c}" d="M1 7h14v4H1z"/><path fill="#e8e8e8" d="M2 5h4v3H2z"/><path fill="#0004" d="M1 10h14v1H1z"/>`
      : `<path fill="#6b4f2a" d="M7 1h2v15H7zM3 1h10v2H3z"/><path fill="${c}" d="M4 3h8v10H4z"/><path fill="#0003" d="M10 3h2v10h-2z"/>`;
    return 'data:image/svg+xml,' + encodeURIComponent(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16" shape-rendering="crispEdges">${body}</svg>`);
  }
  function pic(it) {
    const art = drawn(it.id);
    if (art && !(reg && reg.source === 'export' && it.icon)) return art;
    if (reg && reg.source === 'export' && it.icon) {
      return `/api/instances/${encodeURIComponent(server)}/registry/icon/${encodeURIComponent(it.icon)}`;
    }
    const k = it.id.replace('minecraft:', '').replace(':', '.');
    return custom.includes(k) ? assetURL(k) : itemIcon(it.id);
  }
  function nameOf(it) { return it.name || it.id; }
  async function remove() {
    if (!onremove) return;
    msg = '';
    try { await onremove(); }
    catch (err) { msg = err.message; }
  }
</script>

<div class="tools mcp allitems">
  <h3>All items</h3>
  {#if reg && items.length}
    <div class="row">
      <input bind:value={find} placeholder="Search items" aria-label="Search items" title="Drag an item onto a slot, or click it and then the slot" />
      <input type="number" min="1" max="99" bind:value={count} aria-label="Amount to give" />
    </div>
    {#if tabPages.length > 1}
      <div class="row pager">
        <button type="button" aria-label="Previous tab page" disabled={page <= 0} on:click={() => (page -= 1)}>‹</button>
        <b>{page + 1} / {tabPages.length}</b>
        <button type="button" aria-label="Next tab page" disabled={page >= tabPages.length - 1} on:click={() => (page += 1)}>›</button>
      </div>
    {/if}
    <div class="tabs small" role="tablist" aria-label="Creative tabs">
      {#each tabPages[page] || [] as t (t.id)}
        <button type="button" role="tab" aria-selected={activeTab && activeTab.id === t.id} aria-label={t.name} title={t.name} class:on={!query && activeTab && activeTab.id === t.id} on:click={() => { tabId = t.id; find = ''; }}><img alt="" width="28" height="28" src={tabIcon(t)} /></button>
      {/each}
    </div>
    <p class="tabname">{query ? 'Search' : activeTab ? activeTab.name : 'All items'} <small>{shown.length} items</small></p>
    {#if given}<p role="status">{given}</p>{/if}
    {#if msg}<p role="alert">{msg}</p>{/if}
    <div class="grid" aria-label="Items">
      {#each shown as it (it.uid || it.id)}
        <button type="button" title={`${nameOf(it)} (${it.id})`} aria-label={nameOf(it)} on:mousedown|preventDefault={() => ongrab(it.id, count, true, it.form ? { form: it.form, key: it.key, level: it.level } : null)} on:click={(e) => (it.form ? giveVariant(it) : e.detail === 0 && ongrab(it.id, count, false))}>
          <img alt="" width="28" height="28" draggable="false" loading="lazy" src={pic(it)} on:load={(e) => e.currentTarget.classList.toggle('cube', e.currentTarget.naturalWidth === 64)} on:error={(e) => (e.currentTarget.style.visibility = 'hidden')} />{#if it.fx}<img class="fx" alt="" src={it.fx} />{/if}{#if it.badge}<small class="word">{it.badge}</small>{/if}
        </button>
      {/each}
      {#each Array(Math.max(0, 45 - pool.length)) as _}<span class="blank" aria-hidden="true"></span>{/each}
    </div>
    {#if !pool.length}<p class="mute">No item matches your search.</p>{/if}
  {:else if regErr}
    <p class="err" role="alert">{regErr}</p>
  {:else if !reg}
    <p class="mute" role="status">Item data is loading…</p>
  {:else}
    <p role="status">No item list is loaded for this server. {reg.notes && reg.notes[0] ? reg.notes[0] : ''}</p>
  {/if}

  {#if reg && reg.notes && reg.notes.length}
    <details class="notes">
      <summary>Data notes ({reg.notes.length})</summary>
      <ul class="mute">{#each reg.notes as n}<li>{n}</li>{/each}</ul>
    </details>
  {/if}
  {#if owner && onremove && reg && reg.source === 'export'}
    <div class="row"><span class="mute">An old export zip is in use.</span><button type="button" on:click={remove}>Remove uploaded export</button></div>
  {/if}
  {#if msg}<p class="err" role="alert">{msg}</p>{/if}
</div>

<style>
  .allitems .grid .fx { position: absolute; right: 0; top: 0; width: 16px; height: 16px; }
  .allitems .grid button { position: relative; }
  .allitems .grid .word { position: absolute; left: 0; right: 0; bottom: 0; font-size: 9px; background: #000a; color: #fff; }
  .allitems h3 { margin: 0 0 8px; }
  .allitems .tabs.small { flex-wrap: wrap; gap: 4px; margin: 8px 0; }
  .allitems .tabs.small button { font-size: 12px; padding: 4px 8px; }
  .allitems .grid { display: flex; flex-wrap: wrap; gap: 4px; max-height: 276px; overflow-y: auto; align-content: flex-start; }
  .allitems .grid button { padding: 4px; min-width: 38px; height: 38px; width: 38px; }
  .allitems .grid img { image-rendering: pixelated; }
  .allitems .grid img:global(.cube) { image-rendering: auto; }
  .allitems .pager { justify-content: space-between; }
  .allitems .notes ul { margin: 6px 0 0; padding-left: 18px; }
</style>
