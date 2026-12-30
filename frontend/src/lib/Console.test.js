import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';

vi.mock('../api.js', async (orig) => ({ ...(await orig()), api: vi.fn() }));
import { api } from '../api.js';
import LiveLog from './LiveLog.svelte';
beforeEach(() => { api.mockReset(); });

describe('Console', () => {
  it('viewers cannot send', () => {
    render(LiveLog, { inst: { id: 's1', state: 'active' }, canSend: false });
    expect(screen.getByLabelText('Command')).toBeDisabled();
  });
  it('sends an allowed command and shows the result', async () => {
    api.mockResolvedValue({ ok: true });
    render(LiveLog, { inst: { id: 's1', state: 'active' }, canSend: true });
    await fireEvent.input(screen.getByLabelText('Command'), { target: { value: 'say hello' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
    await waitFor(() => expect(api).toHaveBeenCalledWith('POST', '/api/instances/s1/console', { command: 'say hello', confirm: false }));
    expect(await screen.findByText(/Sent\./)).toBeInTheDocument();
  });
});
