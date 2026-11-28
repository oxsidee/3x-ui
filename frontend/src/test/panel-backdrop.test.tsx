import { afterEach, describe, expect, it } from 'vitest';
import { act, render, renderHook } from '@testing-library/react';

import { ThemeProvider, useTheme } from '@/hooks/useTheme';

afterEach(() => {
  delete window.X_UI_THEME;
  document.documentElement.removeAttribute('data-ui-theme');
});

describe('IScreation backdrop', () => {
  it('sits behind every page of the brand theme only', () => {
    render(
      <ThemeProvider>
        <main />
      </ThemeProvider>,
    );
    expect(document.querySelector('.brand-backdrop')).toBeNull();
  });

  it('appears once with the brand theme and leaves with it', () => {
    window.X_UI_THEME = 'iscreation';
    const { result } = renderHook(() => useTheme(), { wrapper: ThemeProvider });
    const backdrops = document.querySelectorAll('.brand-backdrop');
    expect(backdrops).toHaveLength(1);
    expect(backdrops[0].getAttribute('aria-hidden')).toBe('true');
    expect(backdrops[0].querySelectorAll('.brand-ring')).toHaveLength(4);
    act(() => result.current.setUiTheme('default'));
    expect(document.querySelector('.brand-backdrop')).toBeNull();
  });
});
