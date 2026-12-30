<script>
  import { itemName } from '../items.js';
  import Confirm from './Confirm.svelte';
  export let reg = null;        // the server's registry
  export let regErr = '';
  export let queue = [];        // effects waiting for this player's next login
  export let qErr = '';
  export let onmagic;           // posts one magic request, returns the answer
  export let oncancel = null;   // (entry id) cancels a queued effect

  import { assetURL } from '../items.js';
  let mode = 'effect', effect = '', potion = '', seconds = 60, level = 1, msg = '', err = '', busy = false, ask = null;
  $: effects = (reg && reg.effects) || [];
  $: potions = (reg && reg.potions) || [];
  $: if (effects.length && !effects.some((e) => e.id === effect)) effect = effects[0].id;
  $: if (potions.length && !potions.some((p) => p.id === potion)) potion = potions[0].id;
  $: chosenPotion = potions.find((p) => p.id === potion) || null;
  $: note = reg && reg.notes ? (reg.notes.find((n) => /effect|potion/i.test(n)) || '') : '';
  $: canUse = effects.length > 0;

  const COLORS = { speed: '#33ebff', slowness: '#8bafe0', haste: '#d9c043', mining_fatigue: '#4a4217', strength: '#ffc700', instant_health: '#f82423', instant_damage: '#a9656a', jump_boost: '#fdff84', nausea: '#551d4a', regeneration: '#cd5cab', resistance: '#9146f0', fire_resistance: '#ff9900', water_breathing: '#98dac0', invisibility: '#f6f6f6', blindness: '#1f1f23', night_vision: '#c2ff66', hunger: '#587653', weakness: '#484d48', poison: '#87a363', wither: '#736156', health_boost: '#f87d23', absorption: '#2552a5', saturation: '#f82421', glowing: '#94a061', levitation: '#ceffff', luck: '#59c106', unluck: '#c0a44d', slow_falling: '#f3cfb9', conduit_power: '#1dc2d1', dolphins_grace: '#88a3be', bad_omen: '#0b6138', hero_of_the_village: '#44ff44', darkness: '#292721' };
  const colour = (id) => COLORS[id.split(':').pop()] || '#8a8a8a';
  const ROMAN = ['', 'I', 'II', 'III', 'IV', 'V', 'VI'];
  const TIMES = [[30, '0:30'], [90, '1:30'], [180, '3:00'], [480, '8:00'], [3600, '1 hour']];
  $: chosenEffect = effects.find((e) => e.id === effect) || null;
  $: maxLevel = (chosenEffect && chosenEffect.maxLevel) || 256;
  $: if (level > maxLevel) level = maxLevel;
  function fxName(id) {
    const e = effects.find((x) => x.id === id);
    return e ? e.name : itemName(id);
  }
  const base = (id) => String(id).replace(/:(long|strong)_/, ':');
  const kindOf = (id) => (id.includes(':long_') ? 'Longer' : id.includes(':strong_') ? 'Stronger' : 'Normal');
  function potionSummary(p) {
    return (p.effects || []).map((f) => `${fxName(f.effect)} ${f.level} (${f.seconds}s)`).join(', ');
  }
  function when(iso) {
    try { return new Date(iso).toLocaleString(); } catch { return iso; }
  }
  function askFor(kind) {
    msg = ''; err = '';
    if (kind === 'effect') {
      const e = effects.find((x) => x.id === effect);
      if (!e) { err = 'Choose an effect from this server\'s list first.'; return; }
      if (!Number.isInteger(seconds) || seconds < 1 || seconds > 1000000) { err = 'Effect time must be 1 to 1000000 seconds.'; return; }
      if (!Number.isInteger(level) || level < 1 || level > maxLevel) { err = `Effect level must be 1 to ${maxLevel}.`; return; }
      ask = { title: `Give ${e.name} ${level} to the player?`, action: 'Give', body: `${e.name} level ${level} for ${seconds} seconds. If the player is online it is given now; if offline it waits in the login queue and starts counting when they next log in.`, kind, effect: e.id, seconds, level };
    } else if (kind === 'potion') {
      const p = chosenPotion;
      if (!p) { err = 'Choose a potion from this server\'s list first.'; return; }
      if (!p.effects || !p.effects.length) { err = 'That potion has no effects on this server, so it is not supported here.'; return; }
      ask = { title: `Give ${p.name} to the player?`, action: 'Give', body: `${p.name} gives: ${potionSummary(p)}. If the player is online it is given now; if offline it waits in the login queue and starts counting when they next log in.`, kind, potion: p.id };
    } else if (kind === 'clear') {
      ask = { title: 'Remove all effects from the player?', action: 'Remove all', body: 'All active effects are cleared right away. This only works while the player is online. Effects waiting in the login queue are not touched.', kind: 'clear' };
    }
  }
  async function yes() {
    const a = ask;
    ask = null;
    if (!a || busy) return;
    busy = true; msg = ''; err = '';
    try {
      const body = a.kind === 'potion' ? { kind: 'potion', potion: a.potion } : { kind: 'effect', effect: a.kind === 'clear' ? '' : a.effect, seconds: a.seconds || 0, level: a.level || 0 };
      const r = await onmagic(body);
      // the server answers with the list of queued entries (older tests use a count)
      const n = r && Array.isArray(r.queued) ? r.queued.length : (r && r.queued) || 1;
      if (a.kind === 'clear') msg = 'All active effects were removed.';
      else if (r && r.online === false) msg = `Player is offline: added to the login queue (${n} effect${n === 1 ? '' : 's'}). It is given once on their next login.`;
      else msg = 'Effect given to the online player.';
    } catch (e) { err = e.message; }
    finally { busy = false; }
  }
  async function cancel(entry) {
    if (!oncancel || busy) return;
    err = ''; msg = '';
    try { await oncancel(entry.id); msg = `Cancelled ${fxName(entry.effect)} ${entry.level}.`; }
    catch (e) { err = e.message; }
  }
  function give(kind) { askFor(kind); }
</script>

<div class="tools mcp effects">
  <h3>Status effects &amp; brewing</h3>
  <div class="hero"><img alt="" src={assetURL('brewing_stand')} /></div>
  {#if !reg && regErr}
    <p class="err" role="alert">{regErr}</p>
  {:else if !reg}
    <p class="mute" role="status">Loading effects…</p>
  {:else if !canUse}
    <p role="status">The server's Minecraft version could not be detected, so no effect list is loaded. {note}</p>
  {:else}
    <div class="tabs small" role="tablist" aria-label="Effect source">
      <button type="button" role="tab" aria-selected={mode === 'effect'} class:on={mode === 'effect'} on:click={() => { mode = 'effect'; msg = ''; err = ''; }}>Effect</button>
      <button type="button" role="tab" aria-selected={mode === 'potion'} class:on={mode === 'potion'} on:click={() => { mode = 'potion'; msg = ''; err = ''; }} disabled={!potions.length}>Potion</button>
    </div>
    {#if mode === 'effect'}
      <fieldset><legend>Select effect{#if chosenEffect}: {chosenEffect.name}{/if}</legend>
        <div class="tiles" role="group" aria-label="Effect">
          {#each effects as fx (fx.id)}
            <button type="button" class="tile" class:on={effect === fx.id} aria-pressed={effect === fx.id} aria-label={fx.name} title={fx.name} on:click={() => (effect = fx.id)}><i style="background:{colour(fx.id)}" aria-hidden="true"></i><img alt="" src={assetURL('effect.' + fx.id.split(':').pop())} on:error={(ev) => (ev.currentTarget.style.display = 'none')} /></button>
          {/each}
        </div>
      </fieldset>
      <div class="line">
        <span class="name">Level</span>
        {#if maxLevel <= 6}
          <span class="pips">
            {#each Array(maxLevel) as _, i}
              <button type="button" class="pip" class:on={level === i + 1} aria-pressed={level === i + 1} aria-label={`Level ${i + 1}`} on:click={() => (level = i + 1)}>{ROMAN[i + 1]}</button>
            {/each}
          </span>
        {:else}
          <input type="number" min="1" max={maxLevel} bind:value={level} aria-label="Level" />
        {/if}
      </div>
      <div class="line">
        <span class="name">Duration</span>
        <input type="range" min="0" max={TIMES.length - 1} step="1" value={Math.max(0, TIMES.findIndex((t) => t[0] === seconds))} aria-label="Duration slider" on:input={(ev) => (seconds = TIMES[+ev.currentTarget.value][0])} />
        <span class="pips">
          {#each TIMES as [s, label]}
            <button type="button" class="pip" class:on={seconds === s} aria-pressed={seconds === s} on:click={() => (seconds = s)}>{label}</button>
          {/each}
          <label>Seconds <input type="number" min="1" max="1000000" bind:value={seconds} aria-label="Seconds" /></label>
        </span>
      </div>
      <div class="row">
        <button type="button" class="primary" disabled={busy} on:click={() => give('effect')}>Give effect</button>
        <button type="button" disabled={busy} on:click={() => give('clear')}>Remove all effects</button>
      </div>
      <p class="mute">An online player gets it now. An offline player gets it on their next login.</p>
    {:else}
      <label class="row">Potion
        <div class="tiles" role="group" aria-label="Potion">
          {#each potions.filter((p) => base(p.id) === p.id) as p (p.id)}
            <button type="button" class="tile" class:on={base(potion) === p.id} aria-pressed={base(potion) === p.id} aria-label={p.name} title={p.name} on:click={() => (potion = p.id)}><img alt="" src={assetURL('effect.' + ((p.effects && p.effects[0] && p.effects[0].effect) || p.id).split(':').pop())} on:error={(ev) => (ev.currentTarget.style.display = 'none')} /></button>
          {/each}
        </div>
        {#if chosenPotion}
          <div class="row" role="group" aria-label="Potion type">
            {#each potions.filter((p) => base(p.id) === base(potion)) as v (v.id)}
              <button type="button" class:on={potion === v.id} aria-pressed={potion === v.id} on:click={() => (potion = v.id)}>{kindOf(v.id)} · {potionSummary(v)}</button>
            {/each}
          </div>
        {/if}
      </label>
      {#if chosenPotion}
        {#if chosenPotion.effects && chosenPotion.effects.length}
          <p class="mute" role="status">{potionSummary(chosenPotion)}</p>
        {:else}
          <p class="mute" role="status">This potion has no effects on this server, so it is not supported here.</p>
        {/if}
      {/if}
      <div class="row"><button type="button" disabled={busy || !chosenPotion || !chosenPotion.effects || !chosenPotion.effects.length} on:click={() => give('potion')}>Give potion</button></div>
      <p class="mute">A potion gives the effects listed above. Offline, they are queued and given once on the next login.</p>
    {/if}
  {/if}

  {#if msg}<p class="ok" role="status">{msg}</p>{/if}
  {#if err}<p class="err" role="alert">{err}</p>{/if}

  <div class="queue">
    <h4>Waiting for next login {queue.length ? `(${queue.length})` : ''}</h4>
    {#if qErr}<p class="err" role="alert">{qErr}</p>{/if}
    {#if queue.length}
      <ul>
        {#each queue as q (q.id)}
          <li>
            <span><b>{fxName(q.effect)}</b> {q.level} · {q.seconds}s{#if q.createdAt} <span class="mute">· queued {when(q.createdAt)}</span>{/if}{#if q.error} <span class="err">· not given: {q.error}</span>{/if}</span>
            {#if oncancel}<button type="button" on:click={() => cancel(q)} disabled={busy} aria-label={`Cancel ${fxName(q.effect)} ${q.level}`}>Cancel</button>{/if}
          </li>
        {/each}
      </ul>
    {:else if !qErr}
      <p class="mute">No effects are waiting for this player.</p>
    {/if}
    <p class="mute">Saved in the panel, so they survive restarts and panel updates. Each effect is given once, when the player is seen online; its countdown starts then.</p>
  </div>
</div>
{#if ask}
  <Confirm title={ask.title} body={ask.body} action={ask.action} onYes={yes} onNo={() => (ask = null)} />
{/if}

