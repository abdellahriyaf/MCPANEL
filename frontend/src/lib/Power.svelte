<script>
  import { api } from '../api.js';
  import Confirm from './Confirm.svelte';
  export let inst; export let refresh; export let canOperate; export let canKill = canOperate;
  let busy = false, ask = null, err = '';
  const text = {
    stop: ['Stop this server?', 'Players will be disconnected. The world is saved by the server on shutdown.'],
    restart: ['Restart this server?', 'Players will be disconnected for a short time.'],
    kill: ['Kill this server now?', 'The server process is killed immediately without saving. Use this only when Stop does not work: unsaved world changes can be lost.'],
  };
  async function run(action, confirm = false) {
    busy = true; err = ''; const id = ask ? ask.id : inst.id; ask = null;
    try { await api('POST', `/api/instances/${id}/power`, { action, confirm }); await refresh(); }
    catch (e) { if (e.code === 'confirmation_required') ask = { id, action }; else err = e.message; }
    finally { busy = false; }
  }
</script>
<div class="power-group">
  <button class="mc-btn sm mc-btn-ok" aria-label="Start" disabled={!canOperate || busy || inst.state === 'active'} on:click={() => run('start')}>▶ <span class="power-label">Start</span></button>
  <button class="mc-btn sm mc-btn-warn" aria-label="Restart" disabled={!canOperate || busy || inst.state !== 'active'} on:click={() => run('restart')}>↻ <span class="power-label">Restart</span></button>
  <button class="mc-btn sm mc-btn-danger" aria-label="Stop" disabled={!canOperate || busy || inst.state !== 'active'} on:click={() => run('stop')}>■ <span class="power-label">Stop</span></button>
  <button class="mc-btn sm mc-btn-danger" aria-label="Kill" title="Kill immediately without saving" disabled={!canKill || busy || inst.state !== 'active'} on:click={() => run('kill')}>✖ <span class="power-label">Kill</span></button>
</div>
{#if err}<div class="err" role="alert">{err}</div>{/if}
{#if ask}<Confirm title={text[ask.action][0]} body={text[ask.action][1]} action={ask.action === 'stop' ? 'Stop server' : ask.action === 'kill' ? 'Kill server' : 'Restart server'} onYes={() => run(ask.action, true)} onNo={() => (ask = null)} />{/if}
