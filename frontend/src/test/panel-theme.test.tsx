import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { act, renderHook, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';

import { ThemeProvider, useTheme } from '@/hooks/useTheme';
import AppSidebar from '@/layouts/AppSidebar';
import PageHeading from '@/themes/iscreation/PageHeading';
import { renderWithProviders } from './test-utils';

beforeEach(() => {
  window.X_UI_THEME = 'iscreation';
});

afterEach(() => {
  delete window.X_UI_THEME;
  localStorage.clear();
  document.documentElement.removeAttribute('data-ui-theme');
});

describe('IScreation panel theme', () => {
  it('forces the brand palette and gives the stored light mode back when switched off', () => {
    localStorage.setItem('theme-mode', 'light');
    const { result } = renderHook(() => useTheme(), { wrapper: ThemeProvider });
    expect(document.documentElement.dataset.uiTheme).toBe('iscreation');
    expect(result.current.isDark).toBe(true);
    expect(result.current.antdThemeConfig.token?.colorPrimary).toBe('#FF3B3B');
    expect(result.current.antdThemeConfig.components?.Button?.primaryColor).toBe('#0A0A0A');
    expect(localStorage.getItem('dark-mode')).toBe('false');

    act(() => result.current.setUiTheme('default'));
    expect(document.documentElement.dataset.uiTheme).toBeUndefined();
    expect(result.current.isDark).toBe(false);
    expect(document.head.querySelector('link[rel="icon"]')).toBeNull();
  });

  it('puts the brand lockup in the sidebar and drops the light and dark switch', () => {
    localStorage.setItem('sidebar-pinned', 'true');
    renderWithProviders(
      <MemoryRouter>
        <AppSidebar />
      </MemoryRouter>,
    );
    expect(screen.getAllByRole('img', { name: 'IScreation' }).length).toBeGreaterThan(0);
    expect(document.querySelector('.sidebar-theme-cycle')).toBeNull();
    expect(screen.queryByText('3X-UI')).toBeNull();
  });

  it('numbers the page heading by its place in the menu', () => {
    renderWithProviders(
      <MemoryRouter initialEntries={['/clients']}>
        <PageHeading />
      </MemoryRouter>,
    );
    expect(document.querySelector('.brand-heading-number')?.textContent).toBe('(03)');
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Clients.');
  });
});
