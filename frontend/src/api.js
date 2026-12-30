let csrf = '';
let onUnauthorized = null;
export const setCsrf = (t) => (csrf = t);
export const csrfToken = () => csrf;
export const setUnauthorized = (fn) => { onUnauthorized = fn; };
// For the few requests that do not go through api(): an expired login returns to Login.
export const checkAuth = (res) => { if (res.status === 401 && onUnauthorized) onUnauthorized(); };
export class ApiError extends Error {
  constructor(status, message, code, risk, data) { super(message); this.status = status; this.code = code; this.risk = risk; this.data = data; }
}
async function call(opts, path) {
  let res;
  try { res = await fetch(path, opts); } catch { throw new ApiError(0, 'Cannot reach the panel. Check your connection.'); }
  let data = null;
  try { data = await res.json(); } catch { /* empty body */ }
  if (res.status === 401 && path !== '/api/login' && onUnauthorized) onUnauthorized();
  if (!res.ok) throw new ApiError(res.status, (data && data.error) || `Request failed (${res.status})`, data && data.code, data && data.risk, data);
  return data;
}
export async function api(method, path, body) {
  const opts = { method, credentials: 'same-origin', headers: {} };
  if (body !== undefined) { opts.headers['Content-Type'] = 'application/json'; opts.body = JSON.stringify(body); }
  if (method !== 'GET') opts.headers['X-CSRF-Token'] = csrf;
  return call(opts, path);
}
// Uploads one file as multipart/form-data (POST); the browser sets the boundary.
export async function apiUpload(path, file, field = 'file') {
  const form = new FormData();
  form.append(field, file);
  return call({ method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': csrf }, body: form }, path);
}
export const stateLabel = (s) => ({ active: 'Running', inactive: 'Stopped', failed: 'Crashed', activating: 'Starting', deactivating: 'Stopping' }[s] || 'Unknown');
export const formatMem = (kb) => (kb ? (kb >= 1048576 ? (kb / 1048576).toFixed(1) + ' GB' : Math.round(kb / 1024) + ' MB') : '—');
export const formatSize = (b) => (b >= 1073741824 ? (b / 1073741824).toFixed(1) + ' GB' : b >= 1048576 ? (b / 1048576).toFixed(1) + ' MB' : Math.max(1, Math.round(b / 1024)) + ' KB');
export const backupDate = (name) => {
  const m = /^(\d{4})(\d{2})(\d{2})-(\d{2})(\d{2})(\d{2})/.exec(name);
  return m ? new Date(Date.UTC(+m[1], +m[2] - 1, +m[3], +m[4], +m[5], +m[6])).toLocaleString() : name;
};
export const pct = (a, b) => (b > 0 ? Math.max(0, Math.min(100, Math.round((a / b) * 100))) : 0);
export const formatUptime = (s) => { const d = Math.floor(s / 86400), h = Math.floor((s % 86400) / 3600), m = Math.floor((s % 3600) / 60); return d ? `${d}d ${h}h` : h ? `${h}h ${m}m` : `${m}m`; };
export const validId = (s) => /^[a-z0-9][a-z0-9-]{0,31}$/.test(s);
export const validVersion = (s) => /^[0-9]+(\.[0-9]+){1,2}$/.test(s);
