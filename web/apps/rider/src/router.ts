import type React from 'react';
import {
  createRootRoute,
  createRoute,
  createRouter,
  lazyRouteComponent,
  Link,
  Outlet,
  type RouterHistory,
} from '@tanstack/react-router';
import { RootLayout } from './layout';
import { LoginScreen } from './login';
import { NotFound } from './not-found';
import { CashRoute } from './cash';
import { DeliveryRoute } from './delivery';
import { HistoryRoute } from './history';
import { HomeRoute } from './home';
import { OnboardingRoute } from './onboarding';
import { ProfileRoute } from './profile';
import { makeScreen } from './route-screens';

const rootRoute = createRootRoute({ component: Outlet, notFoundComponent: NotFound });

const layoutRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: 'layout',
  component: RootLayout,
});
const tab = <const P extends string>(path: P, title: string, testId: string) =>
  createRoute({
    getParentRoute: () => layoutRoute,
    path,
    component: makeScreen(title, undefined, testId, false),
  });
const full = <const P extends string>(path: P, title: string, testId: string, note?: string) =>
  createRoute({
    getParentRoute: () => rootRoute,
    path,
    component: makeScreen(title, note, testId, true),
  });
const inTabs = <const P extends string>(path: P, component: () => React.ReactNode) =>
  createRoute({ getParentRoute: () => layoutRoute, path, component });
const fullPage = <const P extends string>(path: P, component: () => React.ReactNode) =>
  createRoute({ getParentRoute: () => rootRoute, path, component });
const lazyPage = <const P extends string>(path: P, name: 'SettingsScreen' | 'HelpScreen') =>
  createRoute({
    getParentRoute: () => rootRoute,
    path,
    component: lazyRouteComponent(() => import('./account'), name),
  });

const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/login',
  validateSearch: (s: Record<string, unknown>): { redirect?: string } => ({
    redirect: typeof s.redirect === 'string' ? s.redirect : undefined,
  }),
  component: LoginScreen,
});

const routeTree = rootRoute.addChildren([
  layoutRoute.addChildren([
    inTabs('/', HomeRoute),
    tab('/earnings', 'screens.earnings.title', 'earnings-screen'),
    inTabs('/cash', CashRoute),
    inTabs('/history', HistoryRoute),
    inTabs('/profile', ProfileRoute),
  ]),
  loginRoute,
  fullPage('/onboarding', OnboardingRoute),
  full(
    '/offers/$offerId',
    'screens.offer.title',
    'offer-screen',
    'Offer card with a 45 s countdown, accept/decline, distance and pay estimate.',
  ),
  fullPage('/deliveries/$deliveryId', DeliveryRoute),
  full('/earnings/$weekId', 'screens.earnings.title', 'earnings-week-screen'),
  lazyPage('/settings', 'SettingsScreen'),
  lazyPage('/help', 'HelpScreen'),
]);

/** `history` is injectable so tests can drive the app with a memory history. */
export function createAppRouter(history?: RouterHistory) {
  return createRouter({
    routeTree,
    history,
    defaultPreload: 'intent',
    defaultNotFoundComponent: NotFound,
    scrollRestoration: true,
  });
}

export const router = createAppRouter();

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router;
  }
}

export { Link };
