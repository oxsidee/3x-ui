export const UI_THEMES = ['default', 'iscreation'] as const;

export type UiTheme = (typeof UI_THEMES)[number];

export function normalizeUiTheme(value: unknown): UiTheme {
  return UI_THEMES.find((theme) => theme === value) ?? 'default';
}
