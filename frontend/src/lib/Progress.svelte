<script>
  import { onDestroy } from 'svelte';
  import { api } from '../api.js';
  let p = null, timer = null, gone = false, asking = false;
  // Fast while a job runs, slow while idle, nothing while the tab is hidden.
  async function check() {
    clearTimeout(timer);
    if (gone || asking || document.hidden) return;
    asking = true;
    try { p = await api('GET', '/api/progress'); } catch { p = null; }
    asking = false;
    if (!gone) timer = setTimeout(check, p?.label ? 1500 : 5000);
  }
  document.addEventListener('visibilitychange', check);
  check();
  onDestroy(() => { gone = true; clearTimeout(timer); document.removeEventListener('visibilitychange', check); });
</script>
{#if p?.label}<div class="card" role="status"><p>{p.label}{p.total ? ` (${p.done} of ${p.total})` : '…'}</p>
  {#if p.total}<progress max={p.total} value={p.done}></progress>{:else}<progress></progress>{/if}</div>{/if}
