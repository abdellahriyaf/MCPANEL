<script>
  import { api, setCsrf } from '../api.js';
  export let onDone;
  export let notice = '';
  let username = '', password = '', code = '', err = '', busy = false;
  async function go() {
    busy = true; err = '';
    try { const r = await api('POST', '/api/login', { username, password, code }); setCsrf(r.csrf); onDone(r); }
    catch (e) { err = e.message; } finally { busy = false; }
  }
</script>
<div class="login"><div class="card">
  <div class="brand"><span class="logo"></span> Minecraft Control Panel</div>
  <form on:submit|preventDefault={go}>
    {#if notice && !err}<div class="err" role="status">{notice}</div>{/if}
    <label for="u">Username</label><input id="u" bind:value={username} autocomplete="username" required />
    <label for="p">Password</label><input id="p" type="password" bind:value={password} autocomplete="current-password" required />
    <label for="c">6-digit code (if enabled)</label><input id="c" bind:value={code} inputmode="numeric" autocomplete="one-time-code" maxlength="6" />
    {#if err}<div class="err" role="alert">{err}</div>{/if}
    <p><button class="primary" disabled={busy}>{busy ? 'Signing in…' : 'Sign in'}</button></p>
  </form>
</div></div>
