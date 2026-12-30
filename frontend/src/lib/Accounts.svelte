<script>
  import { api } from '../api.js';
  import Confirm from './Confirm.svelte';
  let users = [], err = '', ok = '', name = '', password = '', role = 'staff', doomed = null, editing = false, resetTwoStep = false;
  async function load() { try { users = (await api('GET', '/api/users')).users; } catch (e) { err = e.message; } }
  async function save() {
    err = ''; ok = '';
    try {
      await api('POST', '/api/users', { name, password, role, new: !editing, resetTwoStep });
      ok = `Saved ${name}. Give them the panel address, this name and the password.`;
      name = ''; password = ''; editing = false; resetTwoStep = false; await load();
    } catch (e) { err = e.message; }
  }
  async function remove() {
    const who = doomed; doomed = null; err = ''; ok = '';
    try { await api('DELETE', `/api/users/${encodeURIComponent(who)}`); ok = `Removed ${who}.`; await load(); }
    catch (e) { err = e.message; }
  }
  function change(u) { name = u.name; role = u.role; password = ''; editing = true; resetTwoStep = false; }
  load();
</script>
<div class="page-head"><div><h1>Accounts</h1><p class="page-sub">Who can sign in, and what they can do.</p></div></div>
{#if err}<div class="err" role="alert">{err}</div>{/if}{#if ok}<div class="ok" role="status">{ok}</div>{/if}
<div class="card">
  <p><b>Staff</b> can start, stop and restart, create backups, send safe commands (say, kick, whitelist, time, weather) and see players.</p>
  <p><b>Viewer</b> can only look.</p>
  <p class="mute">Only you, the owner, can change files, mods, settings, restores and accounts. Staff and viewers can turn on two-step login themselves under My account.</p>
</div>
<div class="card">
  <h2>{editing ? `Change ${name}` : 'Add an account'}</h2>
  <p><label for="u-name">Name</label> <input id="u-name" bind:value={name} disabled={editing} maxlength="64" autocomplete="off"></p>
  <p><label for="u-pass">{editing ? 'New password' : 'Password'} (at least 12 characters)</label> <input id="u-pass" type="password" bind:value={password} autocomplete="new-password"></p>
  <p><label for="u-role">Role</label> <select id="u-role" bind:value={role}><option value="staff">Staff</option><option value="viewer">Viewer</option></select></p>
  {#if editing}<label><input type="checkbox" bind:checked={resetTwoStep}> Turn off their two-step login (lost phone)</label>{/if}
  <p><button class="primary" on:click={save} disabled={!name || password.length < 12}>Save</button>
    {#if editing}<button on:click={() => { editing = false; name = ''; password = ''; }}>Cancel</button>{/if}</p>
</div>
<div class="mc-card table-wrap"><table class="mc-table stack-sm"><thead><tr><th>Name</th><th>Role</th><th class="right">Actions</th></tr></thead><tbody>
  {#each users as u}<tr><td data-label="Name">{u.name}</td><td data-label="Role">{u.role}</td><td data-label="Actions" class="right">{#if u.role !== 'owner'}<button class="mc-btn xs" on:click={() => change(u)}>Change</button> <button class="mc-btn xs mc-btn-danger" on:click={() => (doomed = u.name)}>Remove</button>{/if}</td></tr>{/each}
</tbody></table></div>
{#if doomed}<Confirm title="Remove this account?" body={`${doomed} will be signed out and cannot sign in again.`} action="Remove" onYes={remove} onNo={() => (doomed = null)} />{/if}
