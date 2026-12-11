export type Theme = 'dark' | 'light';
export const THEME_KEY = 'codementor.theme.v1';
export function parseTheme(value: unknown): Theme {
  return value === 'light' ? 'light' : 'dark';
}
export const EDITOR_DEFAULTS = Object.freeze({
  fontFamily: 'JetBrains Mono, monospace', fontSize: 16, tabSize: 2,
  lineNumbers: 'on' as const, minimap: Object.freeze({ enabled: true }),
  wordWrap: 'on' as const, autoClosingBrackets: 'always' as const,
  automaticLayout: true,
});
