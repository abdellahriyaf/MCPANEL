<script>
  import { api } from '../api.js';
  export let inst;
  let lines = [], err = '', loading = true, sim = false, find = '';
  $: shown = find ? lines.filter((l) => l.toLowerCase().includes(find.toLowerCase())) : lines;
  async function load() {
    loading = true; err = '';
    try { const r = await api('GET', `/api/instances/${inst.id}/logs?lines=300`); lines = r.lines; sim = r.simulated; }
    catch (e) { err = e.message; } finally { loading = false; }
  }
  $: id = inst.id;
  $: id, load();
</script>
<h1>Logs</h1><p class="mute">The most recent server log lines. Press Refresh to update — nothing polls in the background.</p>
{#if sim}<div class="banner">Simulated log lines (development fixture).</div>{/if}
<div class="card">
  <p class="row"><input class="search" bind:value={find} placeholder="Search these lines" aria-label="Search these lines"><button on:click={load} disabled={loading}>Refresh</button></p>
  {#if loading}<p class="spin">Loading…</p>
  {:else if err}<div class="err" role="alert">{err}</div>
  {:else if !lines.length}<div class="empty">The log is empty.</div>
  {:else}<!-- svelte-ignore a11y-no-noninteractive-tabindex -->
  <pre class="log" tabindex="0">{shown.join('\n') || 'No line matches.'}</pre>{/if}
</div>
