<script>
  import Confirm from './Confirm.svelte';
  import Editor from './Editor.svelte';
  import { api, formatSize } from '../api.js';
  export let inst, canEdit = false;
  let editable = false, ok = '', base = '';
  let path = '', entries = [], text = null, err = '', loading = false, find = '', saving = false, progress = '', picked = [], doomed = null, leaving = false;
  async function remove() {
    const sid = inst.id, names = doomed, at = path; doomed = null; err = ''; ok = ''; loading = true;
    let msg = '';
    try { await api('DELETE', `/api/instances/${sid}/files?path=${encodeURIComponent(at)}` + names.map((n) => `&name=${encodeURIComponent(n)}`).join('')); }
    catch (e) { msg = e.message; }
    if (sid !== inst.id) return;
    await open(at); err = msg;
    if (!msg) ok = `Moved ${names.length} ${names.length === 1 ? 'item' : 'items'} to the trash.`;
  }
  $: zipURL = `/api/instances/${inst.id}/download?path=${encodeURIComponent(path)}` + picked.map((n) => `&name=${encodeURIComponent(n)}`).join('');
  $: shown = find ? entries.filter((e) => e.name.toLowerCase().includes(find.toLowerCase())) : entries;
  async function open(p) {
    loading = true; err = ''; ok = ''; picked = [];
    if (p !== path) find = '';
    const sid = inst.id;
    try {
      const r = await api('GET', `/api/instances/${sid}/files?path=${encodeURIComponent(p)}`);
      if (sid !== inst.id) return;
      path = r.path;
      if (r.entries) { entries = r.entries.sort((a, b) => b.dir - a.dir || a.name.localeCompare(b.name)); text = null; }
      else { text = r.text; base = r.text; editable = r.editable; }
    } catch (e) { err = e.message; } finally { loading = false; }
  }
  import { csrfToken, checkAuth } from '../api.js';
  // Each item is a file and the folder it goes into, below the one that is open.
  async function send(items) {
    if (!items.length) return;
    err = ''; ok = ''; loading = true;
    const sid = inst.id, at = path;
    let done = 0, skipped = 0, msg = '';
    for (const { file, sub } of items) {
      progress = `Uploading ${done + skipped + 1} of ${items.length}…`;
      try {
        const res = await fetch(`/api/instances/${sid}/upload?path=${encodeURIComponent(at)}&sub=${encodeURIComponent(sub)}&name=${encodeURIComponent(file.name)}`, { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': csrfToken() }, body: file });
        checkAuth(res);
        if (res.ok) { done++; continue; }
        const why = (await res.json().catch(() => ({}))).error || 'Upload failed';
        if (why.includes('already exists')) { skipped++; continue; }
        msg = `Stopped at ${file.name}: ${why}`;
      } catch { msg = `Stopped at ${file.name}: upload failed`; }
      break;
    }
    progress = '';
    if (sid !== inst.id) { loading = false; return; }
    await open(at); err = msg;
    ok = `Uploaded ${done} of ${items.length} files.` + (skipped ? ` ${skipped} already existed and were left as they are.` : '');
  }
  async function replace(e, name) {
    const file = e.target.files[0]; e.target.value = '';
    if (!file) return;
    err = ''; ok = ''; loading = true; progress = `Replacing ${name}…`;
    const sid = inst.id, at = path;
    let msg = '';
    try {
      const res = await fetch(`/api/instances/${sid}/upload?replace=1&path=${encodeURIComponent(at)}&name=${encodeURIComponent(name)}`, { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': csrfToken() }, body: file });
      checkAuth(res);
      if (!res.ok) msg = (await res.json().catch(() => ({}))).error || 'Upload failed';
    } catch { msg = 'Upload failed'; }
    progress = '';
    if (sid !== inst.id) { loading = false; return; }
    await open(at); err = msg;
    if (!msg) ok = `Replaced ${name}. The old version is in ${name}.bak.`;
  }
  function pick(e) {
    const items = [...e.target.files].map((file) => ({ file, sub: (file.webkitRelativePath || '').split('/').slice(0, -1).join('/') }));
    e.target.value = '';
    send(items);
  }
  async function walk(entry, sub, out) {
    if (entry.isFile) { out.push({ file: await new Promise((yes, no) => entry.file(yes, no)), sub }); return; }
    const reader = entry.createReader(), inner = sub ? `${sub}/${entry.name}` : entry.name;
    for (;;) {
      const part = await new Promise((yes, no) => reader.readEntries(yes, no));
      if (!part.length) return;
      for (const x of part) await walk(x, inner, out);
    }
  }
  async function drop(e) {
    if (!canEdit || text !== null || loading) return;
    // Entries must be taken before the first await.
    const roots = [...e.dataTransfer.items].map((i) => i.webkitGetAsEntry?.()).filter(Boolean);
    const plain = [...e.dataTransfer.files];
    const out = [];
    try { for (const r of roots) await walk(r, '', out); }
    catch { err = 'Could not read what was dropped.'; return; }
    send(roots.length ? out : plain.map((file) => ({ file, sub: '' })));
  }
  async function save() {
    err = ''; ok = ''; saving = true;
    try { await api('PUT', `/api/instances/${inst.id}/files?path=${encodeURIComponent(path)}`, { text, base }); base = text; ok = 'Saved. The old version is in a .bak file.'; }
    catch (e) { err = e.message; }
    saving = false;
  }
  $: id = inst.id;
  $: id, (doomed = null, open(''));
  const join = (n) => (path ? `${path}/${n}` : n);
  const up = () => open(path.split('/').slice(0, -1).join('/'));
</script>
<div class="page-head"><div><h1>Files</h1><p class="page-sub">Stop the server before editing. Each save keeps a .bak copy.</p></div></div>
<div class="card" role="region" aria-label="Files" on:dragover|preventDefault on:drop|preventDefault={drop}>
  <p><button on:click={() => (text !== null && editable && text !== base ? (leaving = true) : up())} disabled={!path || loading}>Back</button> <code>/{path}</code></p>
  {#if canEdit && text === null}<p><label>Upload files here (server stopped) <input type="file" multiple on:change={pick}></label></p>
    <p><label>Upload a whole folder here (server stopped) <input type="file" webkitdirectory on:change={pick}></label></p>
    <p class="mute">Or drag files and folders onto this box.</p>{/if}
  {#if err}<div class="err" role="alert">{err}</div>{/if}
  {#if ok}<div class="ok" role="status">{ok}</div>{/if}
  {#if text === null && entries.length}<p><input bind:value={find} placeholder="Search this folder" aria-label="Search this folder"></p>{/if}
  {#if loading}<p class="spin">{progress || 'Loading…'}</p>
  {:else if text !== null}
    {#if canEdit && editable}<Editor bind:text name={path} {saving} changed={text !== base} onSave={save} />
    {:else}<pre class="log">{text || '(empty file)'}</pre>{/if}
  {:else if !entries.length}<div class="empty">This folder is empty.</div>
  {:else if !shown.length}<div class="empty">Nothing in this folder matches.</div>
  {:else}
    {#if canEdit}<p><button on:click={() => (picked = shown.map((e) => e.name))}>Select all</button>
      {#if picked.length}<button on:click={() => (picked = [])}>Clear</button> <a class="btn" href={zipURL} download>Download {picked.length} selected (.zip)</a> <button class="danger" on:click={() => (doomed = [...picked])}>Delete selected</button>{/if}</p>{/if}
    <div class="flist">{#each shown as e (e.name)}
    <span class="fname">{#if canEdit}<input type="checkbox" bind:group={picked} value={e.name} aria-label={`Select ${e.name}`}>{/if}
    <button on:click={() => open(join(e.name))}>{e.dir ? `${e.name}/` : e.name}</button></span>
    <span class="mute">{e.dir ? '' : formatSize(e.size)}</span>
    <span>{#if canEdit && e.dir}<a class="btn" href={`/api/instances/${inst.id}/download?path=${encodeURIComponent(path)}&name=${encodeURIComponent(e.name)}`} download>Download .zip</a>{:else if canEdit}<a class="btn" href={`/api/instances/${inst.id}/download?path=${encodeURIComponent(join(e.name))}`} download>Download</a> <label class="btn">Replace<input type="file" hidden on:change={(ev) => replace(ev, e.name)}></label>{/if}</span>
  {/each}</div>{/if}
</div>
{#if doomed}<Confirm title="Move to trash?" body={`${doomed.slice(0, 5).join(', ')}${doomed.length > 5 ? ` and ${doomed.length - 5} more` : ''} will move to the trash, including everything inside folders. The owner can restore it for 7 days. The server must be stopped.`} action="Delete" onYes={remove} onNo={() => (doomed = null)} />{/if}
{#if leaving}<Confirm title="Leave without saving?" body="Your changes to this file will be lost." action="Leave" onYes={() => { leaving = false; up(); }} onNo={() => (leaving = false)} />{/if}
