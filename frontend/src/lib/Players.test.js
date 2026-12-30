import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, waitFor } from '@testing-library/svelte';
vi.mock('../api.js', async (orig) => ({ ...(await orig()), api: vi.fn() }));
import { api } from '../api.js';
import Players from './Players.svelte';
beforeEach(() => api.mockReset());
describe('Players', () => {
  it('shows online players first and marks offline ones', async () => {
    api.mockResolvedValue({ reachable: true, online: { online: 1, max: 20, sample: ['Bob'] }, bridgeFresh: false, livePlayers: [],
      whitelist: [{ name: 'Amy' }], ops: [{ name: 'Bob' }], known: [{ name: 'Amy', uuid: 'a' }, { name: 'Bob', uuid: 'b' }] });
    render(Players, { inst: { id: 's1', state: 'active' }, canView: true });
    await waitFor(() => expect(screen.getAllByText('Online').length).toBe(1));
    expect(screen.getByText('Offline')).toBeInTheDocument();
    expect(screen.getByText('Operator')).toBeInTheDocument();
  });
});
