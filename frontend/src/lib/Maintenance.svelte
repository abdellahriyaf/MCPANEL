<script>
  import { api } from '../api.js';
  import Live from './Live.svelte';
  import CrashReport from './CrashReport.svelte';
  export let inst, canRun = false;
  let err = '', ok = '';
  async function run(command, done) {
    err = ''; ok = '';
    try { await api('POST', `/api/instances/${inst.id}/console`, { command }); ok = done; }
    catch (e) { err = e.message; }
  }
</script>
<h1>Maintenance</h1><p class="mute">Use these before stopping the server. It must be running.</p>
<div class="card">
  {#if err}<div class="err" role="alert">{err}</div>{/if}{#if ok}<div class="ok">{ok}</div>{/if}
  {#if canRun}
    <p><button on:click={() => run('say Server restarting soon. Please finish what you are doing.', 'Players warned.')}>Warn players</button></p>
    <p><button on:click={() => run('save-all flush', 'World saved.')}>Save the world now</button></p>
  {:else}<p>Your role cannot run maintenance actions.</p>{/if}
</div>
<CrashReport {inst} />
<Live {inst} />
