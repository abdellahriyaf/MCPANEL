import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';

vi.mock('../api.js', async (orig) => ({ ...(await orig()), api: vi.fn() }));
import { api } from '../api.js';
import Schedules from './Schedules.svelte';

beforeEach(() => { api.mockReset(); });

describe('Schedules', () => {
  it('adds a job and confirms a risky command', async () => {
    api.mockImplementation(async (m, p, b) => {
      if (b && !b.confirm) throw Object.assign(new Error('c'), { code: 'confirmation_required' });
      return { now: 'Tue 10:00 UTC', jobs: b ? b.jobs : [] };
    });
    render(Schedules, { inst: { id: 's1' }, canEdit: true });
    await fireEvent.click(await screen.findByRole('button', { name: 'Add job' }));
    await fireEvent.click(screen.getByLabelText('Sun'));
    await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await fireEvent.click(await screen.findByRole('button', { name: 'Save anyway' }));
    expect(await screen.findByText('Saved.')).toBeInTheDocument();
    const body = api.mock.calls.at(-1)[2];
    expect(body.confirm).toBe(true);
    expect(body.jobs[0].days).toEqual([1, 2, 3, 4, 5, 6]);
  });
  it('gives viewers no buttons', async () => {
    api.mockResolvedValue({ now: 'x', jobs: [] });
    render(Schedules, { inst: { id: 's1' } });
    expect(await screen.findByText('No scheduled jobs.')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Save' })).toBeNull();
  });
});
