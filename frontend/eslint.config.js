import js from '@eslint/js';
import svelte from 'eslint-plugin-svelte';
import globals from 'globals';

export default [
  js.configs.recommended,
  ...svelte.configs['flat/recommended'],
  { languageOptions: { globals: { ...globals.browser, ...globals.node } } },
  { rules: { 'svelte/no-at-html-tags': 'error', 'no-eval': 'error', 'no-implied-eval': 'error', 'no-new-func': 'error', 'no-unused-vars': ['error', { argsIgnorePattern: '^_' }] } },
  { ignores: ['node_modules/**', '../backend/**'] },
];
