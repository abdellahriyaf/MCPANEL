<script>
  import { api, formatSize } from '../api.js';

  let report = null;
  let loading = false;
  let busy = '';
  let error = '';
  let message = '';

  async function dryRun() {
    loading = true;
    error = '';
    message = '';
    try { report = await api('GET', '/api/migration/crafty/dry-run'); }
    catch (e) { error = e.message; report = null; }
    finally { loading = false; }
  }

  async function importCandidate(candidate) {
    if (!confirm(`Copy ${candidate.name} into a new staging directory? The source will remain unchanged.`)) return;
    busy = candidate.source;
    error = '';
    message = '';
    try {
      const result = await api('POST', '/api/migration/crafty/import', { source: candidate.source, id: candidate.id });
      message = `${candidate.name} copied to ${result.destination}. It is not registered or started.`;
      await dryRun();
    } catch (e) { error = e.message; }
    finally { busy = ''; }
  }
</script>

<h1>Crafty migration</h1>
<p class="mute">Inventory a separate, read-only staging copy of your Crafty server storage. This does not connect to or modify a live Crafty installation.</p>
<div class="card">
  <div class="row">
    <button class="primary" on:click={dryRun} disabled={loading || !!busy}>{loading ? 'Scanning…' : 'Run dry-run scan'}</button>
  </div>
  <p class="mute">The panel checks server.properties, recognizable Fabric markers, world data, EULA, server JARs, backups, unreadable files, symlinks and target collisions.</p>
  {#if error}<div class="err" role="alert">{error}</div>{/if}
  {#if message}<div class="ok" role="status">{message}</div>{/if}
</div>

{#if report}
  <div class="card">
    <h2>Dry-run report</h2>
    <p class="mute">Scanned {report.scannedDirectories} directories under <code>{report.root}</code>; destination root: <code>{report.targetRoot}</code>.</p>
    {#each report.warnings || [] as warning}<p class="mute">{warning}</p>{/each}
    {#if !report.candidates.length}<div class="empty">No server directories were detected.</div>{/if}
    {#each report.candidates as c}
      <div class="proposal">
        <div class="row" style:justify-content="space-between">
          <div><b>{c.name}</b> <span class="pill">{c.importable ? 'eligible for staged copy' : 'not importable'}</span></div>
          <button class="primary" disabled={!c.importable || !!busy || loading} on:click={() => importCandidate(c)}>{busy === c.source ? 'Copying…' : 'Copy to staging'}</button>
        </div>
        <p class="mute"><code>{c.source}</code> · {c.loader} · MC {c.minecraftVersion || 'unverified'} · {c.fileCount} files · {formatSize(c.bytes)}</p>
        <p>Worlds: {c.worlds?.length ? c.worlds.join(', ') : 'not detected'} · EULA: {c.hasEula ? 'true' : 'not accepted'} · server JAR: {c.hasServerJar ? 'detected' : 'not detected'} · backups: {c.hasBackups ? 'detected' : 'not detected'}</p>
        {#each c.problems || [] as problem}<p class="err">{problem}</p>{/each}
        {#each c.warnings || [] as warning}<p class="mute">{warning}</p>{/each}
        <hr>
      </div>
    {/each}
    <p class="mute">A staged copy is not a complete migration. Review ownership and permissions, create or adopt a narrowly scoped systemd unit, and register the server manually. No source directory, service, process or production Crafty installation is changed.</p>
  </div>
{/if}
