import { render, screen, fireEvent, cleanup } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
import Players from './Players.svelte';

afterEach(() => { cleanup(); vi.useRealTimers(); vi.unstubAllGlobals(); });
const refusal = 'another operation on this server is running (for example a backup); try again when it has finished';
const iv = { items: [{ slot: 0, id: 'minecraft:dirt', count: 5 }], enderChest: [], health: 20, food: 20, xpLevel: 0, gameMode: 0, saved: 'now' };
const ok = (v) => ({ ok: true, status: 200, json: async () => v });
function stub(read) {
  const f = vi.fn((url, o) => {
    if (o.method === 'POST') return Promise.resolve({ ok: false, status: 409, json: async () => ({ error: refusal }) });
    if (url.endsWith('/inventory')) return read();
    if (url.endsWith('/players')) return Promise.resolve(ok({ known: [{ name: 'Alex', uuid: 'u1' }], online: { sample: ['Alex'] } }));
    return Promise.resolve(ok(url.includes('item-assets') ? [] : {}));
  });
  vi.stubGlobal('fetch', f);
  return f;
}
const reads = (f) => f.mock.calls.filter(([u, o]) => o.method === 'GET' && u.endsWith('/inventory')).length;

test('a refused move is shown and the inventory is read again', async () => {
  const f = stub(() => Promise.resolve(ok(iv)));
  render(Players, { inst: { id: 'main', state: 'inactive' }, canView: true, canOp: true });
  await fireEvent.click(await screen.findByRole('button', { name: 'Inv' }));
  const from = await screen.findByRole('button', { name: /dirt/i });
  const to = screen.getAllByRole('button', { name: 'Hotbar (empty)' })[0];
  const before = reads(f);
  await fireEvent.mouseDown(from, { button: 0 });
  await fireEvent.mouseEnter(to);
  await fireEvent.mouseUp(to, { button: 0 });
  await fireEvent.mouseUp(window, { button: 0 });
  await vi.waitFor(() => expect(screen.getByRole('alert').textContent).toContain('another operation'));
  expect(reads(f)).toBeGreaterThan(before);
});

test('a slow server is not asked again while a read is still running', async () => {
  vi.useFakeTimers();
  const f = stub(() => new Promise(() => {}));
  render(Players, { inst: { id: 'main', state: 'active' }, canView: true, canOp: true });
  await vi.advanceTimersByTimeAsync(10);
  await fireEvent.click(screen.getByRole('button', { name: 'Inv' }));
  await vi.advanceTimersByTimeAsync(30000);
  expect(reads(f)).toBe(1);
});
