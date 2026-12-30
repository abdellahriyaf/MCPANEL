// Small colouring for config files. Output is HTML; all file text is escaped first.
const esc = (s) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
const types = { json: 'JSON', json5: 'JSON5', mcmeta: 'JSON', toml: 'TOML', yml: 'YAML', yaml: 'YAML', properties: 'Properties', cfg: 'Config', conf: 'Config', ini: 'INI', sh: 'Shell script', mcfunction: 'Minecraft function', js: 'JavaScript', zs: 'CraftTweaker', sk: 'Skript', log: 'Log', md: 'Markdown', txt: 'Text' };
export const fileType = (name) => types[name.split('.').pop().toLowerCase()] || 'Text';
const plain = new Set(['Text', 'Log', 'Markdown']);
const slashComments = new Set(['JSON', 'JSON5', 'JavaScript', 'CraftTweaker']);
export function highlight(text, type) {
  if (plain.has(type)) return esc(text);
  const comment = slashComments.has(type) ? '\\/\\/.*' : '^[ \\t]*[#;!].*';
  const re = new RegExp(`(${comment})|("(?:\\\\.|[^"\\\\\\n])*")([ \\t]*:)?|(^[ \\t]*[\\w.\\- ]+?)(?=[ \\t]*[=:])|\\b(true|false|null|-?\\d+(?:\\.\\d+)?)\\b`, 'gm');
  let out = '', last = 0;
  for (const m of text.matchAll(re)) {
    const [all, note, str, colon, key, word] = m;
    const cls = note ? 'c' : str ? (colon ? 'k' : 's') : key ? 'k' : word ? 'v' : '';
    out += esc(text.slice(last, m.index)) + `<span class="hl-${cls}">${esc(str || all)}</span>` + (str && colon ? colon : '');
    last = m.index + all.length;
  }
  return out + esc(text.slice(last));
}
// Returns what is wrong with a file before it is saved, or '' when nothing was found.
export function problem(text, type) {
  if (type !== 'JSON') return '';
  try { JSON.parse(text); return ''; } catch (e) { return e.message; }
}
