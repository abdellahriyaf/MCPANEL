import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';

vi.mock('../api.js', async (orig) => ({ ...(await orig()), api: vi.fn() }));
import { api } from '../api.js';
import Servers from './Servers.svelte';

const instances = [
  { id: 'main', name: 'Main', mcVersion: '1.21.1', managed: false },
  { id: 'fun', name: 'Fun', mcVersion: '1.21.1', managed: true, logFile: 'logs/latest.log' },
];
beforeEach(() => { api.mockReset(); });

describe('Servers', () => {
  it('only lets panel-created servers be changed', () => {
    render(Servers, { instances, refresh: vi.fn(), canConfig: true, createEnabled: true });
    expect(screen.getAllByRole('button', { name: 'Remove' }).length).toBe(1);
    expect(screen.getAllByRole('button', { name: 'Settings' }).length).toBe(1);
  });
  it('validates the form before enabling Add', async () => {
    render(Servers, { instances, refresh: vi.fn(), canConfig: true, createEnabled: true });
    const add = screen.getByRole('button', { name: 'Add server' });
    expect(add).toBeDisabled();
    await fireEvent.input(screen.getByLabelText(/Short id/), { target: { value: 'Bad Id!' } });
    expect(screen.getByText('Use a-z, 0-9 and dashes only.')).toBeInTheDocument();
    await fireEvent.input(screen.getByLabelText(/Short id/), { target: { value: 'creative' } });
    await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'Creative' } });
    await fireEvent.input(screen.getByLabelText(/Minecraft version override/), { target: { value: '1.21.1' } });
    expect(add).toBeEnabled();
  });
  it('creates a server and refreshes', async () => {
    api.mockResolvedValue({ id: 'creative' });
    const refresh = vi.fn();
    render(Servers, { instances, refresh, canConfig: true, createEnabled: true });
    await fireEvent.input(screen.getByLabelText(/Short id/), { target: { value: 'creative' } });
    await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'Creative' } });
    await fireEvent.input(screen.getByLabelText(/Minecraft version override/), { target: { value: '1.21.1' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Add server' }));
    await waitFor(() => expect(refresh).toHaveBeenCalled());
    expect(api).toHaveBeenCalledWith('POST', '/api/instances', { id: 'creative', name: 'Creative', mcVersion: '1.21.1' });
  });
  it('lets a server be created without a version so it is auto-detected', async () => {
    api.mockResolvedValue({ id: 'auto' });
    const refresh = vi.fn();
    render(Servers, { instances, refresh, canConfig: true, createEnabled: true });
    await fireEvent.input(screen.getByLabelText(/Short id/), { target: { value: 'auto' } });
    await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'Auto' } });
    const add = screen.getByRole('button', { name: 'Add server' });
    expect(add).toBeEnabled();
    await fireEvent.click(add);
    await waitFor(() => expect(refresh).toHaveBeenCalled());
    expect(api).toHaveBeenCalledWith('POST', '/api/instances', { id: 'auto', name: 'Auto', mcVersion: '' });
  });
  it('explains when creating is off and when the user is a viewer', () => {
    render(Servers, { instances, refresh: vi.fn(), canConfig: false, createEnabled: false });
    expect(screen.getByText(/turns it on by setting/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Remove' })).toBeDisabled();
  });
  it('confirms before removing and says files are kept', async () => {
    api.mockImplementation(async (m, p, b) => (b && b.confirm ? { note: 'Removed from the panel. The server files were kept.' } : Promise.reject(Object.assign(new Error('c'), { code: 'confirmation_required' }))));
    render(Servers, { instances, refresh: vi.fn(), canConfig: true, createEnabled: true });
    await fireEvent.click(screen.getByRole('button', { name: 'Remove' }));
    expect(await screen.findByText(/files, worlds and backups stay on disk/)).toBeInTheDocument();
    await fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Remove' }));
    expect(await screen.findByText(/were kept/)).toBeInTheDocument();
  });
});
