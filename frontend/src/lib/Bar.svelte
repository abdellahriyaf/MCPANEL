<script>
  export let value = 0; export let color = 'var(--accent)';
  $: on = Math.round(Math.min(100, Math.max(0, value || 0)) / 100 * 16);
</script>
<div class="xp-bar" aria-hidden="true">{#each Array(16) as _, i}<div class="xp-seg" style:background={i < on ? color : null}></div>{/each}</div>
