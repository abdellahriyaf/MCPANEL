<script>
  import { onDestroy } from 'svelte';
  import { api } from '../api.js';
  export let inst, canSend = false;
  let lines = [], msg = '', err = '', ok = '', loading = false, sending = false, later;
  onDestroy(() => clearTimeout(later));
  async function load() {
    err = ''; loading = true;
    try { lines = (await api('GET', `/api/instances/${inst.id}/logs?lines=1000`)).lines.filter((l) => /\]: (\[Not Secure\] )?(<[^>]+>|\[(Server|Rcon)\])/.test(l)); }
    catch (e) { err = e.message; }
    loading = false;
  }
  async function send() {
    if (sending || !msg.trim()) return;
    ok = ''; sending = true;
    err = '';
    try { await api('POST', `/api/instances/${inst.id}/console`, { command: `say ${msg}` }); msg = ''; ok = 'Sent.'; clearTimeout(later); later = setTimeout(load, 1000); }
    catch (e) { err = e.message; }
    sending = false;
  }
  function parse(l) {
    const m = l.match(/^\[([^\]]*)\].*?\]: (?:\[Not Secure\] )?(?:<([^>]+)>|\[(Server|Rcon)\]) ?(.*)$/);
    return m ? { at: m[1], who: m[2] || m[3], text: m[4] } : { at: '', who: 'Log', text: l };
  }
  $: id = inst.id;
  $: id, load();
</script>
<div class="page-head"><div><h1>In-Game Chat</h1><p class="page-sub">Chat from the server log. Refresh for new messages.</p></div><button class="mc-btn sm" on:click={load} disabled={loading}>{loading ? 'Loading…' : 'Refresh'}</button></div>
{#if err}<div class="err" role="alert">{err}</div>{/if}
<div class="mc-card chat-box">
  <div class="chat-msgs">{#each lines.map(parse) as m}<div class="chat-msg"><span class="op-avatar">{m.who.slice(0, 2).toUpperCase()}</span><div class="chat-bubble"><div class="chat-meta"><b>{m.who}</b><span class="mute2">{m.at}</span></div>{m.text}</div></div>{:else}<p class="empty">No chat messages yet.</p>{/each}</div>
  {#if canSend}<form class="chat-form" on:submit|preventDefault={send}><span class="font-pixel text-accent" style:font-size="8px">[SERVER]</span><input bind:value={msg} maxlength="200" aria-label="Message" placeholder="Broadcast message to players…"><button class="mc-btn sm mc-btn-primary" disabled={!msg.trim() || sending}>{sending ? 'Sending…' : 'Send'}</button></form>{/if}
</div>
{#if ok}<div class="ok" role="status">{ok}</div>{/if}
