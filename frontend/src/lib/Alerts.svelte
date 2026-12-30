<script>
  import { api } from '../api.js';
  let set = false, url = '', err = '', msg = '';
  async function send(body, done) {
    err = ''; msg = '';
    try { set = (await api('POST', '/api/alerts', body)).set; url = ''; msg = done; } catch (e) { err = e.message; }
  }
  api('GET', '/api/alerts').then((r) => (set = !!r.set)).catch((e) => (err = e.message));
</script>
<div class="card">
  <h2>Discord alerts</h2>
  <p class="mute">A message when a server stops (also when you stop it), lags for 3 minutes, or the disk is 90% full. {set ? 'Alerts are on.' : 'Alerts are off.'}</p>
  <p class="row"><input type="password" autocomplete="off" bind:value={url} placeholder="Discord webhook link" aria-label="Discord webhook link" />
    <button disabled={!url.trim()} on:click={() => send({ url }, 'Saved.')}>Save</button>
    {#if set}<button on:click={() => send({ test: true }, 'Test sent. Look in Discord.')}>Send test</button>
    <button on:click={() => send({ remove: true }, 'Removed.')}>Turn off</button>{/if}</p>
  {#if err}<div class="err" role="alert">{err}</div>{/if}{#if msg}<div class="ok" role="status">{msg}</div>{/if}
</div>
