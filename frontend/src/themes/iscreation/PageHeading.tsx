import { useLocation } from 'react-router';
import { useTranslation } from 'react-i18next';

import { useTheme } from '@/hooks/useTheme';
import { PANEL_ROUTES } from '@/routes/panelRoutes';

export default function PageHeading() {
  const { uiTheme } = useTheme();
  const { pathname } = useLocation();
  const { t } = useTranslation();
  if (uiTheme !== 'iscreation') return null;
  const index = PANEL_ROUTES.findIndex((route) => route.path === (pathname || '/'));
  if (index < 0) return null;
  return (
    <header className="brand-heading">
      <span className="brand-heading-number" aria-hidden="true">
        ({String(index + 1).padStart(2, '0')})
      </span>
      <h1>
        {t(PANEL_ROUTES[index].titleKey)}
        <em aria-hidden="true">.</em>
      </h1>
    </header>
  );
}
