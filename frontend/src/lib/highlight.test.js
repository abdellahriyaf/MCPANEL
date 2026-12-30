import { test, expect } from 'vitest';
import { highlight, fileType, problem } from './highlight.js';
const textOf = (html) => { const d = document.createElement('div'); d.innerHTML = html; return d.textContent; };
test('colouring never changes or runs the file text', () => {
  const src = '# <img src=x onerror=a()>\nname: "a & <b>" \n  n = 12\n{"k": true} // x\n';
  for (const t of ['YAML', 'JSON', 'Properties', 'Text']) {
    const html = highlight(src, t);
    expect(textOf(html)).toBe(src);
    expect(html).not.toContain('<img');
  }
});
test('types and JSON check', () => {
  expect(fileType('a.TOML')).toBe('TOML');
  expect(problem('{"a":1}', 'JSON')).toBe('');
  expect(problem('{"a":}', 'JSON')).not.toBe('');
});
