<script>
  import { onDestroy } from 'svelte';
  import { api } from '../api.js';
  import Confirm from './Confirm.svelte';
  export let inst; export let canSend = false;
  let cmd = '', cerr = '', cok = '', ask = null;
  async function send(confirm = false, sid = inst.id) {
    cerr = ''; cok = '';
    try { await api('POST', `/api/instances/${sid}/console`, { command: cmd, confirm }); cok = 'Sent. The server reply appears in the log below.'; cmd = ''; }
    catch (e) { if (e.code === 'confirmation_required') ask = { sid, cmd }; else cerr = e.message; }
  }
  let lines = [], on = false, lost = false, paused = null, es, box, find = '';
  let level = 'ALL';
  const levelOf = (l) => (/\/ERROR\]|\/FATAL\]/.test(l) ? 'ERROR' : /\/WARN\]/.test(l) ? 'WARN' : /\]: (\[Not Secure\] )?<[^>]+>/.test(l) ? 'CHAT' : 'INFO');
  $: shown = (paused || lines).filter((l) => (level === 'ALL' || levelOf(l) === level) && (!find || l.toLowerCase().includes(find.toLowerCase())));
  function add(line) {
    // While you read older lines, keep them in place; trim harder once you are back at the bottom.
    const atEnd = !paused && (!box || box.scrollHeight - box.scrollTop - box.clientHeight < 40);
    lines = [...lines.slice(atEnd ? -499 : -1999), line];
    if (atEnd) queueMicrotask(() => box && (box.scrollTop = box.scrollHeight));
  }
  function start(keep = false) {
    stop(); lost = false; paused = null; on = true;
    if (!keep) lines = [];
    es = new EventSource(`/api/instances/${inst.id}/logs/stream`);
    es.onmessage = (e) => add(e.data);
    es.onerror = () => { stop(); lost = true; };
  }
  function togglePause() {
    paused = paused ? null : lines;
    if (!paused) queueMicrotask(() => box && (box.scrollTop = box.scrollHeight));
  }
  function stop() { if (es) es.close(); es = null; on = false; }
  function disconnect() { stop(); paused = null; }
  onDestroy(stop);
  $: id = inst.id;
  $: id, (ask = null, cmd = '', cerr = '', cok = '');
  $: id, typeof EventSource !== 'undefined' && start();
</script>
<div class="page-head"><div><h1>Console &amp; Logs</h1><p class="page-sub">Try <code>list</code> <code>say hi</code> <code>save-all</code></p></div>
  <span class="row">{#if on}<button class="mc-btn sm" on:click={togglePause}>{paused ? 'Resume' : 'Pause'}</button><button class="mc-btn sm mc-btn-ok" on:click={disconnect}>Disconnect · Live</button>{:else}<button class="mc-btn sm mc-btn-primary" on:click={() => start(lost)}>{lost ? 'Reconnect' : 'Connect'}</button>{/if}</span></div>
{#if lost}<div class="err" role="alert">Connection lost. The lines below are kept. Anything written meanwhile is in Full log.</div>{/if}
{#if paused}<div class="banner" role="status">Paused. New lines show when you press Resume.</div>{/if}
<div class="mc-card">
  <div class="console-bar">{#each ['ALL', 'INFO', 'WARN', 'ERROR', 'CHAT'] as l}<button class="mc-btn xs" class:mc-btn-primary={level === l} on:click={() => (level = l)}>{l}</button>{/each}
    <input bind:value={find} placeholder="Search the live log" aria-label="Search the live log"></div>
  <!-- svelte-ignore a11y-no-noninteractive-tabindex -->
  <div class="console-log" tabindex="0" bind:this={box}>
    {#each shown as line}<div class="log-line"><span class="log-lvl {levelOf(line)}">{levelOf(line)}</span><span>{line}</span></div>
    {:else}<p class="mute">{!on ? 'Not connected.' : lines.length ? 'No line matches.' : 'Waiting for new log lines…'}</p>{/each}
  </div>
  <form class="console-form" on:submit|preventDefault={() => send()}>
    <span class="text-accent">&gt;</span>
    <input aria-label="Command" bind:value={cmd} placeholder={canSend ? 'Enter server command…' : 'Your account cannot send commands'} disabled={!canSend} maxlength="1000" autocomplete="off"><button class="mc-btn sm mc-btn-primary" disabled={!canSend || !cmd.trim() || inst.state !== 'active'}>Send</button>
  </form>
</div>
{#if cerr}<div class="err" role="alert">{cerr}</div>{/if}{#if cok}<div class="ok" role="status">{cok}</div>{/if}
{#if ask}<Confirm title="Run this command?" body={ask.cmd} action="Run" onYes={() => { const a = ask; ask = null; if (a.sid !== inst.id) return; cmd = a.cmd; send(true, a.sid); }} onNo={() => (ask = null)} />{/if}
