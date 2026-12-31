import { render, screen, fireEvent, cleanup } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
import Trash from './Trash.svelte';

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
const item = { id: 'abcdefghijklmnop', kind: 'world', server: 'main', name: 'old', path: 'old', bytes: 2048, deletedAt: '2026-12-31T10:00:00Z', expiresAt: '2027-01-07T10:00:00Z', by: 'owner' };
function stub(fail) {
  const f = vi.fn(async (url, o) => (o.method === 'GET'
    ? { ok: true, status: 200, json: async () => [item] }
    : { ok: !fail, status: fail ? 409 : 200, json: async () => (fail ? { error: 'stop the server before restoring' } : { ok: true }) }));
  vi.stubGlobal('fetch', f);
  return f;
}
const sent = (f) => f.mock.calls.filter(([, o]) => o.method !== 'GET').map(([u, o]) => [o.method, u, o.body]);

test('restore asks first, then sends confirm', async () => {
  const f = stub(); const refresh = vi.fn();
  render(Trash, { refresh });
  await fireEvent.click(await screen.findByRole('button', { name: 'Restore' }));
  expect(sent(f)).toEqual([]);
  await fireEvent.click(screen.getAllByRole('button', { name: 'Restore' }).at(-1));
  await screen.findByText('Restored old.');
  expect(sent(f)).toEqual([['POST', `/api/trash/${item.id}/restore`, '{"confirm":true}']]);
  expect(refresh).toHaveBeenCalled();
});

test('delete forever can be cancelled, then confirmed', async () => {
  const f = stub();
  render(Trash);
  await fireEvent.click(await screen.findByRole('button', { name: 'Delete forever' }));
  await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
  expect(sent(f)).toEqual([]);
  await fireEvent.click(screen.getByRole('button', { name: 'Delete forever' }));
  await fireEvent.click(screen.getAllByRole('button', { name: 'Delete forever' }).at(-1));
  await screen.findByText('Deleted old forever.');
  expect(sent(f)[0][0]).toBe('DELETE');
});

test('shows why a restore was refused', async () => {
  stub(true);
  render(Trash);
  await fireEvent.click(await screen.findByRole('button', { name: 'Restore' }));
  await fireEvent.click(screen.getAllByRole('button', { name: 'Restore' }).at(-1));
  expect((await screen.findByRole('alert')).textContent).toContain('stop the server');
});
