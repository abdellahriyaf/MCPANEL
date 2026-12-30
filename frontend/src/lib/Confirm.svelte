<script>
  export let title; export let body; export let action = 'Confirm'; export let danger = true;
  export let onYes; export let onNo;
  import { onDestroy } from 'svelte';
  const before = document.activeElement;
  onDestroy(() => before?.focus?.());
  const focus = (el) => el.focus();
  // Escape cancels; Tab stays inside the popup.
  function keys(e) {
    if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); onNo(); return; }
    if (e.key !== 'Tab') return;
    const b = [...e.currentTarget.querySelectorAll('button')];
    const i = b.indexOf(document.activeElement);
    e.preventDefault(); b[(i + (e.shiftKey ? b.length - 1 : 1)) % b.length]?.focus();
  }
</script>
<div class="modal-bg" role="presentation">
  <!-- svelte-ignore a11y-no-noninteractive-element-interactions -->
  <div class="modal" role="alertdialog" aria-modal="true" aria-labelledby="ct" tabindex="-1" on:keydown={keys}>
    <h2 id="ct">{title}</h2><p>{body}</p>
    <div class="row"><button class:danger on:click={onYes}>{action}</button><button use:focus on:click={onNo}>Cancel</button></div>
  </div>
</div>
