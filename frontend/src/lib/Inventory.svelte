<script>
  import { tick } from 'svelte';
  import Slot from './Slot.svelte';
  import Boxes from './Boxes.svelte';
  import AllItems from './AllItems.svelte';
  import Enchant from './Enchant.svelte';
  import Effects from './Effects.svelte';
  import { assetURL, itemIcon, itemName, maxStack, slotMap, HOTBAR, MAIN, ARMOR, OFFHAND, MODES } from '../items.js';
  const picture = (item, list) => {
    const shown = item.art || item.id;
    const k = shown.replace('minecraft:', '').replace(':', '.');
    return list.includes(k) ? assetURL(k) : itemIcon(shown);
  };
  export let iv;
  export let custom = [];
  export let onset = null;
  export let onmagic = null; // set for the owner only
  export let mcVersion = '';
  export let reg = undefined;      // server data (items, enchantments, effects, potions); undefined = no owner panels
  export let regErr = '';
  export let queue = [];           // effects waiting for this player's next login
  export let qErr = '';
  export let onremove = null;      // removes the uploaded export
  export let oncancel = null;      // (entry id) cancels a queued effect
  export let inspect = false;      // owner tools: items also feed the side panels; middle click copies
  export let server = '';          // server id, used for export icon URLs
  export let hands = false;        // true while an item is held or a change is running
  let giving = null, dragging = false, grabAt = null; // an item taken from the owner's list
  function give(at) {
    if (busy) return; // still armed: click again when the last change is done
    const g = giving;
    giving = null; dragging = false;
    if (g.variant) {
      msg = '';
      act(() => runMagic({ kind: 'item', ...g.variant, ender: at.ender, path: at.path, count: Math.min(64, g.count) }).catch((e) => (msg = e.message)));
      return;
    }
    act(() => send({ ...at, id: g.id, count: g.count }));
  }
  let tab = 'inv', chosen = null, opened = {}, id = '', count = 1, msg = '';
  $: inv = slotMap(iv.items);
  $: ender = slotMap(iv.enderChest);
  $: off = inv[OFFHAND[0]] || inv[OFFHAND[1]] || null;
  $: hearts = Math.max(0, Math.min(20, Math.ceil(iv.health || 0)));
  $: food = Math.max(0, Math.min(20, iv.food || 0));
  const fill = (v, n) => (v >= n * 2 + 2 ? '' : v === n * 2 + 1 ? 'half' : 'lost');
  const ten = [...Array(10).keys()];
  // the game's own picture when the panel has it
  const art = (list, kind, state) => {
    const n = `gui.${kind}_${state === 'lost' ? 'empty' : state || 'full'}`;
    return list.includes(n) ? `url(/api/item-assets/${n}.png)` : null;
  };
  const ghosts = ['helmet', 'chest', 'legs', 'boots'];

  function pick(at, item) {
    const key = JSON.stringify(at);
    chosen = { at, item, key };
    id = item ? item.id.replace('minecraft:', '') : '';
    count = item ? item.count || 1 : 1;
    msg = '';
    if (item && item.kind) opened = { ...opened, [key]: !opened[key] };
  }
  // keep the chosen slot across refreshes while it still holds the same item (its state stays fresh);
  // drop it when the slot is emptied or holds something else (live refresh, save, player change)
  function syncChosen() {
    if (!chosen) return;
    const now = itemAt(chosen.at) || null;
    const old = chosen.item || null;
    if (!now || !old || now.id !== old.id) { chosen = null; return; }
    if (JSON.stringify(now) !== JSON.stringify(old)) chosen = { ...chosen, item: now };
  }
  $: iv, syncChosen();
  const close = (at) => (opened = { ...opened, [JSON.stringify(at)]: false });
  async function send(body) {
    msg = '';
    try { await onset(body); }
    catch (e) { msg = e.message; }
  }
  // The mouse works like in the game. Held items stay in their slot on the server until put down.
  let hover = null;
  let held = null;   // {at, key, item, n, fresh, time}
  let drag = [];     // slot keys a button drag has passed over
  let paint = null;  // {button, at: [targets]}
  let shifting = false, busy = false, last = { key: '', time: 0 };
  let mouse = { x: 0, y: 0 };
  const K = JSON.stringify;
  $: hands = !!(held || busy || (giving && dragging));
  // the panel around us shifts "fixed" boxes, so the held item lives directly in the page
  const toBody = (node) => (document.body.appendChild(node), { destroy: () => node.remove() });
  const slot = (s, e = false) => ({ ender: e, path: [s] });
  const amount = (i) => (i ? i.count || 1 : 0);
  function itemAt(at) {
    let list = (at.ender ? iv.enderChest : iv.items) || [], it = null;
    for (const [d, p] of at.path.entries()) {
      it = (d && it.kind === 'bundle' ? list[p] : list.find((x) => x.slot === p)) || null;
      if (!it) return null;
      list = it.items || [];
    }
    return it;
  }
  async function act(fn) {
    if (busy) return;
    busy = true;
    try { await fn(); } finally { busy = false; }
  }
  // one server call; answers false when it was refused
  async function call(body) {
    await send(body);
    await tick();
    return !msg;
  }
  async function place(targets, n, stays = 0) { // stays: the share left in the source slot
    const h = held, before = amount(itemAt(h.at)), there = itemAt(targets[0]);
    // onto a stack of the same item only what fits goes in; the rest stays on the mouse, as in the game
    if (targets.length === 1 && there && there.id === h.item.id) n = Math.min(n, maxStack(there.id) - amount(there));
    if (n <= 0) return;
    const whole = targets.length === 1 && n >= before;
    const ok = await call(whole && (!there || there.id !== h.item.id) ? { from: h.at, ...targets[0] }
      : { from: h.at, ender: targets[0].ender, path: targets[0].path, to: targets, count: n });
    if (!ok) { held = null; return; }
    // a confirmed whole move leaves nothing on the mouse, even if the next reading is late
    if (whole && (!there || there.id === h.item.id && amount(there) + before <= 64)) { held = null; return; }
    const now = itemAt(h.at);
    // swapped with another item: that one is now on the mouse, as in the game
    if (whole && there && there.id !== h.item.id) held = now ? { ...h, item: now, n: amount(now), fresh: false } : null;
    else {
      const left = Math.min(h.n - (before - amount(now)) - stays, amount(now));
      held = left > 0 ? { ...h, item: now, n: left, fresh: false } : null;
    }
  }
  const wears = (id) => {
    const n = id.replace('minecraft:', '');
    if (/_helmet$|_head$|_skull$|^carved_pumpkin$/.test(n)) return 103;
    if (/_chestplate$|^elytra$/.test(n)) return 102;
    if (/_leggings$/.test(n)) return 101;
    if (/_boots$/.test(n)) return 100;
    return n === 'shield' ? -106 : null;
  };
  // Shift + click: the stack jumps to the other part of the inventory
  async function quick(at) {
    const item = itemAt(at);
    if (!item) return true;
    const [s] = at.path, nested = at.path.length > 1, worn = !nested && !at.ender && wears(item.id);
    if (typeof worn === 'number' && s !== worn && !itemAt(slot(worn))) return call({ from: at, ...slot(worn) });
    const order = at.ender || nested || s >= 100 || s < 0 ? [...MAIN, ...HOTBAR] : s < 9 ? MAIN : HOTBAR;
    const all = order.map((x) => slot(x));
    // one request per target, each for exactly what fits: an online server refuses anything larger
    let left = amount(item);
    for (const t of all) {
      const there = itemAt(t);
      if (!there || there.id !== item.id || there.data || there.tags || item.data || item.tags) continue;
      const n = Math.min(left, maxStack(item.id) - amount(there));
      if (n <= 0) continue;
      if (!(await call({ from: at, ender: false, path: t.path, to: [t], count: n }))) return false;
      if (!(left -= n)) return true;
    }
    const empty = all.find((t) => !itemAt(t));
    if (!empty) return true;
    return call(left === amount(item) ? { from: at, ...empty } : { from: at, ender: false, path: empty.path, to: [empty], count: left });
  }
  // Shift + double click: every stack of that item from the same part
  async function quickAll(at, id) {
    const [s] = at.path, part = at.ender ? [...Array(27).keys()] : s >= 0 && s < 9 ? HOTBAR : MAIN;
    for (const x of part) {
      const t = slot(x, at.ender), it = itemAt(t);
      if (it && it.id === id && !(await quick(t))) break;
    }
  }
  async function collect() {
    const h = held;
    if (!(await call({ from: h.at, collect: true }))) return;
    const now = itemAt(h.at);
    held = now ? { ...h, item: now, n: amount(now), fresh: false } : null;
  }
  // Middle click (creative): a full copy of the stack goes on the mouse. Nothing changes until it is put down.
  function copy(at, item) {
    // a copy is made from the item id alone, so anything carrying extra data would lose it
    if (item.kind || item.data || item.tags || item.enchants || item.art) { msg = 'This item has extra data, so a plain copy would lose it.'; return; }
    const max = maxStack(item.id);
    msg = '';
    held = { at, key: '', item: { id: item.id, count: max }, n: max, fresh: false, copy: true };
  }
  // put the copy into slots: each gets `each` items on top of what it already holds
  async function stamp(targets, each) {
    const h = held;
    for (const t of targets) {
      const there = itemAt(t);
      if (there && (there.id !== h.item.id || there.data || there.tags)) { msg = 'That slot holds something else.'; continue; }
      const add = Math.min(each, h.item.count - amount(there));
      if (add <= 0) continue;
      if (!(await call({ ...t, id: h.item.id, count: amount(there) + add }))) break;
    }
  }
  const fits = (t) => K(t) === held.key || !itemAt(t) || itemAt(t).id === held.item.id;
  const usable = (list) => (list.length > 1 ? list.filter(fits) : list);
  function down(button, at, item, shift) {
    if (giving && button === 0) { give(at); return; }
    if (button === 1 && inspect && onset) {
      if (!busy && !held && item) copy(at, item);
      else if (!busy && held?.copy) { paint = { button, at: [at] }; drag = [K(at)]; }
      return;
    }
    if (!onset || (button !== 0 && button !== 2)) { if (button === 0) pick(at, item); return; }
    if (busy) return;
    if (held?.copy) { paint = { button, at: [at] }; drag = [K(at)]; return; }
    const key = K(at), now = Date.now();
    const double = button === 0 && last.key === key && now - last.time < 300;
    last = { key, time: now, id: item ? item.id : last.id };
    if (shift && !held) {
      shifting = button === 0;
      if (double && last.id) act(() => quickAll(at, last.id));
      else if (item) act(() => quick(at));
      return;
    }
    if (!held) {
      if (!item) { if (button === 0) pick(at, item); return; }
      const all = item.count || 1;
      held = { at, key, item, n: button === 0 ? all : Math.ceil(all / 2), fresh: true };
      if (button === 0 && !item?.kind) { chosen = { at, item, key }; id = item.id.replace('minecraft:', ''); count = all; msg = ''; }
      return;
    }
    held = { ...held, fresh: false };
    if (double && key === held.key && !item?.kind) { act(collect); return; }
    paint = { button, at: [at] };
    drag = [key];
  }
  function enter(at) {
    hover = at;
    if (shifting) { if (itemAt(at)) act(() => quick(at)); return; }
    const key = K(at);
    if (!paint || !held || drag.includes(key) || !fits(at) || (paint.button !== 1 && paint.at.filter(fits).length >= held.n)) return;
    paint = { ...paint, at: [...paint.at, at] };
    drag = [...drag, key];
  }
  const leave = () => (hover = null);
  function up(button, at) {
    if (giving && dragging && button === 0) { give(at); return; }
    // pressing on one slot and releasing on another drops the stack there
    if (button !== 0 || !held || !held.fresh) return;
    if (K(at) !== held.key) act(() => place([at], held.n));
    else if (held.item.kind) { const item = held.item; held = null; pick(at, item); } // a click opens it
  }
  function release() {
    // an item dragged from the list and dropped outside a slot is no longer armed; a plain click keeps it armed for click-then-click
    if (giving && dragging && (giving.variant || !grabAt || Math.hypot(mouse.x - grabAt.x, mouse.y - grabAt.y) > 6)) giving = null;
    dragging = false;
    grabAt = null;
    shifting = false;
    if (held && held.fresh) held = { ...held, fresh: false };
    const p = paint;
    paint = null;
    drag = [];
    if (!p || !held) return;
    if (held.copy) {
      const to = usable(p.at);
      if (!to.length) return;
      // middle: a full stack in each; right: one in each; left: shared evenly
      const each = p.button === 1 ? held.item.count : p.button === 2 ? 1 : Math.floor(held.n / to.length);
      return act(async () => {
        await stamp(to, each);
        if (!held) return;
        // right clicks use the copy up one by one; a left click puts it all down
        const left = p.button === 2 ? held.n - to.length : p.button === 1 ? held.n : 0;
        held = left > 0 ? { ...held, n: left } : null;
      });
    }
    // left button shares evenly, right button puts one in each
    const n = p.button === 2 ? 1 : usable(p.at).length <= 1 ? held.n : Math.floor(held.n / usable(p.at).length);
    const to = usable(p.at), others = to.filter((t) => K(t) !== held.key);
    if (!to.length) return;
    if (others.length) return act(() => place(others, n, others.length < to.length ? n : 0));
    // only the source slot: left puts it all back, right puts one back
    const { at, item } = held;
    held = p.button === 2 && held.n > 1 ? { ...held, n: held.n - 1 } : null;
    if (p.button === 0 && item.kind) pick(at, item);
  }
  // 1-9 swaps the pointed slot with the hotbar, F with the off hand
  function key(e) {
    if (e.key === 'Escape') { giving = null; held = null; paint = null; drag = []; return; }
    if (!onset || !hover || held || e.ctrlKey || e.metaKey || /^(INPUT|TEXTAREA|SELECT)$/.test(e.target.tagName)) return;
    const other = /^[1-9]$/.test(e.key) ? slot(Number(e.key) - 1) : e.key.toLowerCase() === 'f' ? slot(-106) : null;
    if (!other || K(other) === K(hover)) return;
    const [from, to] = itemAt(hover) ? [hover, other] : [other, hover];
    if (itemAt(from)) act(() => call({ from, ...to }));
  }
  // see-through preview of where the items will land; nothing happens until release
  let preview = {}, rest = 0;
  $: {
    const to = !held ? [] : paint ? usable(paint.at) : held.fresh && hover && K(hover) !== held.key ? [hover] : [];
    const n = !to.length ? 0 : paint && paint.button === 2 ? 1 : paint && paint.button === 1 ? held.n : Math.floor(held.n / to.length);
    preview = {};
    for (const t of to) {
      const there = itemAt(t);
      if (fits(t)) preview[K(t)] = { item: held.item, n: amount(there) - (K(t) === held.key ? held.n : 0) + n };
    }
    rest = !held ? 0 : paint && paint.button === 1 ? held.n : held.n - n * to.length;
  }
  $: editable = !!onset && !iv.readOnly;
  $: showTools = !!(onmagic && editable && reg !== undefined);
  $: ui = { sel: chosen && chosen.key, opened, edit: editable, pick, close, down, enter, leave, up, preview, held, drag };
  const top = (s, e) => ({ ender: e, path: [s] });
  async function runMagic(body) {
    const r = await onmagic(body);
    return r;
  }
</script>

<!-- no browser menu while a stack is on the mouse, even outside the grid -->
<svelte:window on:contextmenu={(e) => (held || paint) && e.preventDefault()} on:mouseup={release} on:mousemove={(e) => (mouse = { x: e.clientX, y: e.clientY })}
  on:keydown={key} />
{#if held}<div use:toBody class="cursor" style:left="{mouse.x}px" style:top="{mouse.y}px"><img alt="" width="36" height="36" src={picture(held.item, custom)} />{#if rest > 1}<b>{rest}</b>{/if}</div>{/if}
<div class="withtools" class:has-tools={showTools}>
<div class="inv area-inv">
<div class="tabs" role="tablist">
  <button role="tab" aria-selected={tab === 'inv'} class:on={tab === 'inv'} on:click={() => (tab = 'inv')} on:mouseenter={() => held && (tab = 'inv')}>Inventory</button>
  <button role="tab" aria-selected={tab === 'ender'} class:on={tab === 'ender'} on:click={() => (tab = 'ender')} on:mouseenter={() => held && (tab = 'ender')}>Ender chest</button>
</div>
<!-- svelte-ignore a11y-no-static-element-interactions -->
<div class="mc" on:contextmenu|preventDefault>
  {#if tab === 'inv'}
    <div class="top">
      <div class="armor" aria-label="Armor">
        {#each ARMOR as a, i}<Slot item={inv[a.slot]} at={top(a.slot, false)} label={a.label} ghost={ghosts[i]} {custom} {ui} />{/each}
      </div>
      <div class="stats">
        <div class="bars" aria-label="Health {iv.health} of 20">{#each ten as n}<span class="heart {fill(hearts, n)}" style:background-image={art(custom, 'heart', fill(hearts, n))}></span>{/each}</div>
        <div class="bars" aria-label="Food {iv.food} of 20">{#each ten as n}<span class="food {fill(food, n)}" style:background-image={art(custom, 'food', fill(food, n))}></span>{/each}</div>
        <p><span class="xp">{iv.xpLevel}</span> level · {MODES[iv.gameMode] || 'Unknown'}</p>
      </div>
      <Slot item={off} at={top(-106, false)} label="Off hand" ghost="shield" {custom} {ui} />
    </div>
    <div class="slots" aria-label="Main inventory">{#each MAIN as s}<Slot item={inv[s]} at={top(s, false)} {custom} {ui} />{/each}</div>
    <div class="slots hot" aria-label="Hotbar">{#each HOTBAR as s}<Slot item={inv[s]} at={top(s, false)} label="Hotbar" {custom} {ui} />{/each}</div>
  {:else}
    <div class="slots" aria-label="Ender chest">{#each [...Array(27).keys()] as s}<Slot item={ender[s]} at={top(s, true)} label="Ender chest" {custom} {ui} />{/each}</div>
  {/if}
  {#key tab}<Boxes items={(tab === 'inv' ? iv.items : iv.enderChest) || []} ender={tab !== 'inv'} {custom} {ui} />{/key}
</div>
{#if msg}<p class="err" role="alert">{msg}</p>{/if}
{#if busy}<p class="mute" role="status">Working… wait before the next move.</p>{/if}
{#if chosen}
  <div class="picked">
    <b>{chosen.item ? itemName(chosen.item.id) : 'Empty slot'}</b>
    {#if chosen.item && chosen.item.tags}<span class="mute">{chosen.item.tags}</span>{/if}
    {#if editable}
      <input bind:value={id} placeholder="Item id, e.g. diamond_sword" aria-label="Item id" />
      <input type="number" min="1" max="99" bind:value={count} aria-label="Count" />
      <button disabled={busy || !id.trim()} on:click={() => (held = null, send({ ...chosen.at, id: id.trim().toLowerCase(), count }))}>Save</button>
      {#if chosen.item}<button disabled={busy} on:click={() => (held = null, send({ ...chosen.at, id: '', count: 0 }))}>Remove</button>{/if}
    {/if}
  </div>
{/if}
{#if editable}
<p class="mute">Mouse as in the game: left click picks up, places or swaps; drag to another slot to move; with a stack on the mouse, left drag shares it and right drag puts one in each; right click takes half or places one; double click collects; Shift+click moves (hold to sweep, Shift+double click for all); 1-9 and F swap the pointed slot; Esc puts it back.{#if inspect} Middle click copies a full stack.{/if} While the player is online, items can only be swapped after they disconnect.</p>
{:else}
<p class="mute">Click a shulker box or bundle to open it.</p>
{/if}
{#if iv.readOnly}<p class="mute">This Minecraft version keeps armour and the off hand in a newer save layout, so this inventory is view-only.</p>{/if}
<p class="mute">Live while online (RCON on), otherwise from the last save ({iv.saved}).</p>
</div>
{#if showTools}
  <!-- svelte-ignore a11y-no-static-element-interactions -->
  <div class="area-items" on:mousedown={() => (held = null)}>
    {#if giving}<p class="placing" role="status">Placing {itemName(giving.id)}: choose a slot. <button type="button" on:click={() => (giving = null)}>Cancel</button></p>{/if}
    <AllItems {reg} {regErr} {custom} {server} owner={true} {onremove}
      onmagic={runMagic} ongrab={(i, n, d = true, variant = null) => { dragging = d; grabAt = { ...mouse }; giving = { id: i, count: n || 1, variant }; }} />
  </div>
  <!-- svelte-ignore a11y-no-static-element-interactions -->
  <div class="area-ench" on:mousedown={() => (held = null)}>
    <Enchant {chosen} {reg} {regErr} {mcVersion} onmagic={runMagic} />
  </div>
  <!-- svelte-ignore a11y-no-static-element-interactions -->
  <div class="area-fx" on:mousedown={() => (held = null)}>
    <Effects {reg} {regErr} {queue} {qErr} onmagic={runMagic} {oncancel} />
  </div>
{/if}
</div>

<style>
  .withtools { display: grid; grid-template-columns: minmax(0, 1fr); gap: 16px; align-items: start; }
  .withtools.has-tools { grid-template-columns: repeat(3, minmax(0, 1fr)); grid-template-areas: "inv inv inv" "items ench fx"; }
  .inv, .area-items, .area-ench, .area-fx { min-width: 0; max-width: 100%; }
  .has-tools .area-inv { grid-area: inv; }
  .has-tools .area-items { grid-area: items; }
  .has-tools .area-ench { grid-area: ench; }
  .has-tools .area-fx { grid-area: fx; }
  
  .placing { margin: 0 0 8px; }
  .placing button { margin-left: 6px; }
  @media (max-width: 980px) {
    .withtools.has-tools { grid-template-columns: minmax(0, 1fr); grid-template-areas: "inv" "items" "ench" "fx"; }
  }
</style>
