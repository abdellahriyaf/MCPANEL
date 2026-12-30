<script>
  import { api } from '../api.js';
  let info = null, err = '', ok = '', password = '', fresh = '', code = '', setup = null;
  api('GET', '/api/account').then((r) => (info = r)).catch((e) => (err = e.message));
  async function send(action) {
    err = ''; ok = '';
    try {
      const r = await api('POST', '/api/account', { action, password, new: fresh, code });
      if (action === 'totp-start') setup = r;
      else { ok = 'Saved. Sign in again.'; setTimeout(() => location.reload(), 1500); }
    } catch (e) { err = e.message; }
  }
</script>
<div class="page-head"><div><h1>My account</h1><p class="page-sub">Your password and two-step login.</p></div></div>
{#if err}<div class="err" role="alert">{err}</div>{/if}{#if ok}<div class="ok" role="status">{ok}</div>{/if}
{#if info?.role === 'owner'}<p class="card">The owner account is changed with the mcpanel set-owner command on the server.</p>
{:else if info}
  <div class="card">
    <p><label for="me-pass">Current password (needed for any change)</label> <input id="me-pass" type="password" bind:value={password} autocomplete="current-password"></p>
    <p><label for="me-new">New password (at least 12 characters)</label> <input id="me-new" type="password" bind:value={fresh} autocomplete="new-password"></p>
    <p><button class="primary" disabled={!password || fresh.length < 12} on:click={() => send('password')}>Change password</button></p>
  </div>
  <div class="card">
    <h2>Two-step login: {info.twoStep ? 'on' : 'off'}</h2>
    {#if info.twoStep}<button disabled={!password} on:click={() => send('totp-off')}>Turn off</button>
    {:else if setup}
      <p>In your authenticator app choose "Enter a setup key" and type this key:</p><p><code>{setup.secret}</code></p>
      <p><a href={setup.link}>Or open it in an app on this device</a></p>
      <p><label for="me-code">6-digit code from the app</label> <input id="me-code" inputmode="numeric" maxlength="6" bind:value={code}> <button class="primary" disabled={code.length !== 6} on:click={() => send('totp-confirm')}>Turn on</button></p>
    {:else}<button disabled={!password} on:click={() => send('totp-start')}>Set up</button>{/if}
  </div>
{/if}
