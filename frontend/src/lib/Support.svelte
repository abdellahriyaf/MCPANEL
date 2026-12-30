<script>
  export let inst;
  // Compare "1.20.1" style versions; unknown versions give no warning.
  const older = (v, min) => {
    if (!/^\d+\.\d+/.test(v || '')) return false;
    const a = v.split('.').map(Number), b = min.split('.').map(Number);
    for (let i = 0; i < 3; i++) if ((a[i] || 0) !== (b[i] || 0)) return (a[i] || 0) < (b[i] || 0);
    return false;
  };
  $: loader = (inst.loader || 'unknown').toLowerCase();
  $: notes = [
    older(inst.mcVersion, '1.20.3') && 'Before Minecraft 1.20.3, TPS is shown only on Paper, Forge and NeoForge.',
    loader === 'vanilla' && 'Vanilla servers cannot load mods, so the Mods page will not apply.',
    older(inst.mcVersion, '1.16') && 'Live player positions need Minecraft 1.16 or newer.',
  ].filter(Boolean);
</script>
<div class="card">
  <h2>This server</h2>
  <p>{inst.loader || 'Unknown type'} {inst.mcVersion || '(version not detected)'}{inst.supportLabel ? ` · ${inst.supportLabel}` : ''}</p>
  {#each notes as n}<p class="mute">{n}</p>{:else}<p class="mute">No known limits for this type and version.</p>{/each}
</div>
