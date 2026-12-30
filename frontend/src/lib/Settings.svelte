<script>
  import { api } from '../api.js';
  export let inst; export let canConfig;
  const fields = [
    ['motd', 'Message of the day', 'text'], ['max-players', 'Maximum players', 'number'],
    ['difficulty', 'Difficulty', ['peaceful', 'easy', 'normal', 'hard']], ['gamemode', 'Default game mode', ['survival', 'creative', 'adventure', 'spectator']],
    ['pvp', 'Players can fight each other', 'bool'], ['white-list', 'Only allow whitelisted players', 'bool'], ['online-mode', 'Verify players with Mojang (recommended on)', 'bool'],
    ['view-distance', 'View distance (chunks)', 'number'], ['simulation-distance', 'Simulation distance (chunks)', 'number'],
  ];
  let vals = {}, msg = '', err = '', loading = true, sim = false, saving = false;
  async function load() {
    loading = true; err = ''; msg = '';
    try { const r = await api('GET', `/api/instances/${inst.id}/properties`); vals = r.values; sim = r.simulated; }
    catch (e) { err = e.message; } finally { loading = false; }
  }
  async function save() {
    err = ''; msg = ''; saving = true;
    try { const r = await api('PUT', `/api/instances/${inst.id}/properties`, { values: vals }); msg = r.restartNeeded ? 'Saved. Restart the server for changes to apply.' : 'Saved.'; }
    catch (e) { err = e.message; }
    saving = false;
  }
  $: id = inst.id;
  $: id, load();
</script>
<div class="page-head"><div><h1>Settings</h1><p class="page-sub">A safe subset of server.properties.</p></div></div>
{#if sim}<div class="banner">Simulated settings (development fixture).</div>{/if}
<div class="card">
  {#if loading}<p class="spin">Loading…</p>{:else if err && !Object.keys(vals).length}<div class="err" role="alert">{err}</div>
  {:else}
  <form on:submit|preventDefault={save}>
    {#each fields.filter(([k]) => k !== 'simulation-distance' || !/^1\.([0-9]|1[0-7])(\.|$)/.test(inst.mcVersion || '')) as [k, label, type]}
      <label for={k}>{label}</label>
      {#if type === 'bool'}<select id={k} bind:value={vals[k]} disabled={!canConfig}><option value="true">Yes</option><option value="false">No</option></select>
      {:else if Array.isArray(type)}<select id={k} bind:value={vals[k]} disabled={!canConfig}>{#each type as o}<option value={o}>{o}</option>{/each}</select>
      {:else}<input id={k} bind:value={vals[k]} disabled={!canConfig} />{/if}
    {/each}
    {#if err}<div class="err" role="alert">{err}</div>{/if}{#if msg}<div class="ok" role="status">{msg}</div>{/if}
    <p><button class="primary" disabled={!canConfig || saving}>{saving ? 'Saving…' : 'Save settings'}</button></p>
  </form>{/if}
</div>
