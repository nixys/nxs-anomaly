import React from 'react';
import ReactDOM from 'react-dom/client';
import { MantineProvider, Table, createTheme } from '@mantine/core';
import { Notifications } from '@mantine/notifications';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { BrowserRouter } from 'react-router';
import '@mantine/core/styles.css';
import '@mantine/dates/styles.css';
import '@mantine/notifications/styles.css';
// Product motion: the two keyframes used by the lists, and the reduced-motion
// switch that turns all of it off. Loaded after Mantine so it can override.
import './ui/motion.css';
import './ui/layout.css';
import { App } from './App';
import { AuthProvider } from './auth/AuthProvider';
import { I18nProvider } from './i18n/I18nProvider';

const panelFont = '"Inter", system-ui, sans-serif';

const theme = createTheme({
  primaryColor: 'blue',
  colors: {
    // Replace the blue palette so explicit blue accents follow the primary color too.
    // Shade 4 is Aqua Splash; shade 6 gives links and filled controls contrast on white.
    blue: [
      '#eff9f9', '#dcf2f3', '#c4e8ea', '#a6dcde', '#85ced1',
      '#53acb0', '#256f73', '#1e6064', '#194f52', '#123f42',
    ],
  },
  defaultRadius: 'md',
  fontFamily: panelFont,
  headings: { fontWeight: '650' },
  fontFamilyMonospace: '"Roboto Mono", ui-monospace, monospace',
  components: { Table: Table.extend({ defaultProps: { horizontalSpacing: 'sm' } }) },
  spacing: { xs: '0.5rem', sm: '0.75rem', md: '1rem', lg: '1.5rem', xl: '2rem' },
  lineHeights: { xs: '1.333333', sm: '1.428571', md: '1.5', lg: '1.555556', xl: '1.6' },
});

const queryClient = new QueryClient({
  defaultOptions: {
    queries: { refetchOnWindowFocus: false, retry: 1, staleTime: 5_000 },
  },
});

ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <MantineProvider theme={theme} defaultColorScheme="dark">
      {/* Bottom right, not top right: while somebody works a table the top right
          corner is the far edge of their attention, and a toast confirming an
          action nobody saw is the same as no confirmation. */}
      <Notifications position="bottom-right" />
      <QueryClientProvider client={queryClient}>
        <BrowserRouter>
          {/* I18nProvider sits inside AuthProvider because the saved language
              and timezone travel on the identity: it needs to know who this is
              before it can honour their choice. */}
          <AuthProvider>
            <I18nProvider>
              <App />
            </I18nProvider>
          </AuthProvider>
        </BrowserRouter>
      </QueryClientProvider>
    </MantineProvider>
  </React.StrictMode>,
);
