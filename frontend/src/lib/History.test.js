import { describe, it, expect, vi } from 'vitest';
import { render, screen } from '@testing-library/svelte';

vi.mock('../api.js', async (orig) => ({ ...(await orig()), api: vi.fn() }));
import { api } from '../api.js';
import History from './History.svelte';

describe('History', () => {
  it('does not show an old TPS as the current one', async () => {
    api.mockResolvedValue({ samples: [{ mem: 1, disks: {}, tps: { s1: 19 } }, { mem: 1, disks: {}, tps: {} }] });
    render(History, { inst: { id: 's1' } });
    expect(await screen.findByText('TPS (20 is normal): —')).toBeInTheDocument();
  });
});
