import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';

vi.mock('../api.js', async (orig) => ({ ...(await orig()), api: vi.fn() }));
import { api } from '../api.js';
import Cloud from './Cloud.svelte';

const cloud = {
  connected: ['google', 'mega'],
  installed: true,
  status: { running: false, restoring: false, result: 'ok', at: '2026-12-25T10:00:00Z', restoreResult: 'ok', restoreAt: '2026-12-25T11:00:00Z', restoreProvider: 'google', restoreSnapshot: 'abcd1234' }
};

beforeEach(() => { api.mockReset(); });

describe('Cloud', () => {
  it('confirms a restore from a cloud copy for a stopped server', async () => {
    api.mockImplementation(async (m, p, b) => (b ? { started: true } : cloud));
    render(Cloud, { inst: { id: 's1', state: 'inactive' } });
    await fireEvent.click(await screen.findByRole('button', { name: 'Restore from MEGA' }));
    expect(await screen.findByText('Restore from MEGA?')).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: 'Restore from cloud' }));
    await vi.waitFor(() => expect(api).toHaveBeenCalledWith('POST', '/api/instances/s1/backups/from-cloud', { provider: 'mega', confirm: true }));
  });

  it('disables restore while the server is running', async () => {
    api.mockResolvedValue(cloud);
    render(Cloud, { inst: { id: 's1', state: 'active' } });
    expect(await screen.findByRole('button', { name: 'Restore from Google Drive' })).toBeDisabled();
    expect(screen.getByText('The server is running. Stop it first to enable restore.')).toBeInTheDocument();
  });

  it('explains the login details for MEGA and Backblaze B2', async () => {
    api.mockResolvedValue({ connected: [], installed: true, status: { running: false, restoring: false } });
    render(Cloud, { inst: { id: 's1', state: 'inactive' } });
    await fireEvent.click(screen.getByRole('button', { name: 'MEGA' }));
    expect(screen.getByLabelText('Email')).toBeInTheDocument();
    expect(screen.getByLabelText('Password')).toHaveAttribute('type', 'password');
    expect(screen.getByText(/two-step verification/)).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: 'Backblaze B2' }));
    expect(screen.getByLabelText('Key ID')).toHaveAttribute('type', 'text');
    expect(screen.getByLabelText('Application key')).toHaveAttribute('type', 'password');
    expect(screen.getByText(/bucket named mcpanel-backup/)).toBeInTheDocument();
  });
});
