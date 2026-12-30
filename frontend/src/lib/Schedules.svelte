<script>
  import { api } from '../api.js';
  import Confirm from './Confirm.svelte';
  export let inst, canEdit = false;
  const week = [[1, 'Mon'], [2, 'Tue'], [3, 'Wed'], [4, 'Thu'], [5, 'Fri'], [6, 'Sat'], [0, 'Sun']];
  let jobs = [], now = '', err = '', ok = '', ask = false, ready = false;
  async function call(id, method, body) {
    err = ''; ok = ''; ask = false;
    try {
      const r = await api(method, `/api/instances/${id}/schedule`, body);
      if (id !== inst.id) return;
      now = r.now; jobs = r.jobs; ready = true;
      if (body) ok = 'Saved.';
    } catch (e) {
      if (e.code === 'confirmation_required') ask = true;
      else err = e.message;
    }
  }
  function load(id) { jobs = []; ready = false; call(id, 'GET'); }
  function add() { ok = ''; jobs = [...jobs, { id: '', time: '04:00', days: week.map((d) => d[0]), action: 'restart', command: '', enabled: true }]; }
  function remove(n) { ok = ''; jobs = jobs.filter((_, i) => i !== n); }
  function toggle(job, day) {
    job.days = job.days.includes(day) ? job.days.filter((d) => d !== day) : [...job.days, day];
    ok = ''; jobs = jobs;
  }
  const save = (confirm) => call(inst.id, 'PUT', { jobs, confirm });
  $: id = inst.id;
  $: load(id);
</script>
<div class="page-head"><div><h1>Schedules</h1><p class="page-sub">Jobs run on the server’s clock. It is now {now}.</p></div></div>
{#if err}<div class="err" role="alert">{err}</div>{/if}{#if ok}<div class="ok">{ok}</div>{/if}
{#if ready && !jobs.length}<div class="card"><div class="empty">No scheduled jobs.</div></div>{/if}
<div class="cards">
{#each jobs as j, n}
  <fieldset class="card job" disabled={!canEdit}>
    <div class="row">
      <label>Time <input type="time" bind:value={j.time}></label>
      <label>Action <select bind:value={j.action}><option value="restart">Restart</option><option value="backup">Backup</option><option value="command">Command</option></select></label>
      <label class="check"><input type="checkbox" bind:checked={j.enabled}> On</label>
    </div>
    <div class="row" role="group" aria-label="Days">
      {#each week as [day, name]}<label class="check"><input type="checkbox" checked={j.days.includes(day)} on:change={() => toggle(j, day)}> {name}</label>{/each}
    </div>
    {#if j.action === 'command'}<label>Command <input bind:value={j.command} maxlength="300" placeholder="say Server restarts at midnight"></label>{/if}
    {#if j.action === 'backup'}<p class="mute">Stops the server, backs up, then starts it again. Old backups are removed by your retention settings.</p>{/if}
    {#if canEdit}<button on:click={() => remove(n)}>Remove job</button>{/if}
  </fieldset>
{/each}
</div>
<p class="mute">Online players are warned one minute before a restart or backup; if the warning cannot be sent and players may be online, the job is skipped. Jobs for one server run one at a time. A command is skipped if the server is off.</p>
{#if canEdit && ready}<div class="row"><button on:click={add} disabled={jobs.length >= 20}>Add job</button><button class="primary" on:click={() => save(false)}>Save</button></div>{/if}
{#if ask}<Confirm title="Run this command automatically?" body="A command here is outside the safe list. It will run on the chosen days with nobody watching, and could stop the server or change the world." action="Save anyway" onYes={() => save(true)} onNo={() => (ask = false)} />{/if}
