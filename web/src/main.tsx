/* eslint-disable react-refresh/only-export-components */
import { StrictMode, Suspense, lazy } from 'react';
import { flushSync } from 'react-dom';
import { createRoot } from 'react-dom/client';
import { QueryClientProvider } from '@tanstack/react-query';
import { createBrowserRouter, RouterProvider } from 'react-router';
import { RouteSkeletonFallback } from './components/skeleton';
import { ErrorBoundary } from './ErrorBoundary';
import { RouteErrorView } from './RouteErrorView';
import { queryClient } from './queryClient';
import { installMutationIdempotency } from './api/idempotency';
import { installSessionExpiryRedirect } from './api/sessionExpiry';
import { applyTheme } from './theme/applyTheme';
import './i18n/i18n';
import './styles/index.css';

installMutationIdempotency();
installSessionExpiryRedirect();

const AppShell = lazy(() => import('./AppShell').then((mod) => ({ default: mod.AppShell })));
const PasswordChangeGate = lazy(() =>
  import('./auth/PasswordChangeGate').then((mod) => ({ default: mod.PasswordChangeGate })),
);
const LoginPage = lazy(() =>
  import('./routes/LoginPage').then((mod) => ({ default: mod.LoginPage })),
);
const NotFoundView = lazy(() =>
  import('./routes/NotFoundView').then((mod) => ({ default: mod.NotFoundView })),
);
const SharePage = lazy(() =>
  import('./routes/SharePage').then((mod) => ({ default: mod.SharePage })),
);
const BrowserLivePage = lazy(() =>
  import('./routes/BrowserLivePage').then((mod) => ({ default: mod.BrowserLivePage })),
);
const SignInPage = lazy(() =>
  import('./routes/SignInPage').then((mod) => ({ default: mod.SignInPage })),
);

// D-08: theme + density are already on <html> from the index.html pre-paint script.
// Re-assert them from localStorage BEFORE React mounts so there is no theme flash.
applyTheme();

// The shell mounts only once its password is the person's own: a marked session would get 403s
// from every query the shell fires.
const cockpit = (
  <PasswordChangeGate>
    <AppShell />
  </PasswordChangeGate>
);

// Server authentication remains the boundary; the data router enables document leave guards.
const router = createBrowserRouter([
  {
    errorElement: <RouteErrorView />,
    children: [
      { path: '/login', element: <LoginPage /> },
      { path: '/', element: cockpit },
      { path: '/new', element: cockpit },
      { path: '/c/:id', element: cockpit },
      { path: '/documents/*', element: cockpit },
      { path: '/mail/*', element: cockpit },
      { path: '/s/:token', element: <SharePage tier="public" /> },
      { path: '/shared/:id', element: <SharePage tier="internal" /> },
      { path: '/browser/:session', element: <BrowserLivePage /> },
      { path: '/signing-in/:session', element: <SignInPage /> },
      { path: '*', element: <NotFoundView /> },
    ],
  },
]);

const container = document.getElementById('root');
if (!container) {
  throw new Error('Aura: #root mount point missing from index.html');
}

// The router provides client navigation, a client-side 404 and the route error page.
// It is NOT an auth boundary — the server's RequireAuth (Plan 24-03) is the real
// gate; we never hide a route purely client-side (T-24-21).
createRoot(container).render(
  <StrictMode>
    <ErrorBoundary>
      <QueryClientProvider client={queryClient}>
        <Suspense fallback={<RouteSkeletonFallback />}>
          {/* Without flushSync, `navigate(…, { flushSync: true })` does nothing (useRoutedSurface). */}
          <RouterProvider router={router} flushSync={flushSync} />
        </Suspense>
      </QueryClientProvider>
    </ErrorBoundary>
  </StrictMode>,
);
