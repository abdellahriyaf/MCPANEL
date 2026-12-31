// Sidebar sections, role rules and URL helpers for the single-page panel.
// <view> is used for pages that work without a server, /s/<server-id>/<view>
// for a server page, so reload, bookmarks and Back/Forward work.

// Pages whose data and actions are owner-only (their API routes need the
// config or audit permission). Staff and viewers never see them in the menu,
// tabs or search. Settings (config) stays open read-only for them.
const OWNER_ONLY = new Set(['accounts', 'audit', 'alerts', 'mcp', 'migration', 'trash']);
// These need the operate role, which viewers do not have.
const VIEWER_HIDDEN = new Set(['console', 'chat']);
export const GLOBAL_VIEWS = new Set(['servers', 'accounts', 'audit', 'alerts', 'me', 'mcp', 'migration', 'trash']);

// Each section is one sidebar entry. A section with more than one view shows
// the views as tabs on the page. Order here is the order in the sidebar.
export const SECTIONS = [
  { key: 'overview', label: 'Overview', icon: 'M3 3h7v9H3zM14 3h7v5h-7zM14 12h7v9h-7zM3 16h7v5H3z', views: ['overview'] },
  { key: 'servers', label: 'Servers', icon: 'M2 3h20v7H2zM2 14h20v7H2zM6 6.5h.01M6 17.5h.01', views: ['servers'] },
  { key: 'console', label: 'Console & Logs', icon: 'M4 17l6-5-6-5M12 19h8', views: ['console', 'chat'], tabs: [['console', 'Console & Logs'], ['chat', 'In-Game Chat']] },
  { key: 'players', label: 'Players', icon: 'M9 11a4 4 0 100-8 4 4 0 000 8zM2 21c0-4 3-6 7-6s7 2 7 6M17 4a4 4 0 010 7M22 21c0-3-1-5-4-6', views: ['players', 'inventory'], tabs: [['players', 'Players'], ['inventory', 'Inventory Inspector']] },
  { key: 'world', label: 'World', icon: 'M3 6l6-3 6 3 6-3v15l-6 3-6-3-6 3zM9 3v15M15 6v15', views: ['map', 'worlds', 'mods'], tabs: [['map', 'World Map'], ['worlds', 'Worlds'], ['mods', 'Mods & Plugins']] },
  { key: 'backups', label: 'Backups & Files', icon: 'M4 6c0-4 16-4 16 0s-16 4-16 0v12c0 4 16 4 16 0V6M4 12c0 4 16 4 16 0', views: ['backups', 'files', 'schedules', 'trash'], tabs: [['backups', 'Backups'], ['files', 'Files'], ['schedules', 'Schedules'], ['trash', 'Trash']] },
  { key: 'system', label: 'System', icon: 'M12 15a3 3 0 100-6 3 3 0 000 6zM12 2v3M12 19v3M2 12h3M19 12h3M5 5l2 2M17 17l2 2M5 19l2-2M17 7l2-2', views: ['config', 'alerts', 'maintenance', 'me'], tabs: [['config', 'Settings'], ['alerts', 'Alerts'], ['maintenance', 'Maintenance'], ['me', 'My account']] },
  { key: 'admin', label: 'Administration', icon: 'M12 12a4 4 0 100-8 4 4 0 000 8zM4 21c0-4 4-6 8-6s8 2 8 6', ownerOnly: true, views: ['accounts', 'audit', 'mcp', 'migration'], tabs: [['accounts', 'Accounts'], ['audit', 'Audit & History'], ['mcp', 'Approvals'], ['migration', 'Crafty migration']] },
];

// allowedViews returns the page keys this role may open.
export function allowedViews(role) {
  const out = new Set();
  if (!role) return out;
  for (const s of SECTIONS) {
    if (s.ownerOnly && role !== 'owner') continue;
    for (const v of s.views) {
      if (OWNER_ONLY.has(v) && role !== 'owner') continue;
      if (VIEWER_HIDDEN.has(v) && role === 'viewer') continue;
      out.add(v);
    }
  }
  return out;
}

// sectionsFor returns the sidebar sections this role sees, with views and tabs
// already filtered to what the role may open.
export function sectionsFor(role) {
  const allowed = allowedViews(role);
  const out = [];
  for (const s of SECTIONS) {
    const views = s.views.filter((v) => allowed.has(v));
    if (!views.length) continue;
    const tabs = (s.tabs || []).filter(([v]) => allowed.has(v));
    out.push({ ...s, views, tabs });
  }
  return out;
}

// pageEntries lists all allowed pages as [view, label] for the search palette.
export function pageEntries(role) {
  const out = [];
  for (const s of sectionsFor(role)) {
    if (s.tabs.length > 1) out.push(...s.tabs);
    else out.push([s.views[0], s.label]);
  }
  return out;
}

// routeFor builds the address of a page. Panel-wide pages have no server in
// the address; server pages include the server id.
export function routeFor(view, serverId) {
  if (!view) return '/';
  if (GLOBAL_VIEWS.has(view) || !serverId) return '/' + view;
  return `/s/${encodeURIComponent(serverId)}/${view}`;
}

// parseRoute reads /<view> or /s/<server-id>/<view>. Anything else returns
// empty fields so the caller can fall back to the default page.
export function parseRoute(pathname) {
  const parts = String(pathname || '/').split('/').filter(Boolean);
  let server = '', view = '';
  if (parts.length === 3 && parts[0] === 's') { server = parts[1]; view = parts[2]; }
  else if (parts.length === 1) view = parts[0];
  const decode = (s) => { try { return decodeURIComponent(s); } catch { return ''; } };
  return { server: decode(server), view: decode(view) };
}
