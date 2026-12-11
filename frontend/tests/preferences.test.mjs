import test from 'node:test';
import assert from 'node:assert/strict';
import { parseTheme, EDITOR_DEFAULTS, THEME_KEY } from '../src/lib/preferences.ts';
test('dark default and supported persisted theme', () => {
  for (const value of [undefined, null, '', 'system', 'DARK', false, {}]) assert.equal(parseTheme(value), 'dark');
  assert.equal(parseTheme('dark'), 'dark'); assert.equal(parseTheme('light'), 'light');
  assert.equal(THEME_KEY, 'codementor.theme.v1');
});
test('approved editor defaults are immutable', () => {
  assert.equal(EDITOR_DEFAULTS.fontSize, 16); assert.equal(EDITOR_DEFAULTS.tabSize, 2);
  assert.equal(EDITOR_DEFAULTS.lineNumbers, 'on'); assert.equal(EDITOR_DEFAULTS.minimap.enabled, true);
  assert.equal(EDITOR_DEFAULTS.wordWrap, 'on'); assert.equal(EDITOR_DEFAULTS.autoClosingBrackets, 'always');
  assert.ok(Object.isFrozen(EDITOR_DEFAULTS)); assert.ok(Object.isFrozen(EDITOR_DEFAULTS.minimap));
});
