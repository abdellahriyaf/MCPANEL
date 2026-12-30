import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';

vi.mock('../api.js', async (orig) => ({ ...(await orig()), api: vi.fn() }));
import { api } from '../api.js';
import WorldMap from './WorldMap.svelte';

beforeEach(() => { api.mockReset(); });

describe('WorldMap', () => {
  it('asks for tiles one at a time, nearest spawn first', async () => {
    api.mockImplementation(async (m, p) => (p.endsWith('/map') ? { world: 'world', regions: [{ x: 3, z: 3, modTime: 1 }, { x: 0, z: 0, modTime: 2 }] } : {}));
    const { container } = render(WorldMap, { inst: { id: 's1' } });
    expect(await screen.findByText(/Drawing area 1 of 2/)).toBeInTheDocument();
    let tiles = container.querySelectorAll('image');
    expect(tiles.length).toBe(1);
    expect(tiles[0].getAttribute('href')).toContain('x=0&z=0');
    await fireEvent.load(tiles[0]);
    tiles = container.querySelectorAll('image');
    expect(tiles.length).toBe(2);
    await fireEvent.error(tiles[1]);
    expect(screen.getByText(/2 areas\. 1 could not be drawn/)).toBeInTheDocument();
  });
  it('lines the grid up exactly with the map frame and border', async () => {
    api.mockImplementation(oneRegion);
    const { container } = render(WorldMap, { inst: { id: 's1' } });
    await screen.findByText(/World “world”|Drawing area/);
    await fireEvent.click(screen.getByRole('checkbox', { name: /Grid/ }));
    const frame = container.querySelector('rect.map-frame');
    const grid = container.querySelector('rect[fill="url(#mapgrid)"]');
    const pat = container.querySelector('pattern#mapgrid');
    for (const attr of ['x', 'y']) {
      expect(Number(pat.getAttribute(attr))).toBeCloseTo(Number(frame.getAttribute(attr)));
      expect(Number(grid.getAttribute(attr))).toBeCloseTo(Number(frame.getAttribute(attr)));
    }
    expect(Number(grid.getAttribute('width'))).toBeCloseTo(Number(frame.getAttribute('width')));
    expect(Number(grid.getAttribute('height'))).toBeCloseTo(Number(frame.getAttribute('height')));
    expect(container.querySelector('svg.map').getAttribute('preserveAspectRatio')).toBe('xMidYMid meet');
  });
  it('says when nothing is explored', async () => {
    api.mockImplementation(async (m, p) => (p.endsWith('/map') ? { world: 'world', regions: [] } : {}));
    render(WorldMap, { inst: { id: 's1' } });
    expect(await screen.findByText('No explored areas yet.')).toBeInTheDocument();
  });
  it('copes with a very large world and says it is cut short', async () => {
    const regions = Array.from({ length: 200000 }, (_, i) => ({ x: i, z: 0, modTime: 1 }));
    api.mockImplementation(async (m, p) => (p.endsWith('/map') ? { world: 'world', regions, truncated: true } : {}));
    render(WorldMap, { inst: { id: 's1' } });
    expect(await screen.findByText(/This world is very large/)).toBeInTheDocument();
    expect(screen.queryByRole('alert')).toBeNull();
  });
  const oneRegion = async (m, p) => (p.endsWith('/map') ? { world: 'world', regions: [{ x: 0, z: 0, modTime: 1 }] } : p.endsWith('/marks') ? { marks: [{ id: 'a', kind: 'home', dim: 'overworld', x: 10, z: 20, name: 'Base', comment: '' }] } : {});
  async function clickMap(container, x, y) {
    const svg = container.querySelector('svg.map');
    svg.getScreenCTM = () => ({ a: 1, d: 1, e: 0, f: 0 });
    await fireEvent.click(svg, { clientX: x, clientY: y });
  }
  it('offers coordinates and a mark of a chosen type on a click', async () => {
    api.mockImplementation(oneRegion);
    const { container } = render(WorldMap, { inst: { id: 's1' } });
    await screen.findByText(/World “world”|Drawing area/);
    await clickMap(container, 80, 40);
    expect(screen.getByText('X 80, Z 40')).toBeInTheDocument();
    await fireEvent.change(screen.getByLabelText('Mark type'), { target: { value: 'home' } });
    await fireEvent.click(screen.getByText('Add mark here'));
    expect(screen.getByText('New mark')).toBeInTheDocument();
    expect(screen.getByLabelText('X').value).toBe('80');
    expect(screen.getByLabelText('Name').value).toBe('home');
    expect(screen.queryByText('X 80, Z 40')).toBeNull();
  });
  it('lets a viewer copy coordinates but not add marks', async () => {
    api.mockImplementation(oneRegion);
    const writeText = vi.fn(async () => {});
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    const { container } = render(WorldMap, { inst: { id: 's1' }, canConfig: false });
    await screen.findByText(/World “world”|Drawing area/);
    await clickMap(container, 5, 6);
    expect(screen.queryByText('Add mark here')).toBeNull();
    await fireEvent.click(screen.getByText('Copy coordinates'));
    expect(writeText).toHaveBeenCalledWith('5, 6');
  });
  it('keeps marks the same screen size when zooming', async () => {
    api.mockImplementation(oneRegion);
    const { container } = render(WorldMap, { inst: { id: 's1' } });
    await waitFor(() => expect(container.querySelector('g.mark')).not.toBeNull());
    const scale = () => Number(container.querySelector('g.mark').getAttribute('transform').match(/scale\((.+)\)/)[1]);
    const width = () => Number(container.querySelector('svg.map').getAttribute('viewBox').split(' ')[2]);
    const before = scale() / width();
    await fireEvent.click(screen.getByLabelText('Zoom in'));
    expect(scale() / width()).toBeCloseTo(before);
  });
  it('selects chunks with a button and exports them as a zip file', async () => {
    api.mockImplementation(oneRegion);
    const fetchMock = vi.fn(async () => ({ ok: true, headers: { get: () => '0' }, blob: async () => new Blob(['zip']) }));
    vi.stubGlobal('fetch', fetchMock);
    const create = vi.fn(() => 'blob:x');
    vi.stubGlobal('URL', { createObjectURL: create, revokeObjectURL: vi.fn() });
    const save = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
    const { container } = render(WorldMap, { inst: { id: 's1' } });
    await screen.findByText(/World “world”|Drawing area/);
    const pick = screen.getByRole('button', { name: 'Select chunks' });
    expect(pick).toHaveAttribute('aria-pressed', 'false');
    await fireEvent.click(pick);
    expect(pick).toHaveAttribute('aria-pressed', 'true');
    await clickMap(container, 20, 20);
    expect(screen.getByText('1 selected')).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: 'Export chunks (.zip)' }));
    await waitFor(() => expect(fetchMock).toHaveBeenCalled());
    expect(fetchMock.mock.calls[0][0]).toBe('/api/instances/s1/map/export');
    expect(JSON.parse(fetchMock.mock.calls[0][1].body)).toEqual({ dim: 'overworld', chunks: [[1, 1]] });
    expect(create).toHaveBeenCalled();
    expect(await screen.findByText(/Chunks exported as a zip/)).toBeInTheDocument();
    expect(save).toHaveBeenCalled();
    save.mockRestore();
    vi.unstubAllGlobals();
  });
  it('switches to a biome view and drops the height while it is on', async () => {
    api.mockImplementation(oneRegion);
    const { container } = render(WorldMap, { inst: { id: 's1' } });
    await screen.findByText(/World .*world|Drawing area/);
    const tile = () => container.querySelector('image')?.getAttribute('href') || '';
    expect(tile()).not.toContain('biomes=1');
    await fireEvent.input(screen.getByLabelText('Height (Y)'), { target: { value: '-59' } });
    await fireEvent.click(screen.getByText('Show level'));
    await waitFor(() => expect(tile()).toContain('&y=-59'));
    const biomes = screen.getByRole('button', { name: 'Biomes' });
    expect(biomes).toHaveAttribute('aria-pressed', 'false');
    await fireEvent.click(biomes);
    expect(biomes).toHaveAttribute('aria-pressed', 'true');
    await waitFor(() => expect(tile()).toContain('biomes=1'));
    expect(tile()).not.toContain('&y=');
    expect(screen.getByLabelText('Height (Y)')).toBeDisabled();
    await fireEvent.click(biomes);
    await waitFor(() => expect(tile()).toContain('&y=-59'));
    expect(tile()).not.toContain('biomes=1');
  });
  it('draws a chosen height and remembers it on a new mark', async () => {
    api.mockImplementation(oneRegion);
    const { container } = render(WorldMap, { inst: { id: 's1' } });
    await screen.findByText(/World “world”|Drawing area/);
    const tile = () => container.querySelector('image').getAttribute('href');
    expect(tile()).not.toContain('&y=');
    await fireEvent.input(screen.getByLabelText('Height (Y)'), { target: { value: '-59' } });
    await fireEvent.click(screen.getByText('Show level'));
    await waitFor(() => expect(tile()).toContain('&y=-59'));
    await clickMap(container, 1, 2);
    await fireEvent.click(screen.getByText('Add mark here'));
    expect(screen.getByLabelText('Y (optional)').value).toBe('-59');
    await fireEvent.click(screen.getByText('Surface'));
    await waitFor(() => expect(tile()).not.toContain('&y='));
  });
});
