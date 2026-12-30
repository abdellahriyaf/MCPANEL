// Fails if any installed package (dev or runtime) has a licence outside the allow-list.
import { readdirSync, readFileSync, existsSync } from 'node:fs';
import { join } from 'node:path';

const ALLOWED = /^(MIT|MIT-0|ISC|BSD-2-Clause|BSD-3-Clause|0BSD|Apache-2\.0|MPL-2\.0|CC0-1\.0|BlueOak-1\.0\.0|Python-2\.0|CC-BY-4\.0|Unlicense|\(?[A-Za-z0-9.\-+]+( (OR|AND) [A-Za-z0-9.\-+]+)*\)?)$/;
const OK_IDS = new Set(['MIT', 'MIT-0', 'ISC', 'BSD-2-Clause', 'BSD-3-Clause', '0BSD', 'Apache-2.0', 'MPL-2.0', 'CC0-1.0', 'BlueOak-1.0.0', 'Python-2.0', 'CC-BY-4.0', 'Unlicense']);
const root = 'node_modules';
const bad = [];
let n = 0;
function check(dir) {
  const pj = join(dir, 'package.json');
  if (existsSync(pj)) {
    const p = JSON.parse(readFileSync(pj, 'utf8'));
    if (p.name && p.name !== 'mcpanel-frontend') {
      n++;
      let l = typeof p.license === 'string' ? p.license : (p.license && p.license.type) || (p.licenses && p.licenses.map((x) => x.type).join(' OR ')) || 'UNKNOWN';
      const ids = l.replace(/[()]/g, '').split(/ OR | AND |\//).map((x) => x.trim());
      // an OR expression is fine if at least one option is allowed; AND needs all of them
      const okay = / AND /.test(l) ? ids.every((i) => OK_IDS.has(i)) : ids.some((i) => OK_IDS.has(i));
      if (!okay || !ALLOWED.test(l)) bad.push(`${p.name}@${p.version}: ${l}`);
    }
  }
  const nm = join(dir, 'node_modules');
  for (const base of [dir === '.' ? root : null, existsSync(nm) && dir !== '.' ? nm : null]) {
    if (!base || !existsSync(base)) continue;
    for (const e of readdirSync(base, { withFileTypes: true })) {
      if (!e.isDirectory() || e.name.startsWith('.')) continue;
      if (e.name.startsWith('@')) for (const s of readdirSync(join(base, e.name))) check(join(base, e.name, s));
      else check(join(base, e.name));
    }
  }
}
check('.');
if (bad.length) { console.error('Licence check FAILED:\n' + [...new Set(bad)].join('\n')); process.exit(1); }
console.log(`Licence check passed (${n} packages).`);
