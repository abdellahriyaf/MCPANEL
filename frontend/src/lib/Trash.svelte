<script>
  import { api, formatSize } from '../api.js';
  import Confirm from './Confirm.svelte';
  export let refresh = () => {};
  let list = [], err = '', ok = '', loading = true, busy = false, ask = null;
  const kinds = { files: 'File or folder', world: 'World', leftover: 'Leftover folder', server: 'Server' };
  const when = (t) => new Date(t).toLocaleString();
  async function load() {
    try { const r = await api('GET', '/api/trash'); list = Array.isArray(r) ? r : []; }
    catch (e) { err = e.message; }
    loading = false;
  }
  async function act() {
    const { kind, item } = ask; ask = null; busy = true; err = ''; ok = '';
    try {
      const url = `/api/trash/${encodeURIComponent(item.id)}`;
      if (kind === 'restore') { await api('POST', `${url}/restore`, { confirm: true }); ok = `Restored ${item.name}.`; await refresh(); }
      else { await api('DELETE', url, { confirm: true }); ok = `Deleted ${item.name} forever.`; }
    } catch (e) { err = e.message; }
    await load(); busy = false;
  }
  load();
</script>
<div class="page-head"><div><h1>Trash</h1><p class="page-sub">Deleted items are kept for 7 days, then removed for good. They still use disk space until then.</p></div></div>
{#if err}<div class="err" role="alert">{err}</div>{/if}
{#if ok}<p role="status">{ok}</p>{/if}
<div class="mc-card table-wrap"><table class="mc-table stack-sm"><thead><tr><th>Item</th><th>Server</th><th>Size</th><th>Deleted</th><th>Removed on</th><th class="right">Actions</th></tr></thead><tbody>
  {#each list as t (t.id)}<tr><td data-label="Item"><b>{t.name}</b><br><span class="mute">{kinds[t.kind] || t.kind}{t.path && t.path !== t.name ? `: ${t.path}` : ''}</span></td>
    <td data-label="Server">{t.server || '—'}</td><td data-label="Size">{formatSize(t.bytes)}</td>
    <td data-label="Deleted">{when(t.deletedAt)}{t.by ? ` by ${t.by}` : ''}</td><td data-label="Removed on">{when(t.expiresAt)}</td>
    <td data-label="Actions" class="right"><span class="row-actions">
      <button class="mc-btn xs" disabled={busy} on:click={() => (ask = { kind: 'restore', item: t })}>Restore</button>
      <button class="mc-btn xs mc-btn-danger" disabled={busy} on:click={() => (ask = { kind: 'delete', item: t })}>Delete forever</button></span></td></tr>
  {:else}<tr><td colspan="6" class="mute">{loading ? 'Loading…' : err ? 'Couldn’t load the trash.' : 'The trash is empty.'}</td></tr>{/each}
</tbody></table></div>
{#if ask}<Confirm title={ask.kind === 'restore' ? `Restore ${ask.item.name}?` : `Delete ${ask.item.name} forever?`}
  body={ask.kind === 'restore' ? 'It goes back where it was. For files and worlds, the server must be stopped.' : 'This cannot be undone.'}
  action={ask.kind === 'restore' ? 'Restore' : 'Delete forever'} danger={ask.kind !== 'restore'} onYes={act} onNo={() => (ask = null)} />{/if}
