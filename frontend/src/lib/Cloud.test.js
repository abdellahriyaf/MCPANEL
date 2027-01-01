import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, within } from '@testing-library/svelte';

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

  it('switches uploads off per service', async () => {
    api.mockImplementation(async (m, p, b) => (b ? { ok: true } : { ...cloud, off: ['mega'] }));
    render(Cloud, { inst: { id: 's1', state: 'inactive' } });
    expect(await screen.findByRole('checkbox', { name: 'Upload to MEGA' })).not.toBeChecked();
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Upload to Google Drive' }));
    await vi.waitFor(() => expect(api).toHaveBeenCalledWith('POST', '/api/cloud/enabled', { provider: 'google', enabled: false }));
  });

  it('shows on or off, last success and latest try for each connected service', async () => {
    const okAt = '2026-12-31T09:00:00Z';
    const services = {
      google: { lastSuccess: '2026-12-30T09:00:00Z', lastTry: okAt, result: 'ok' },
      mega: { lastSuccess: '2026-12-29T08:00:00Z', lastTry: okAt, result: 'failed' }
    };
    api.mockResolvedValue({ ...cloud, off: ['mega'], services });
    render(Cloud, { inst: { id: 's1', state: 'inactive' } });
    const mega = (await screen.findByRole('checkbox', { name: 'Upload to MEGA' })).closest('tr');
    expect(within(mega).getByText('Off')).toBeInTheDocument();
    expect(within(mega).getByText(new Date(services.mega.lastSuccess).toLocaleString())).toBeInTheDocument();
    expect(within(mega).getByText('Failed')).toHaveClass('bad');
    expect(within(mega).getByText(new Date(okAt).toLocaleString())).toBeInTheDocument();
    const google = screen.getByRole('checkbox', { name: 'Upload to Google Drive' }).closest('tr');
    expect(within(google).getByText('On')).toBeInTheDocument();
    expect(within(google).getByText(new Date(services.google.lastSuccess).toLocaleString())).toBeInTheDocument();
    expect(within(google).getByText('Done')).toHaveClass('accent');
    expect(within(google).queryByText('Failed')).not.toBeInTheDocument();
  });

  it('shows Never for a service without history and Skipped for a switched-off try', async () => {
    const skippedAt = '2026-12-31T10:00:00Z';
    const services = { mega: { lastSuccess: '', lastTry: skippedAt, result: 'skipped' } };
    api.mockResolvedValue({ ...cloud, connected: ['mega', 'dropbox'], off: ['mega'], services });
    render(Cloud, { inst: { id: 's1', state: 'inactive' } });
    const mega = (await screen.findByRole('checkbox', { name: 'Upload to MEGA' })).closest('tr');
    expect(within(mega).getByText('Never')).toBeInTheDocument();
    expect(within(mega).getByText('Skipped')).toHaveClass('warn');
    expect(within(mega).getByText(new Date(skippedAt).toLocaleString())).toBeInTheDocument();
    const dropbox = screen.getByRole('checkbox', { name: 'Upload to Dropbox' }).closest('tr');
    expect(within(dropbox).getAllByText('Never')).toHaveLength(2);
  });

  it('blocks upload when everything is off', async () => {
    api.mockResolvedValue({ ...cloud, off: ['google', 'mega'] });
    render(Cloud, { inst: { id: 's1', state: 'inactive' } });
    expect(await screen.findByText(/All services are switched off/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Upload now' })).toBeDisabled();
  });
});
