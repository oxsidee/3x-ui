import { afterEach, describe, expect, it } from 'vitest';

import { CurTotal } from '@/models/status';
import { ColorUtils } from '@/utils';

afterEach(() => document.documentElement.removeAttribute('data-ui-theme'));

describe('status colors under the panel theme', () => {
  it('keeps the stock colors by default', () => {
    expect(new CurTotal(10, 100).color).toBe('#1677ff');
    expect(ColorUtils.clientUsageColor({ up: 1, down: 0, total: 0 }, 0)).toBe('#722ed1');
  });

  it('draws usage in the brand palette', () => {
    document.documentElement.dataset.uiTheme = 'iscreation';
    expect(new CurTotal(10, 100).color).toBe('#F4F4F2');
    expect(new CurTotal(95, 100).color).toBe('#FF3B3B');
    expect(ColorUtils.clientUsageColor({ up: 1, down: 0, total: 0 }, 0)).toBe('#9C9C98');
  });
});
