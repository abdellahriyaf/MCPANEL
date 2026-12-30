<script>
  import { api } from '../api.js';
  export let inst;
  let data = null, err = '', loading = false, seq = 0;
  async function load() {
    const mine = ++seq, id = inst.id;
    loading = true; err = '';
    try {
      const r = await api('GET', `/api/instances/${id}/crash`);
      if (mine === seq) data = r;
    } catch (e) {
      if (mine === seq) { err = e.message; data = null; }
    } finally {
      if (mine === seq) loading = false;
    }
  }
  $: id = inst.id;
  $: id, inst.state, load();
</script>
<div class="card crash-card">
  <div class="card-head">
    <div><h2>Crash analyzer</h2><p class="page-sub">Checks the newest crash report and the end of the server log.</p></div>
    <button on:click={load} disabled={loading}>{loading ? 'Checking...' : 'Check again'}</button>
  </div>
  {#if err}<div class="err" role="alert">{err}</div>
  {:else if data}
    {#if data.latestCrash}<p class="mute">Newest crash report: <code>{data.latestCrash}</code></p>{/if}
    {#if data.findings.length}
      {#each data.findings as f}
        <div class="finding">
          <b>{f.title}</b>
          {#if f.detail}<p class="finding-line">{f.detail}</p>{/if}
          <p class="finding-fix"><b>What to do:</b> {f.fix}</p>
        </div>
      {/each}
      <p class="mute">After fixing the cause, press Start (or Restart). The panel clears systemd's failed state and its 3-crash start limit first.</p>
    {:else}
      <p class="ok">No crash found in the newest crash report or the last lines of the log.</p>
    {/if}
  {/if}
</div>
