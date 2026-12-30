import { render, screen, fireEvent, cleanup } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
vi.mock('../api.js', () => ({ api: vi.fn(async () => ({ ok: true })) }));
import { api } from '../api.js';
import SetVersion from './SetVersion.svelte';
afterEach(() => { cleanup(); api.mockClear(); });
const inst = { id: 's1', name: 'One', managed: true, mcVersion: '24w14a' };

test('owner sets a valid version', async () => {
  const refresh = vi.fn();
  render(SetVersion, { inst, owner: true, refresh });
  const button = screen.getByRole('button', { name: 'Set version' });
  await fireEvent.input(screen.getByLabelText('Minecraft version'), { target: { value: '24w14a' } });
  expect(button.disabled).toBe(true);
  await fireEvent.input(screen.getByLabelText('Minecraft version'), { target: { value: ' 1.21.1 ' } });
  await fireEvent.click(button);
  expect(api).toHaveBeenCalledWith('PATCH', '/api/instances/s1', { mcVersion: '1.21.1' });
  await vi.waitFor(() => expect(refresh).toHaveBeenCalled());
});

test('config-file server and non-owner get no input', () => {
  render(SetVersion, { inst: { ...inst, managed: false }, owner: true });
  expect(screen.getByText(/config file/)).toBeTruthy();
  expect(screen.queryByRole('button')).toBeNull();
  cleanup();
  render(SetVersion, { inst, owner: false });
  expect(screen.getByText(/Ask the owner/)).toBeTruthy();
  expect(screen.queryByRole('button')).toBeNull();
});
