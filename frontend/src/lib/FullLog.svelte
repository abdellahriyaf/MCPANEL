<script>
  import { api } from '../api.js';
  export let inst;
  let files = [], name = 'latest.log', text = '', find = '', cut = false, err = '', loading = false;
  const url = () => `/api/instances/${inst.id}/logfile`;
  async function load() {
    err = ''; loading = true;
    try {
      files = ((await api('GET', url())).files || []).sort().reverse();
      const r = await api('GET', `${url()}?name=${encodeURIComponent(name)}`);
      text = r.text || ''; cut = r.truncated;
    } catch (e) { text = ''; err = e.message; }
    loading = false;
  }
  $: id = inst.id;
  $: id, (name = 'latest.log', load());
  $: shown = find ? text.split('\n').filter((l) => l.toLowerCase().includes(find.toLowerCase())).join('\n') : text;
</script>
<div class="card"><h2>Full log</h2>
  <p class="row"><select bind:value={name} on:change={load} aria-label="Log file">{#each files as f}<option>{f}</option>{/each}</select>
    <input class="search" bind:value={find} placeholder="Search this log" aria-label="Search this log">
    <button on:click={load} disabled={loading}>{loading ? 'Loading…' : 'Refresh'}</button></p>
  {#if err}<div class="err" role="alert">{err}</div>{/if}
  {#if cut}<p class="mute">This log is very large, so only the last 5 MB is shown.</p>{/if}
  <pre class="log">{shown || 'Nothing to show.'}</pre>
</div>
