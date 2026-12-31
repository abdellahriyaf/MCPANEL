<script>
  import { onMount, onDestroy } from 'svelte';
  import { api, setCsrf, setUnauthorized, stateLabel } from './api.js';
  import { GLOBAL_VIEWS, allowedViews, parseRoute, routeFor, sectionsFor, pageEntries } from './routes.js';
  import Power from './lib/Power.svelte'; import Trash from './lib/Trash.svelte'; import InventoryPage from './lib/InventoryPage.svelte';
  import SetVersion from './lib/SetVersion.svelte';
  import Login from './lib/Login.svelte'; import Overview from './lib/Overview.svelte'; 
  import Settings from './lib/Settings.svelte'; import Worlds from './lib/Worlds.svelte'; import Mods from './lib/Mods.svelte';
  import Backups from './lib/Backups.svelte'; import Players from './lib/Players.svelte'; import LiveLog from './lib/LiveLog.svelte'; import Mcp from './lib/Mcp.svelte';
  import History from './lib/History.svelte'; import Support from './lib/Support.svelte';
  import Alerts from './lib/Alerts.svelte'; import Schedules from './lib/Schedules.svelte'; import WorldMap from './lib/WorldMap.svelte'; import FullLog from './lib/FullLog.svelte'; import Files from './lib/Files.svelte'; import Chat from './lib/Chat.svelte'; import Maintenance from './lib/Maintenance.svelte'; import Audit from './lib/Audit.svelte'; import Accounts from './lib/Accounts.svelte'; import MyAccount from './lib/MyAccount.svelte'; import Servers from './lib/Servers.svelte'; import CraftyMigration from './lib/CraftyMigration.svelte';

  let menu = false, me = null, ready = false, instances = [], sel = '', view = 'overview', features = [], loadErr = '', es, notice = '';
  
  async function boot() {
    try { me = await api('GET', '/api/me'); setCsrf(me.csrf); } catch { me = null; }
    ready = true; if (me) await start();
  }
  async function start() {
    loadErr = '';
    try {
      [instances, features] = await Promise.all([api('GET', '/api/instances'), api('GET', '/api/features')]);
      applyLocation();
      listen();
    } catch (e) { if (e?.status !== 401) loadErr = e.message; }
  }
  async function refresh() {
    instances = await api('GET', '/api/instances');
    if (!instances.some((i) => i.id === sel)) {
      sel = instances.length ? instances[0].id : '';
      if (!GLOBAL_VIEWS.has(view)) syncUrl(true);
    }
  }
  function listen() { // pushes changed statuses only; server does no work when no tab is open
    if (es) es.close();
    es = new EventSource('/api/events');
    es.addEventListener('status', (e) => {
      const ch = JSON.parse(e.data);
      instances = instances.map((i) => ch.find((c) => c.id === i.id) || i);
    });
    // The stream cannot read HTTP status codes. On a stream error, check the
    // session: a 401 makes api() call the sign-in hook above.
    es.onerror = () => { if (me) api('GET', '/api/me').catch(() => {}); };
  }
  async function logout() {
    try { await api('POST', '/api/logout', {}); } catch { /* already signed out */ }
    if (es) { es.close(); es = null; }
    me = null; notice = ''; instances = []; features = []; sel = ''; view = 'overview'; tps = null;
  }
  function sessionEnded() {
    if (es) { es.close(); es = null; }
    if (me) notice = 'Your session expired. Sign in again.';
    setCsrf('');
    me = null; ready = true; menu = false; palette = false; drop = false; loadErr = '';
  }
  setUnauthorized(sessionEnded);
  async function signedIn(r) { notice = ''; me = r; setCsrf(r.csrf); await start(); }
  function syncUrl(replace = false) {
    const url = routeFor(view, sel);
    if (location.pathname === url) return;
    if (replace) history.replaceState({ view, sel }, '', url);
    else history.pushState({ view, sel }, '', url);
  }
  function applyLocation() {
    const r = parseRoute(location.pathname);
    const allowedNow = allowedViews(me ? me.role : '');
    const nextView = allowedNow.has(r.view) ? r.view : 'overview';
    let nextSel = sel;
    if (r.server && instances.some((i) => i.id === r.server)) nextSel = r.server;
    if (!instances.some((i) => i.id === nextSel)) nextSel = instances.length ? instances[0].id : '';
    view = nextView; sel = nextSel;
    syncUrl(true);
  }
  function onPop() { if (me && ready) applyLocation(); }
  const go = (key) => {
    if (!allowedViews(me ? me.role : '').has(key)) return;
    if (!GLOBAL_VIEWS.has(key) && !instances.some((i) => i.id === sel)) sel = instances.length ? instances[0].id : '';
    view = key; menu = false; palette = false; drop = false; q = '';
    syncUrl();
    window.scrollTo(0, 0);
  };
  function pickServer(id) {
    sel = id;
    if (me && !GLOBAL_VIEWS.has(view)) syncUrl();
  }
  const themes = [['overworld', 'Overworld', 'Grass, oak and stone'], ['nether', 'Nether', 'Netherrack and lava'], ['end', 'End', 'Obsidian and purpur']];
  let theme = 'overworld', collapsed = false, drop = false, palette = false, q = '';
  try { theme = localStorage.getItem('mcpanel-theme') || theme; } catch { /* private mode */ }
  $: { document.documentElement.dataset.theme = theme; try { localStorage.setItem('mcpanel-theme', theme); } catch { /* not kept */ } }
  $: sections = sectionsFor(role || '');
  $: pages = pageEntries(role || '');
  $: found = pages.filter(([, n]) => n.toLowerCase().includes(q.trim().toLowerCase()));
  $: section = sections.find((s) => s.views.includes(view)) || null;
  const openServer = (id) => { pickServer(id); palette = false; drop = false; q = ''; };
  $: serverHits = q.trim() ? instances.filter((i) => i.name.toLowerCase().includes(q.trim().toLowerCase())) : [];
  function keys(e) {
    if ((e.ctrlKey || e.metaKey) && e.key === 'k') { e.preventDefault(); palette = !palette; q = ''; }
    else if (e.key === 'Escape') { palette = false; drop = false; menu = false; }
  }
  let tps = null;
  async function readTps(id) {
    try { const h = await api('GET', '/api/history'); const l = h.samples && h.samples[h.samples.length - 1]; if (id === sel) tps = l?.tps?.[id] ?? null; } catch { tps = null; }
  }
  $: if (me && sel) { tps = null; readTps(sel); }
  onMount(() => { window.addEventListener('popstate', onPop); boot(); });
  onDestroy(() => { window.removeEventListener('popstate', onPop); if (es) es.close(); });
  $: inst = instances.find((i) => i.id === sel);
  $: role = me && me.role;
  $: canOp = role === 'owner';
  // Staff may run the server but not change it.
  $: canRun = canOp || role === 'staff';
</script>
<svelte:window on:keydown={keys} />
{#if !ready}<p class="empty">Loading…</p>
{:else if !me}<Login notice={notice} onDone={signedIn} />
{:else}
<div class="shell">
  {#if menu}<button class="mobile-backdrop open" aria-label="Close menu" on:click={() => (menu = false)}></button>{/if}
  <aside class="sidebar" class:collapsed class:mobile-open={menu} aria-label="Primary navigation">
    <div class="brand-head">
      <button class="brand-wrap" aria-label="Go to Overview" on:click={() => go('overview')}>
        <span class="logo-box"><svg class="side-logo" width="24" height="24" viewBox="0 0 28 28" aria-hidden="true"><path d="M14 2.5L24.5 8.5L14 14.5L3.5 8.5Z" fill="var(--logo-top)"/><path d="M3.5 8.5L14 14.5V25.5L3.5 19.5Z" fill="var(--logo-side-l)"/><path d="M3.5 8.5L14 14.5V17.4L3.5 11.4Z" fill="var(--logo-rim-l)"/><path d="M24.5 8.5L14 14.5V25.5L24.5 19.5Z" fill="var(--logo-side-r)"/><path d="M24.5 8.5L14 14.5V17.4L24.5 11.4Z" fill="var(--logo-rim-r)"/><path d="M14 2.5L24.5 8.5V19.5L14 25.5L3.5 19.5V8.5Z" fill="none" stroke="#0a0806" stroke-width="1.3"/></svg></span>
        <span class="logo-wordmark"><span class="logo-title">mc<span class="text-accent">panel</span></span><span class="logo-dim">{theme.toUpperCase()}</span></span>
      </button>
      <button class="collapse-btn" aria-label="Collapse sidebar" on:click={() => (collapsed = !collapsed)}>{collapsed ? '›' : '‹'}</button>
      <button class="mobile-close-btn" aria-label="Close menu" on:click={() => (menu = false)}>✕</button>
    </div>
    <nav class="sidebar-nav">
      {#each sections as s}<div class="nav-group">
        <button class="nav-item" class:active={s.views.includes(view)} aria-current={s.views.includes(view) ? 'page' : undefined} title={s.label} on:click={() => go(s.views[0])}>
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d={s.icon}/></svg><span class="nav-label">{s.label}</span>{#if s.key === 'servers'}<span class="mc-badge nav-badge">{instances.length}</span>{/if}</button>
      </div>{/each}
    </nav>
    <div class="dim-switcher themes-menu">{#each themes as [k, n]}<button class="dim-pill" class:active={theme === k} on:click={() => (theme = k)}>{n.toUpperCase()}</button>{/each}</div>
    <div class="sidebar-footer"><div class="op-card"><span class="op-avatar">{me.user.slice(0, 2).toUpperCase()}</span><div class="footer-meta"><div class="op-name">{me.user}</div><div class="op-sub">{me.role} · <button class="mc-btn xs" on:click={logout}>Sign out</button></div></div></div></div>
  </aside>
  <div class="main-col">
    <header class="topbar">
      <div class="topbar-left">
        <button class="mc-btn icon-only mobile-menu-btn" aria-label="Open menu" on:click={() => (menu = true)}>☰</button>
        <div class="server-switch-wrap">
          <button class="mc-btn sm" aria-haspopup="menu" aria-expanded={drop} on:click={() => (drop = !drop)}><span class="px-lamp" class:online={inst?.state === 'active'}></span><span class="truncate">{inst ? inst.name : 'No server'}</span> ▾</button>
          {#if drop}<div class="server-dropdown mc-card open" role="menu"><div class="dd-title">Switch server</div>
            {#each instances as i}<button class="dd-item" class:active={i.id === sel} role="menuitem" on:click={() => { pickServer(i.id); drop = false; }}><span>{i.name}</span><span class="mute2">{stateLabel(i.state)}</span></button>{/each}</div>{/if}
        </div>
        {#if inst}<span class="mc-pill status-pill-wrap"><span class="font-pixel" class:text-accent={inst.state === 'active'} style:font-size="8px">{stateLabel(inst.state).toUpperCase()}</span>{#if inst.state === 'active' && tps !== null}<span class="font-pixel" style:font-size="8px">· {tps.toFixed(1)} TPS</span>{/if}</span>{/if}
      </div>
      <div class="topbar-right">
        <div class="dim-switcher" role="group" aria-label="Theme">{#each themes as [k, n]}<button class="dim-pill" class:active={theme === k} aria-pressed={theme === k} on:click={() => (theme = k)}>{n.toUpperCase()}</button>{/each}</div>
        <button class="mc-btn sm desktop-only" aria-label="Search pages" on:click={() => (palette = true)}>⌕ <span class="mc-badge">^K</span></button>
        {#if inst}<Power {inst} {refresh} canOperate={canRun} canKill={canOp} />{/if}
      </div>
    </header>
    <main class="main-content">
      <div class="stack">
      {#if me.dev}<div class="banner">Development mode — all server data is simulated.</div>{/if}
      {#if loadErr}<div class="err" role="alert">{loadErr}</div>
      {:else}
      {#if section && section.tabs.length > 1}<div class="page-tabs" role="tablist" aria-label={section.label}>{#each section.tabs as [key, name]}<button class="mc-btn sm" class:mc-btn-active={view === key} role="tab" aria-selected={view === key} on:click={() => go(key)}>{name}</button>{/each}</div>{/if}
      {#if inst && inst.versionKnown === false && !GLOBAL_VIEWS.has(view)}<SetVersion {inst} owner={canOp} {refresh} />{/if}
      {#if view === 'servers'}<Servers {instances} {refresh} {go} select={pickServer} {sel} canConfig={canOp} canLogs={canRun} createEnabled={!!(features.find((f) => f.key === 'servers') || {}).createEnabled} installEnabled={!!(features.find((f) => f.key === 'servers') || {}).installEnabled} />
      {:else if view === 'accounts'}<Accounts />
      {:else if view === 'audit'}<Audit />{#if inst}<History {inst} />{/if}
      {:else if view === 'alerts'}<div class="page-head"><div><h1>Alerts</h1><p class="page-sub">Discord messages when something goes wrong.</p></div></div><Alerts />
      {:else if view === 'mcp'}<Mcp />
      {:else if view === 'migration'}<CraftyMigration />
      {:else if view === 'me'}<MyAccount />
      {:else if view === 'trash' && canOp}<Trash {refresh} />
      {:else if !inst}<div class="card empty">No servers yet. Open <b>Servers</b> in the menu to add one.</div>
      {:else if view === 'overview'}<Overview {inst} {go} isOwner={canOp} canLogs={canRun} />
      {:else if view === 'console' && role !== 'viewer'}<LiveLog {inst} canSend={canRun} /><FullLog {inst} />
      {:else if view === 'chat' && role !== 'viewer'}<Chat {inst} canSend={canRun} />
      {:else if view === 'players'}<Players {inst} canView={canRun} {canOp} />
      {:else if view === 'inventory'}<InventoryPage {inst} canView={canRun} owner={canOp} />
      {:else if view === 'map'}<WorldMap {inst} canConfig={canOp} />
      {:else if view === 'worlds'}<Worlds {inst} canConfig={canOp} {refresh} />
      {:else if view === 'mods'}<Mods {inst} canOperate={canOp} canConfig={canOp} />
      {:else if view === 'files'}<Files {inst} canEdit={canOp} />
      {:else if view === 'backups'}<Backups {inst} canOperate={canRun} canConfig={canOp} />
      {:else if view === 'schedules'}<Schedules {inst} canEdit={canOp} />
      {:else if view === 'maintenance'}<Maintenance {inst} canRun={canRun} />
      {:else if view === 'config'}<div class="card"><h2>Dimension theme</h2><div class="grid-3">{#each themes as [k, n, d]}<button class="mc-btn theme-card" aria-pressed={theme === k} on:click={() => (theme = k)}><span class="font-pixel" style:font-size="9px">{n.toUpperCase()}</span><span class="mute">{d}</span></button>{/each}</div></div><Settings {inst} canConfig={canOp} /><Support {inst} />{/if}
      {/if}
      </div>
    </main>
    <footer class="release-warning">Version 0.x-pre · Experimental. For test servers only.</footer>
  </div>
</div>
{#if palette}<div class="modal-wrap open top-aligned"><button class="mobile-backdrop open" aria-label="Close search" on:click={() => (palette = false)}></button>
  <div class="modal-box mc-card" role="dialog" aria-label="Search pages and servers" style:z-index="60"><div class="cmd-head">⌕ <!-- svelte-ignore a11y-autofocus --><input autofocus bind:value={q} placeholder="Search pages and servers..." aria-label="Search pages and servers" on:keydown={(e) => e.key === 'Enter' && (found[0] ? go(found[0][0]) : serverHits[0] && openServer(serverHits[0].id))}></div>
    <div class="cmd-results">{#each found as [key, name]}<button class="cmd-row" on:click={() => go(key)}>{name}</button>{/each}{#if serverHits.length}<div class="dd-title">Switch server</div>{#each serverHits as s}<button class="cmd-row" on:click={() => openServer(s.id)}><span>{s.name}</span><span class="mute2">{stateLabel(s.state)}</span></button>{/each}{/if}{#if !found.length && !serverHits.length}<p class="mute">No matching pages or servers.</p>{/if}</div></div></div>{/if}
{/if}
