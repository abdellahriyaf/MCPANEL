import { describe, it, expect, vi, beforeEach } from 'vitest';
import { api, setCsrf, setUnauthorized, ApiError, stateLabel, formatMem } from './api.js';

const resp = (status, body) => Promise.resolve({ ok: status < 400, status, json: () => Promise.resolve(body) });
beforeEach(() => { vi.restoreAllMocks(); setCsrf('tok'); });

describe('api', () => {
  it('sends CSRF only on mutating requests', async () => {
    const f = vi.fn(() => resp(200, {})); vi.stubGlobal('fetch', f);
    await api('GET', '/api/me'); await api('POST', '/api/x', { a: 1 });
    expect(f.mock.calls[0][1].headers['X-CSRF-Token']).toBeUndefined();
    expect(f.mock.calls[1][1].headers['X-CSRF-Token']).toBe('tok');
  });
  it('turns errors into ApiError with code', async () => {
    vi.stubGlobal('fetch', vi.fn(() => resp(409, { error: 'confirmation required', code: 'confirmation_required', risk: 'high' })));
    await expect(api('POST', '/api/p', {})).rejects.toMatchObject({ status: 409, code: 'confirmation_required', risk: 'high' });
  });
  it('reports network failure', async () => {
    vi.stubGlobal('fetch', vi.fn(() => Promise.reject(new Error('x'))));
    await expect(api('GET', '/api/me')).rejects.toBeInstanceOf(ApiError);
  });
  it('calls the session hook on 401 except for a failed login', async () => {
    const expired = vi.fn(); setUnauthorized(expired);
    vi.stubGlobal('fetch', vi.fn(() => resp(401, { error: 'sign in required' })));
    await expect(api('GET', '/api/instances')).rejects.toMatchObject({ status: 401 });
    expect(expired).toHaveBeenCalledTimes(1);
    await expect(api('POST', '/api/login', { username: 'a', password: 'b' })).rejects.toMatchObject({ status: 401 });
    expect(expired).toHaveBeenCalledTimes(1);
    setUnauthorized(null);
  });
  it('formats labels', () => {
    expect(stateLabel('active')).toBe('Running'); expect(stateLabel('zzz')).toBe('Unknown');
    expect(formatMem(2097152)).toBe('2.0 GB'); expect(formatMem(0)).toBe('—');
  });
});

import { formatSize, backupDate } from './api.js';
describe('backup helpers', () => {
  it('formats sizes', () => { expect(formatSize(512)).toBe('1 KB'); expect(formatSize(5 * 1048576)).toBe('5.0 MB'); });
  it('parses backup names', () => { expect(backupDate('20240102-030405.tar.gz')).not.toBe('20240102-030405.tar.gz'); expect(backupDate('junk')).toBe('junk'); });
});

import { pct, formatUptime, validId, validVersion } from './api.js';
describe('helpers (added)', () => {
  it('pct is clamped', () => { expect(pct(5, 10)).toBe(50); expect(pct(1, 0)).toBe(0); expect(pct(20, 10)).toBe(100); });
  it('formats uptime', () => { expect(formatUptime(90000)).toBe('1d 1h'); expect(formatUptime(300)).toBe('5m'); });
  it('validates ids and versions', () => { expect(validId('creative-2')).toBe(true); expect(validId('../x')).toBe(false); expect(validVersion('1.21.1')).toBe(true); expect(validVersion('latest')).toBe(false); });
});
