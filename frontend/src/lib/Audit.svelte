<script>
  import { api } from '../api.js';
  let rows = [], err = '', loading = true;
  (async () => { try { rows = (await api('GET', '/api/audit')).reverse(); } catch (e) { err = e.message; } loading = false; })();
</script>
<div class="page-head"><div><h1>Audit &amp; History</h1><p class="page-sub">Who did what. Passwords and codes are never recorded.</p></div></div>
{#if err}<div class="err" role="alert">{err}</div>{/if}
<div class="mc-card table-wrap"><table class="mc-table stack-sm"><thead><tr><th>Actor</th><th>Action</th><th>Target</th><th>Result</th><th class="right">Time</th></tr></thead><tbody>
  {#each rows as r}<tr><td data-label="Actor"><b>{r.user}</b></td><td data-label="Action" class="font-mono text-secondary">{r.action}</td><td data-label="Target">{r.target}</td><td data-label="Result">{r.outcome} {r.detail || ''}</td><td data-label="Time" class="right mute2">{r.time}</td></tr>
  {:else}<tr><td colspan="5" class="mute">{loading ? 'Loading…' : 'Nothing recorded yet.'}</td></tr>{/each}
</tbody></table></div>
