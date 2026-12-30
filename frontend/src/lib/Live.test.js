import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';

vi.mock('../api.js', async (orig) => ({ ...(await orig()), api: vi.fn() }));
import { api } from '../api.js';
import Live from './Live.svelte';

const t0 = 1_800_000_000_000;
const response = (extra = {}) => ({
  range: '1h', from: t0, to: t0 + 3_600_000, hasTps: true,
  latest: { t: t0 + 3_600_000, mem: 64.4, load: 1.25, tps: 19.5 },
  samples: [
    { t: t0, mem: 50, load: 0.8, tps: 20 },
    { t: t0 + 1_800_000, mem: 60, load: 1, tps: 19.8 },
    { t: t0 + 3_600_000, mem: 64.4, load: 1.25, tps: 19.5 },
  ],
  ...extra,
});

beforeEach(() => { api.mockReset(); });

const rect = (svg) => { svg.getBoundingClientRect = () => ({ left: 0, top: 0, right: 680, bottom: 280, width: 680, height: 280 }); };

describe('Live', () => {
  it('loads the default range and shows values, axes, presets and zoom', async () => {
    api.mockResolvedValue(response());
    const { container, unmount } = render(Live, { inst: { id: 's1' } });
    expect(await screen.findByText('19.5')).toBeInTheDocument();
    expect(screen.getByText('64%')).toBeInTheDocument();
    expect(screen.getByText('1.25')).toBeInTheDocument();
    expect(api).toHaveBeenCalledWith('GET', '/api/instances/s1/live/history?range=1h');
    const svg = container.querySelector('svg.perfchart');
    expect(svg.querySelectorAll('polyline')).toHaveLength(3);
    expect(screen.getByText('100%')).toBeInTheDocument();
    expect(screen.getByText('Time')).toBeInTheDocument();
    expect(screen.getByText(/Showing the last 1h\./)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '1h' })).toHaveAttribute('aria-pressed', 'true');

    const out = screen.getByLabelText('Zoom out');
    expect(out).toBeDisabled();
    await fireEvent.click(screen.getByLabelText('Zoom in'));
    expect(out).not.toBeDisabled();
    expect(screen.getByText(/zoomed to the last 36\.0 min/)).toBeInTheDocument();
    await fireEvent.click(out);
    expect(out).toBeDisabled();
    unmount();
  });

  it('switches ranges and requests the matching history', async () => {
    api.mockImplementation(async (m, p) => (p.includes('range=sec') ? response({ range: 'sec', from: t0, to: t0 + 180_000, samples: [{ t: t0 + 180_000, mem: 64.4, load: 1.25, tps: 19.5 }] }) : response({ range: 'today', from: t0 - 3_600_000, to: t0 })));
    const { unmount } = render(Live, { inst: { id: 's1' } });
    await screen.findByText('19.5');
    for (const name of ['Today', '12h', '6h', '30m', '10m', '1m', 'Seconds']) expect(screen.getByRole('button', { name })).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: 'Seconds' }));
    expect(await screen.findByText(/Showing the last 3 minutes\./)).toBeInTheDocument();
    expect(api).toHaveBeenCalledWith('GET', '/api/instances/s1/live/history?range=sec');
    expect(screen.getByRole('button', { name: 'Seconds' })).toHaveAttribute('aria-pressed', 'true');
    await fireEvent.click(screen.getByRole('button', { name: 'Today' }));
    expect(await screen.findByText(/Showing today since 00:00\./)).toBeInTheDocument();
    expect(api).toHaveBeenCalledWith('GET', '/api/instances/s1/live/history?range=today');
    unmount();
  });

  it('picks any point by pointer, pins it, and clears it', async () => {
    api.mockResolvedValue(response());
    const { container, unmount } = render(Live, { inst: { id: 's1' } });
    await screen.findByText('19.5');
    const svg = container.querySelector('svg.perfchart');
    rect(svg);
    await fireEvent(svg, new MouseEvent('pointermove', { clientX: 350, clientY: 120, bubbles: true }));
    expect(await screen.findByText(/Selected \d\d-\d\d \d\d:\d\d:\d\d/)).toBeInTheDocument();
    expect(screen.getByText('60%')).toBeInTheDocument();
    await fireEvent.pointerDown(svg, { clientX: 350, clientY: 120, pointerId: 1 });
    await fireEvent.pointerUp(svg, { clientX: 350, clientY: 120, pointerId: 1 });
    await fireEvent.click(svg, { clientX: 350, clientY: 120 });
    await fireEvent(svg, new MouseEvent('pointerleave'));
    expect(screen.getByRole('button', { name: 'Clear' })).toBeInTheDocument();
    expect(screen.getByText(/Selected/)).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: 'Clear' }));
    expect(screen.queryByText(/Selected/)).toBeNull();
    unmount();
  });

  it('is usable with the keyboard', async () => {
    api.mockResolvedValue(response());
    const { container, unmount } = render(Live, { inst: { id: 's1' } });
    await screen.findByText('19.5');
    const svg = container.querySelector('svg.perfchart');
    const readout = () => container.querySelector('.perf-readout').textContent.replace(/\s+/g, ' ');
    await fireEvent.keyDown(svg, { key: 'ArrowLeft' });
    await screen.findByText(/Selected/);
    expect(readout()).toContain('Memory: 64%');
    await fireEvent.keyDown(svg, { key: 'ArrowLeft' });
    expect(readout()).toContain('Memory: 60%');
    await fireEvent.keyDown(svg, { key: 'Home' });
    expect(readout()).toContain('Memory: 50%');
    await fireEvent.keyDown(svg, { key: 'End' });
    expect(readout()).toContain('Memory: 64%');
    await fireEvent.keyDown(svg, { key: 'Escape' });
    expect(screen.queryByText(/Selected/)).toBeNull();
    unmount();
  });

  it('explains when a range has no TPS and shows load errors', async () => {
    api.mockResolvedValue(response({ hasTps: false, latest: { t: t0 + 3_600_000, mem: 64.4, load: 1.25 }, samples: [{ t: t0 + 3_600_000, mem: 64.4, load: 1.25 }] }));
    const { unmount } = render(Live, { inst: { id: 's1' } });
    expect(await screen.findByText('No TPS readings in this range. TPS is recorded while the server runs and RCON is reachable.')).toBeInTheDocument();
    unmount();
    api.mockRejectedValue(new Error('panel offline'));
    render(Live, { inst: { id: 's2' } });
    expect(await screen.findByRole('alert')).toHaveTextContent('panel offline');
  });
});
