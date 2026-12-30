<script>
  import { itemName, itemIcon, assetURL } from '../items.js';
  import Confirm from './Confirm.svelte';
  export let chosen = null;     // the slot clicked in the inventory
  export let reg = null;        // the server's registry
  export let regErr = '';
  export let mcVersion = '';
  export let onmagic;           // posts one magic request, returns the answer

  const fullId = (id) => { id = String(id || '').toLowerCase(); return id.includes(':') ? id : 'minecraft:' + id; };
  const legacyOf = (v) => { const m = /^1\.(\d+)(?:\.|$)/.exec(String(v || '').trim()); return !!m && +m[1] < 13; };
  const ROMAN = ['', 'I', 'II', 'III', 'IV', 'V'];
  const roman = (n) => ROMAN[n] || String(n);
  let focus = '';
  let levels = {}, msg = '', msgErr = false, ask = null;

  $: enchants = (reg && reg.enchantments) || [];
  $: legacy = legacyOf(mcVersion || (reg && reg.mcVersion) || '');
  $: numeric = Object.fromEntries(enchants.filter((e) => e.numericId != null).map((e) => ['#' + e.numericId, e.id]));
  $: nested = !!(chosen && chosen.item && (chosen.item.kind || (chosen.at && chosen.at.path.length > 1)));
  $: item = chosen && chosen.item && !nested ? chosen.item : null;
  $: itemId = item ? fullId(item.id) : '';
  $: book = itemId === 'minecraft:enchanted_book';
  $: fits = item ? enchants.filter((e) => (book || (e.supported || []).includes(itemId)) && (!legacy || e.numericId != null)) : [];
  $: current = fits.find((e) => e.id === focus) || fits[0] || null;
  $: itemKnown = !item || !reg || !(reg.items && reg.items.length) || reg.items.some((it) => it.id === itemId);
  $: levels = seedFor(item, fits, numeric);
  $: picked = Object.fromEntries(Object.entries(levels).filter(([id, l]) => l > 0 && fits.some((e) => e.id === id)));
  $: existing = item ? Object.keys(item.enchants || {}).map((k) => (k.startsWith('#') ? numeric[k] : fullId(k))).filter(Boolean) : [];
  $: unknownExisting = existing.filter((id) => !fits.some((e) => e.id === id));
  $: note = reg && reg.notes ? (reg.notes.find((n) => /enchant/i.test(n)) || '') : '';

  function seedFor(it, list, num) {
    if (!it) return {};
    const out = {};
    for (const [k, v] of Object.entries(it.enchants || {})) {
      const id = k.startsWith('#') ? num[k] : fullId(k);
      if (id && list.some((e) => e.id === id) && Number(v) > 0) out[id] = Number(v);
    }
    return out;
  }
  function enchantName(id) {
    const e = enchants.find((x) => x.id === fullId(id));
    return e ? e.name : itemName(id);
  }
  function conflictOf(e) {
    for (const [id, l] of Object.entries(picked)) {
      if (id === e.id || !(l > 0)) continue;
      const other = fits.find((x) => x.id === id);
      if ((e.exclusive || []).includes(id) || (other && (other.exclusive || []).includes(e.id))) return other ? other.name : enchantName(id);
    }
    return '';
  }
  function setLevel(e, raw) {
    msg = '';
    const n = raw === '' ? 0 : Math.floor(Number(raw));
    const next = { ...levels };
    if (!Number.isFinite(n) || n <= 0) { delete next[e.id]; levels = next; return; }
    for (const other of fits) {
      if (other.id === e.id) continue;
      if ((e.exclusive || []).includes(other.id) || (other.exclusive || []).includes(e.id)) delete next[other.id];
    }
    next[e.id] = n;
    levels = next;
  }
  function apply() {
    msg = '';
    if (!item) return;
    const ids = Object.keys(picked).sort();
    if (!ids.length) { msg = 'Choose at least one enchantment level first.'; return; }
    for (const id of ids) {
      const e = fits.find((x) => x.id === id);
      if (!e) { msg = 'That enchantment is not available for this item on this server.'; return; }
      if (!Number.isInteger(picked[id]) || picked[id] < 1 || picked[id] > e.maxLevel) {
        msg = `${e.name} can be level 1 to ${e.maxLevel} on this server.`; return;
      }
    }
    for (let i = 0; i < ids.length; i++) {
      for (let j = i + 1; j < ids.length; j++) {
        const a = fits.find((x) => x.id === ids[i]), b = fits.find((x) => x.id === ids[j]);
        if ((a.exclusive || []).includes(b.id) || (b.exclusive || []).includes(a.id)) {
          msg = `${a.name} and ${b.name} cannot be on the same item.`; return;
        }
      }
    }
    ask = { kind: 'enchant', slot: chosen.at.path[0], ender: chosen.at.ender, path: chosen.at.path, id: item.id, count: item.count || 1, enchants: Object.fromEntries(ids.map((id) => [id, picked[id]])) };
  }
  function describe(map) {
    return Object.entries(map).map(([id, l]) => `${enchantName(id)} ${l}`).join(', ');
  }
  async function run(body) {
    msg = ''; msgErr = false;
    try { await onmagic(body); msg = 'Enchantments applied.'; }
    catch (e) { msg = e.message; msgErr = true; }
  }
  async function yes() {
    const body = ask;
    ask = null;
    if (body) await run(body);
  }
</script>

<div class="tools mcp enchant">
  <h3>Enchanting panel</h3>
  <div class="hero table"><img class="book" alt="" src={assetURL('enchanted_book')} /><img alt="" src={assetURL('enchanting_table')} /></div>
  {#if !chosen || !chosen.item}
    <p class="mute">Click an item in the inventory to choose it. It stays in its slot.</p>
  {:else if nested}
    <p class="mute">Only single items in the inventory slots can be enchanted, not boxes, bundles or the items inside them.</p>
  {:else if !reg && regErr}
    <p class="err" role="alert">{regErr}</p>
  {:else if !reg}
    <p class="mute" role="status">Loading enchantments…</p>
  {:else if !itemKnown}
    <p class="mute" role="status">{itemName(item.id)} cannot be enchanted.</p>
  {:else if !enchants.length}
    <p role="status">The server's Minecraft version could not be detected, so no enchantment list is loaded. {note}</p>
  {:else if legacy && !enchants.some((e) => e.numericId != null)}
    <p role="status">This Minecraft version stores enchantments as numbers and this list has none, so enchanting is not supported with this data.</p>
  {:else}
    <div class="chosen">
      <span class="socket"><img alt="" width="32" height="32" src={itemIcon(item.id)} /></span>
      <span><b>Enchant {itemName(item.id)}</b><br /><span class="mute">Slot {chosen.at.path[0]}{chosen.at.ender ? ' in the ender chest' : ''}</span></span>
    </div>
    {#if fits.length}
      <div class="list" role="group" aria-label="Enchantment">
        {#each fits as e (e.id)}
          <button type="button" class="entry" class:on={current === e} class:set={levels[e.id] > 0} aria-pressed={current === e} title={conflictOf(e) ? `Replaces ${conflictOf(e)}` : ''} on:click={() => (focus = e.id)}><span>{e.name}</span>{#if levels[e.id] > 0}<b aria-hidden="true">{roman(levels[e.id])}</b>{/if}</button>
        {/each}
      </div>
      {#if current}
        <fieldset><legend>Level selector</legend>
          <div class="pips">
            {#each Array(current.maxLevel) as _, i}
              <button type="button" class="pip ench" class:on={levels[current.id] === i + 1} aria-pressed={levels[current.id] === i + 1} aria-label={`${current.name} ${i + 1}`} on:click={() => setLevel(current, levels[current.id] === i + 1 ? 0 : i + 1)}>{roman(i + 1)}</button>
            {/each}
          </div>
        </fieldset>
      {/if}
    {:else}
      <p class="mute" role="status">No enchantment fits {itemName(item.id)} in this version.</p>
    {/if}
    {#if unknownExisting.length}
      <p class="err" role="status">This item also carries {unknownExisting.map(enchantName).join(', ')}, which cannot be kept here. Applying replaces the whole enchantment list.</p>
    {/if}
    <button type="button" class="apply" disabled={!Object.keys(picked).length} on:click={apply}>Apply enchantment</button>
    <div class="box"><h4>Enchantments to apply</h4>
      {#each Object.entries(picked) as [id, l] (id)}<div>{enchantName(id)} {roman(l)}</div>{:else}<div class="mute">None chosen. Press a lit level again to remove one.</div>{/each}
    </div>
  {/if}
  {#if msg}<p class:err={msgErr} class:ok={!msgErr} role="status">{msg}</p>{/if}
</div>
{#if ask}
  <Confirm title={`Enchant ${itemName(ask.id)}?`} body={`Only these enchantments will be on the item: ${describe(ask.enchants)}. Its name, wear, colour, count, custom data and other components stay. Existing enchantments are replaced. Offline, the saved player file is backed up first.${ask.ender ? ' This item is in the ender chest.' : ''}`} action="Enchant" onYes={yes} onNo={() => (ask = null)} />
{/if}
