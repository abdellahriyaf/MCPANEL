<script>
  import { api } from '../api.js';
  export let inst; export let owner = false; export let refresh = async () => {};
  let value = '', busy = false, err = '', shownFor = '';
  $: if (inst.id !== shownFor) { shownFor = inst.id; value = ''; err = ''; }
  $: valid = /^(1|2[6-9]|[3-9]\d)\.\d{1,3}(\.\d{1,3})?(-(pre|rc|snapshot)-?\d+)?$/.test(value.trim());
  async function save() {
    if (!valid || busy) return;
    busy = true; err = '';
    try { await api('PATCH', `/api/instances/${inst.id}`, { mcVersion: value.trim() }); await refresh(); }
    catch (e) { err = e.message; }
    busy = false;
  }
</script>
<section class="card" aria-label="Set version">
  <h2>Set version</h2>
  <p class="banner">The panel cannot tell which Minecraft version {inst.name} runs{inst.mcVersion ? ` (it found "${inst.mcVersion}")` : ''}. Actions that depend on the version are turned off so nothing gets damaged.</p>
  {#if !owner}<p class="mute">Ask the owner to set the version.</p>
  {:else if !inst.managed}<p class="mute">This server is defined in the panel's config file, so it cannot be changed here. Add <code>"mcVersion": "1.21.1"</code> (with your real version) to this server in <code>/etc/mcpanel/config.json</code>, then restart the panel.</p>
  {:else}
    <form class="row" on:submit|preventDefault={save}>
      <label for="set-version">Minecraft version</label>
      <input id="set-version" placeholder="for example 1.21.1" autocomplete="off" bind:value>
      <button class="primary" disabled={busy || !valid}>Set version</button>
    </form>
    <p class="mute">Use the exact version the server runs. A wrong one can damage items. Weekly snapshots such as 24w14a are not supported.</p>
    {#if err}<div class="err" role="alert">{err}</div>{/if}
  {/if}
</section>
