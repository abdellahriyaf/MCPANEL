import { describe, it, expect } from 'vitest';
import { SECTIONS, allowedViews, sectionsFor, pageEntries, routeFor, parseRoute } from './routes.js';

describe('role rules', () => {
  it('shows fewer sidebar entries than pages', () => {
    const pages = SECTIONS.flatMap((s) => s.views);
    expect(pages.length).toBeGreaterThan(sectionsFor('owner').length);
    expect(sectionsFor('owner').length).toBe(8);
  });

  it('hides owner-only pages from staff and viewers', () => {
    for (const v of ['accounts', 'audit', 'alerts', 'mcp', 'migration']) {
      expect(allowedViews('owner').has(v)).toBe(true);
      expect(allowedViews('staff').has(v)).toBe(false);
      expect(allowedViews('viewer').has(v)).toBe(false);
    }
    expect(allowedViews('staff').has('config')).toBe(true);
    expect(allowedViews('viewer').has('config')).toBe(true);
    expect(sectionsFor('staff').some((s) => s.key === 'admin')).toBe(false);
    expect(sectionsFor('viewer').some((s) => s.key === 'admin')).toBe(false);
    for (const s of sectionsFor('staff')) expect(s.tabs.map(([v]) => v).every((v) => allowedViews('staff').has(v))).toBe(true);
  });

  it('hides console and chat from viewers only', () => {
    expect(allowedViews('viewer').has('console')).toBe(false);
    expect(allowedViews('viewer').has('chat')).toBe(false);
    expect(allowedViews('staff').has('console')).toBe(true);
    expect(sectionsFor('viewer').some((s) => s.key === 'console')).toBe(false);
    expect(sectionsFor('staff').some((s) => s.key === 'console')).toBe(true);
  });

  it('lists only allowed pages for search', () => {
    const owner = pageEntries('owner').map(([v]) => v).sort();
    const staff = pageEntries('staff').map(([v]) => v).sort();
    expect(staff).not.toContain('accounts');
    expect(staff).not.toContain('migration');
    expect(staff).toContain('config');
    expect(staff).toContain('maintenance');
    expect(staff).toContain('me');
    expect(owner).toContain('accounts');
    expect(new Set(owner)).toEqual(new Set(SECTIONS.flatMap((s) => s.views)));
  });

  it('allows nobody before sign-in', () => {
    expect(allowedViews('').size).toBe(0);
    expect(sectionsFor('').length).toBe(0);
  });
});

describe('URL routing', () => {
  it('round-trips server pages', () => {
    expect(routeFor('backups', 's1')).toBe('/s/s1/backups');
    expect(parseRoute('/s/s1/backups')).toEqual({ server: 's1', view: 'backups' });
    expect(routeFor('overview', 'my-server')).toBe('/s/my-server/overview');
    expect(parseRoute(routeFor('inventory', 'my-server'))).toEqual({ server: 'my-server', view: 'inventory' });
  });

  it('keeps panel-wide pages server-free', () => {
    expect(routeFor('me', 's1')).toBe('/me');
    expect(routeFor('servers', 's1')).toBe('/servers');
    expect(parseRoute('/accounts')).toEqual({ server: '', view: 'accounts' });
  });

  it('falls back when there is no server or the path is unknown', () => {
    expect(routeFor('overview', '')).toBe('/overview');
    expect(parseRoute('/')).toEqual({ server: '', view: '' });
    expect(parseRoute('/s/s1')).toEqual({ server: '', view: '' });
    expect(parseRoute('/s/s1/overview/extra')).toEqual({ server: '', view: '' });
    expect(parseRoute('/s/%zz/overview')).toEqual({ server: '', view: 'overview' });
  });
});
