import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';

vi.mock('../api.js', async (orig) => ({ ...(await orig()), api: vi.fn() }));
import { api } from '../api.js';
import Overview from './Overview.svelte';
import Power from './Power.svelte';

const health = { load: [0.5, 0.4, 0.3], cpus: 4, memTotalKB: 8388608, memAvailKB: 4194304, uptimeSec: 90000, panelRssKB: 9000, disks: [{ id: 's1', freeBytes: 5e9, totalBytes: 10e9 }] };
const inst = { id: 's1', name: 'Survival', mcVersion: '1.21.1', loader: 'fabric', state: 'active', rssKB: 2097152, pid: 42 };

beforeEach(() => { api.mockReset(); });

describe('Overview', () => {
  it('shows health numbers', async () => {
    api.mockResolvedValue(health);
    render(Overview, { inst, refresh: vi.fn(), canOperate: true });
    expect(await screen.findByText('50% used')).toBeInTheDocument();
    expect(screen.getByText('1d 1h')).toBeInTheDocument();
    expect(screen.getByText(/4 cores/)).toBeInTheDocument();
  });
  it('still renders when health is unavailable', async () => {
    api.mockRejectedValue(new Error('x'));
    render(Overview, { inst, refresh: vi.fn(), canOperate: true });
    expect(await screen.findByText('Survival')).toBeInTheDocument();
    expect(screen.queryByText('Health')).toBeNull();
  });
  it('asks before stopping and viewers cannot control', async () => {
    api.mockImplementation(async (m, p, b) => (b && b.confirm ? { ok: true } : Promise.reject(Object.assign(new Error('c'), { code: 'confirmation_required' }))));
    const r = render(Power, { inst, refresh: vi.fn(), canOperate: true });
    await fireEvent.click(screen.getByRole('button', { name: 'Stop' }));
    expect(await screen.findByText('Stop this server?')).toBeInTheDocument();
    r.unmount();
    render(Power, { inst, refresh: vi.fn(), canOperate: false });
    expect(screen.getByRole('button', { name: 'Stop' })).toBeDisabled();
  });
  it('shows the live performance chart in place of the TPS chart', async () => {
    api.mockImplementation(async (m, p) => (p.includes('/live/history') ? { range: '1h', from: 0, to: 3_600_000, hasTps: true, latest: { t: 3_600_000, mem: 64, load: 1.25, tps: 19.5 }, samples: [{ t: 3_600_000, mem: 64, load: 1.25, tps: 19.5 }] } : p.endsWith('/players') ? { online: { online: 1, max: 20 } } : p === '/api/history' ? { samples: [] } : p === '/api/health' ? health : {}));
    const { unmount } = render(Overview, { inst, refresh: vi.fn(), canOperate: true });
    expect(await screen.findByText('19.5')).toBeInTheDocument();
    expect(screen.getByRole('img', { name: /Live performance chart/ })).toBeInTheDocument();
    expect(screen.getByLabelText('Zoom in')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Seconds' })).toBeInTheDocument();
    expect(screen.queryByText('TPS telemetry')).toBeNull();
    unmount();
  });
  it('shows players and TPS cards', async () => {
    api.mockImplementation(async (m, p) => (p.endsWith('/players') ? { online: { online: 2, max: 20, sample: ['Alex', 'Steve'] } } : p === '/api/history' ? { samples: [{ tps: { s1: 19.96 } }] } : p === '/api/health' ? health : {}));
    render(Overview, { inst, refresh: vi.fn(), canOperate: true });
    expect(await screen.findByText('2 / 20')).toBeInTheDocument();
    expect(screen.getByText('Alex, Steve')).toBeInTheDocument();
    expect(screen.getByText('20.0')).toBeInTheDocument();
  });
});
