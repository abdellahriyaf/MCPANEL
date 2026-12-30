import { render, fireEvent } from '@testing-library/svelte';
import { vi, test, expect } from 'vitest';
const api = vi.fn(async (m, u) => u.endsWith('path=config')
  ? { path: 'config', entries: [] } : u.endsWith('path=') ? { path: '', entries: [{ name: 'config', dir: true }] } : {});
vi.mock('../api.js', () => ({ api: (...a) => api(...a), formatSize: () => '', csrfToken: () => '' }));
import Files from './Files.svelte';
test('a status update keeps the open folder', async () => {
  const r = render(Files, { inst: { id: 'a', state: 'active' } });
  await fireEvent.click(await r.findByText('config/'));
  await r.findByText('/config');
  await r.rerender({ inst: { id: 'a', state: 'inactive' } });
  await new Promise((f) => setTimeout(f, 20));
  expect(r.getByText('/config')).toBeTruthy();
  expect(api).toHaveBeenCalledTimes(2);
});

test('delete asks first, then sends the selected names', async () => {
  api.mockClear();
  const r = render(Files, { inst: { id: 'a', state: 'inactive' }, canEdit: true });
  await fireEvent.click(await r.findByLabelText('Select config'));
  await fireEvent.click(r.getByText('Delete selected'));
  expect(api.mock.calls.some((c) => c[0] === 'DELETE')).toBe(false);
  await fireEvent.click(r.getByText('Delete'));
  expect(api).toHaveBeenCalledWith('DELETE', '/api/instances/a/files?path=&name=config');
});
