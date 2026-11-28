import { PALETTE } from './iscreation/palette';

const BRAND_BY_STOCK: Record<string, string> = {
  '#008771': PALETTE.paper,
  '#1677ff': PALETTE.paper,
  '#1890ff': PALETTE.paper,
  '#2f54eb': PALETTE.paper,
  '#597ef7': PALETTE.paper,
  '#7c4dff': PALETTE.paper,
  '#13c2c2': PALETTE.fog,
  '#36cfc9': PALETTE.fog,
  '#722ed1': PALETTE.fog,
  '#888': PALETTE.fog,
  '#bcbcbc': PALETTE.fog,
  'rgb(72, 84, 105)': PALETTE.lineStrong,
  '#999': PALETTE.fog,
  '#52c41a': PALETTE.green,
  '#389e0a': PALETTE.green,
  '#73d13d': PALETTE.green,
  '#a0d911': PALETTE.green,
  '#faad14': PALETTE.amber,
  '#fa8c16': PALETTE.amber,
  '#ffa940': PALETTE.amber,
  '#ff4d4f': PALETTE.red,
  '#f5222d': PALETTE.red,
  '#fa541c': PALETTE.red,
  '#e04141': PALETTE.red,
  '#eb2f96': PALETTE.red,
};

export function isBrandedDocument(): boolean {
  return (
    typeof document !== 'undefined' && document.documentElement.dataset.uiTheme === 'iscreation'
  );
}

export function themedColor(color: string): string {
  if (!isBrandedDocument()) return color;
  return BRAND_BY_STOCK[color.toLowerCase()] ?? color;
}
