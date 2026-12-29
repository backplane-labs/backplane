import 'virtual:backplane-grafana-assets';
import { BackplaneClient } from '@backplane-labs/backplane-client';
import { BackplaneProvider, useConnection } from '@backplane-labs/backplane-react';
import { createGrafanaTheme, type ThemeMode } from '@backplane-labs/backplane-theme';
import { Toaster } from '@backplane-labs/backplane-ui';
import { ThemeContext } from '@grafana/ui';
import { lazy, Suspense, useEffect, useLayoutEffect, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { I18nextProvider, useTranslation } from 'react-i18next';
import { BrowserRouter } from 'react-router-dom';
import './console/tailwind.css';
import '@backplane-labs/backplane-theme/style.css';
import '@fontsource/ibm-plex-sans/400.css';
import '@fontsource/ibm-plex-sans/500.css';
import '@fontsource/ibm-plex-sans/600.css';
import '@fontsource/ibm-plex-mono/400.css';
import { consoleErrors } from './console/errors';
import { Login } from './console/Login';
import { i18n } from './language';

const Console = lazy(() => import('./console/ConsoleRuntime').then((module) => ({ default: module.ConsoleRuntime })));
const consoleBase = import.meta.env.BASE_URL;
const errors = consoleErrors(consoleBase);
const runtime = new BackplaneClient({ baseURL: new URL(consoleBase, location.origin).href });

function Host() {
  const { t } = useTranslation('console'),
    connection = useConnection();
  const [mode, setMode] = useState<ThemeMode>(() => {
    try {
      return localStorage.getItem('backplane.theme') === 'light' ? 'light' : 'dark';
    } catch {
      return 'dark';
    }
  });
  useLayoutEffect(() => {
    document.documentElement.dataset.theme = mode;
    document.documentElement.classList.toggle('dark', mode === 'dark');
  }, [mode]);
  useEffect(() => {
    try {
      localStorage.setItem('backplane.theme', mode);
    } catch {
      /* Optional preference. */
    }
  }, [mode]);
  if (!connection.session)
    return <Login client={runtime} state={connection.connection} mode={mode} onThemeChange={setMode} />;
  return (
    <ThemeContext.Provider value={createGrafanaTheme(mode)}>
      <Suspense fallback={<p role="status">{t('loading')}</p>}>
        <Console key={connection.session.id} mode={mode} onThemeChange={setMode} client={runtime} />
      </Suspense>
      {/* One toast region for the shell and every plugin: the ui kit (and its toast store) is shared. */}
      <Toaster theme={mode} position="bottom-right" />
    </ThemeContext.Provider>
  );
}
void runtime.start();
const host = document.getElementById('root');
if (host === null) throw new Error('Console mount point #root is missing');
createRoot(host, {
  onCaughtError: errors.onReactError,
  onUncaughtError: errors.onReactError,
}).render(
  <BackplaneProvider client={runtime}>
    <I18nextProvider i18n={i18n}>
      <BrowserRouter basename={consoleBase}>
        <Host />
      </BrowserRouter>
    </I18nextProvider>
  </BackplaneProvider>,
);
