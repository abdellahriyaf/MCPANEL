import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';

vi.mock('../api.js', async (orig) => ({ ...(await orig()), api: vi.fn() }));
import { api } from '../api.js';
import Power from './Power.svelte';

beforeEach(() => { api.mockReset(); });

describe('Power', () => {
  it('kills the server only after confirmation', async () => {
    api.mockRejectedValueOnce(Object.assign(new Error('confirmation required'), { code: 'confirmation_required' })).mockResolvedValue({ ok: true });
    const refresh = vi.fn();
    render(Power, { inst: { id: 's1', state: 'active' }, refresh, canOperate: true });
    await fireEvent.click(screen.getByLabelText('Kill'));
    expect(await screen.findByText('Kill this server now?')).toBeInTheDocument();
    expect(api).toHaveBeenCalledWith('POST', '/api/instances/s1/power', { action: 'kill', confirm: false });
    refresh.mockClear();
    await fireEvent.click(screen.getByRole('button', { name: 'Kill server' }));
    await vi.waitFor(() => expect(refresh).toHaveBeenCalled());
    expect(api).toHaveBeenLastCalledWith('POST', '/api/instances/s1/power', { action: 'kill', confirm: true });
  });

  it('hides kill actions from viewers', async () => {
    render(Power, { inst: { id: 's1', state: 'active' }, refresh: vi.fn(), canOperate: false });
    expect(screen.getByLabelText('Kill')).toBeDisabled();
  });
});
