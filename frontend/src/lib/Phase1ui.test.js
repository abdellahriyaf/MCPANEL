import { render, screen, fireEvent, cleanup } from '@testing-library/svelte';
import { tick } from 'svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
vi.mock('../api.js', () => ({ api: vi.fn(), formatSize: () => '1 KB' }));
import { api } from '../api.js';
import Progress from './Progress.svelte';
import LiveLog from './LiveLog.svelte';
import Backups from './Backups.svelte';
import WorldMap from './WorldMap.svelte';
import Cloud from './Cloud.svelte';

let stream;
class FakeStream { constructor() { stream = this; } close() {} }
const hide = (v) => { Object.defineProperty(document, 'hidden', { configurable: true, get: () => v }); document.dispatchEvent(new Event('visibilitychange')); };
beforeEach(() => { api.mockReset(); vi.stubGlobal('EventSource', FakeStream); });
afterEach(() => { cleanup(); delete document.hidden; vi.useRealTimers(); vi.unstubAllGlobals(); });

test('progress: slow when idle, fast during a job, silent when hidden', async () => {
  vi.useFakeTimers();
  api.mockResolvedValue({});
  render(Progress);
  await vi.advanceTimersByTimeAsync(4900);
  expect(api).toHaveBeenCalledTimes(1);
  api.mockResolvedValue({ label: 'Installing' });
  await vi.advanceTimersByTimeAsync(100 + 1500);
  expect(api).toHaveBeenCalledTimes(3);
  hide(true);
  await vi.advanceTimersByTimeAsync(60000);
  expect(api).toHaveBeenCalledTimes(3);
  hide(false);
  await vi.advanceTimersByTimeAsync(0);
  expect(api).toHaveBeenCalledTimes(4);
});

test('live log: pause, then reconnect keeps old lines', async () => {
  api.mockResolvedValue({});
  render(LiveLog, { inst: { id: 's1', state: 'active' }, canSend: false });
  await tick();
  stream.onmessage({ data: 'first line' }); await tick();
  await fireEvent.click(screen.getByText('Pause'));
  stream.onmessage({ data: 'second line' }); await tick();
  expect(screen.queryByText('second line')).toBeNull();
  await fireEvent.click(screen.getByText('Resume'));
  expect(screen.getByText('second line')).toBeTruthy();
  stream.onerror(); await tick();
  expect(screen.getByText(/Connection lost/)).toBeTruthy();
  await fireEvent.click(screen.getByText('Reconnect'));
  expect(screen.getByText('first line')).toBeTruthy();
});

test('restore lists shortcuts that were left out', async () => {
  api.mockImplementation(async (method, url) => {
    if (url.endsWith('/restore')) return { safetyBackup: 'abc', leftOut: ['world/outside-link'] };
    if (url.endsWith('/backups')) return { backups: [{ name: 'snap1', size: 1 }] };
    return new Promise(() => {});
  });
  render(Backups, { inst: { id: 's1', state: 'inactive' }, canOperate: true, canConfig: true });
  await fireEvent.click(await screen.findByText('Restore'));
  const buttons = screen.getAllByText('Restore');
  await fireEvent.click(buttons[buttons.length - 1]);
  expect(await screen.findByText('world/outside-link')).toBeTruthy();
});

test('map does not ask for players while the server is off', async () => {
  api.mockResolvedValue({ regions: [], marks: [] });
  render(WorldMap, { inst: { id: 's1', state: 'inactive' } });
  await tick();
  expect(api.mock.calls.filter((c) => c[1].endsWith('/players'))).toHaveLength(0);
});

test('cloud restore lists shortcuts that were left out', async () => {
  api.mockImplementation(async (method, url) => url === '/api/cloud'
    ? { installed: true, connected: [], status: { restoreAt: '2026-12-29T10:00:00Z', restoreProvider: 'mega', restoreResult: 'ok', restoreLeftOut: ['world/outside-link'] } }
    : {});
  render(Cloud, { inst: { id: 's1', state: 'inactive' } });
  expect(await screen.findByText('world/outside-link')).toBeTruthy();
});

test('backup limit is empty and cannot be saved when it cannot load', async () => {
  api.mockRejectedValue(new Error('not configured'));
  render(Backups, { inst: { id: 's1', state: 'inactive' }, canOperate: true, canConfig: true });
  expect(await screen.findByText(/load this setting/)).toBeTruthy();
  expect(screen.getByLabelText(/Most backups/).value).toBe('');
  expect(screen.getByText('Save limit').disabled).toBe(true);
});
