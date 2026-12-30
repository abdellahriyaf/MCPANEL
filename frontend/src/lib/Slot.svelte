<script>
  import { itemIcon, itemName, assetURL } from '../items.js';
  export let item = null;
  export let label = '';
  export let custom = [];
  export let at = null;      // {ender, path}
  export let ghost = '';     // silhouette for an empty armor or off hand slot
  export let ui;
  $: id = item ? (item.art || item.id).replace('minecraft:', '').replace(':', '.') : '';
  $: src = item ? (custom.includes(id) ? assetURL(id) : itemIcon(item.art || item.id)) : '';
  $: text = item ? `${itemName(item.art || item.id)}${item.count > 1 ? ' × ' + item.count : ''}${item.tags ? ' (' + item.tags + ')' : ''}` : `${label || 'Slot'} (empty)`;
  $: key = JSON.stringify(at);
  $: held = ui.held && ui.held.key === key;
  $: pre = ui.preview[key]; // what would land here
  $: left = item ? (held ? (item.count || 1) - ui.held.n : item.count || 1) : 0; // still in the slot
  $: shown = pre ? pre.n : left;
  $: preSrc = pre ? (custom.includes(pre.item.id.replace('minecraft:', '').replace(':', '.')) ? assetURL(pre.item.id.replace('minecraft:', '').replace(':', '.')) : itemIcon(pre.item.id)) : '';
  $: gameGhost = !item && ghost && custom.includes('gui.empty_' + ghostName[ghost]);
  const ghostName = { helmet: 'helmet', chest: 'chestplate', legs: 'leggings', boots: 'boots', shield: 'shield' };
</script>
<button type="button" class="slot {ghost && !item && !gameGhost ? 'ghost ' + ghost : ''}" class:empty={!item} class:sel={ui.sel === key} class:box={item && item.kind} class:over={ui.drag.includes(key)} class:lifted={held} class:open={ui.opened[key]}
  aria-label={text} title={text} on:mousedown|preventDefault={(e) => ui.down(e.button, at, item, e.shiftKey)}
  on:mouseenter={() => ui.enter(at)} on:mouseleave={ui.leave} on:mouseup={(e) => ui.up(e.button, at)} on:click={(e) => e.detail === 0 && ui.pick(at, item)}>
  {#if gameGhost}<img class="ghostimg" src="/api/item-assets/gui.empty_{ghostName[ghost]}.png" alt="" draggable="false" />{/if}
  {#if item && left > 0}<img {src} alt="" width="32" height="32" draggable="false" />{:else if pre}<img class="preview" src={preSrc} alt="" width="32" height="32" draggable="false" />{/if}
  {#if shown > 1}<span class="cnt">{shown}</span>{/if}
</button>
