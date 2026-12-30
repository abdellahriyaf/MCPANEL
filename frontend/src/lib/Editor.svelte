<script>
  import { highlight, fileType, problem } from './highlight.js';
  export let text = ''; export let name = ''; export let saving = false; export let changed = false; export let onSave;
  let area, back, gutter, find = '';
  $: type = fileType(name);
  // Colouring a very large file on every key press would make typing slow.
  $: colour = text.length <= 100000;
  $: lines = text.split('\n').length;
  $: numbers = lines <= 20000 ? Array.from({ length: lines }, (_, i) => i + 1).join('\n') : '';
  $: wrong = colour ? problem(text, type) : '';
  function sync() { if (back) { back.scrollTop = area.scrollTop; back.scrollLeft = area.scrollLeft; } gutter.scrollTop = area.scrollTop; }
  function next() {
    if (!find) return;
    const all = text.toLowerCase(), q = find.toLowerCase();
    let at = all.indexOf(q, area.selectionEnd);
    if (at < 0) at = all.indexOf(q);
    if (at < 0) return;
    area.focus(); area.setSelectionRange(at, at + q.length);
    area.scrollTop = Math.max(0, (text.slice(0, at).split('\n').length - 4) * 20); sync();
  }
  function keys(e) {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') { e.preventDefault(); if (changed && !saving) onSave(); }
    else if (e.key === 'Tab' && !e.shiftKey) {
      e.preventDefault();
      area.setRangeText('  ', area.selectionStart, area.selectionEnd, 'end'); text = area.value;
    } else if (e.key === 'Escape') area.blur();
  }
</script>
<div class="ed-bar"><strong>{type}</strong><span class="mute">{lines} lines{changed ? ', not saved' : ''}</span>
  <input bind:value={find} placeholder="Find in file" aria-label="Find in file" on:keydown={(e) => e.key === 'Enter' && next()}><button on:click={next}>Find next</button></div>
{#if wrong}<div class="err" role="alert">This JSON has a mistake: {wrong}</div>{/if}
<div class="ed" class:colour>
  <pre class="ed-num" bind:this={gutter} aria-hidden="true">{numbers}{'\n\n'}</pre>
  <div class="ed-main">
    <!-- The file text is escaped by highlight(); highlight.test.js checks it. -->
    <!-- eslint-disable-next-line svelte/no-at-html-tags -->
    {#if colour}<pre class="ed-back" bind:this={back} aria-hidden="true">{@html highlight(text, type)}{'\n\n'}</pre>{/if}
    <textarea bind:this={area} bind:value={text} on:scroll={sync} on:keydown={keys} wrap="off" spellcheck="false" aria-label="File text"></textarea>
  </div>
</div>
<p><button class="primary" on:click={onSave} disabled={saving || !changed}>{saving ? 'Saving…' : 'Save'}</button> <span class="mute">Ctrl+S saves. Press Esc, then Tab, to leave the editor.</span></p>
