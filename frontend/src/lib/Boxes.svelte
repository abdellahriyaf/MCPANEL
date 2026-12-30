<script>
  // The opened shulker boxes and bundles of one list, each with its own slots, at any depth.
  import Slot from './Slot.svelte';
  import { itemName } from '../items.js';
  export let items = [];
  export let ender = false;
  export let path = [];
  export let custom = [];
  export let ui;
  const find = (list, n) => list.find((i) => i.slot === n) || null;
  $: opened = items.filter((i) => i.kind && ui.opened[JSON.stringify({ ender, path: [...path, i.slot] })]);
</script>
{#each opened as c (c.slot)}
  {@const here = [...path, c.slot]}
  {@const inside = c.items || []}
  <section class="boxpanel" aria-label="Inside {itemName(c.id)}">
    <header><b>{itemName(c.id)}</b><span>{inside.length} inside</span><button type="button" aria-label="Collapse {itemName(c.id)}" on:click={() => ui.close({ ender, path: here })}>✕</button></header>
    <div class="slots">
      {#each Array(c.kind === 'box' ? 27 : inside.length + (ui.edit ? 1 : 0)) as _, n}
        <Slot item={find(inside, n)} at={{ ender, path: [...here, n] }} label={c.kind === 'box' ? 'Box slot' : 'Bundle space'} {custom} {ui} />
      {/each}
    </div>
    <svelte:self items={inside} {ender} path={here} {custom} {ui} />
  </section>
{/each}
