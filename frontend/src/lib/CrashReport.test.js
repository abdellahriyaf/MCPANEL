import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen } from '@testing-library/svelte';

vi.mock('../api.js', async (orig) => ({ ...(await orig()), api: vi.fn() }));
import { api } from '../api.js';
import CrashReport from './CrashReport.svelte';

beforeEach(() => { api.mockReset(); });

describe('CrashReport', () => {
  it('shows hints from the crash analyzer', async () => {
    api.mockResolvedValue({
      state: 'failed', latestCrash: 'crash-2026-12-24_10.00.00-server.txt',
      findings: [{ title: 'Not enough memory', detail: 'java.lang.OutOfMemoryError: Java heap space', fix: 'Raise the memory.' }],
    });
    render(CrashReport, { inst: { id: 's1', state: 'failed' } });
    expect(await screen.findByText('Not enough memory')).toBeInTheDocument();
    expect(screen.getByText('java.lang.OutOfMemoryError: Java heap space')).toBeInTheDocument();
    expect(screen.getByText(/Raise the memory/)).toBeInTheDocument();
    expect(screen.getByText(/crash-2026-12-24_10.00.00-server.txt/)).toBeInTheDocument();
    expect(api).toHaveBeenCalledWith('GET', '/api/instances/s1/crash');
  });

  it('says when nothing suggests a crash', async () => {
    api.mockResolvedValue({ findings: [] });
    render(CrashReport, { inst: { id: 's1', state: 'inactive' } });
    expect(await screen.findByText(/No crash found/)).toBeInTheDocument();
  });
});
