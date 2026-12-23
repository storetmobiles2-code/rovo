import { createRootRoute, createRoute, createRouter, lazyRouteComponent, Link, Outlet, redirect, type RouterHistory } from '@tanstack/react-router';
import { RootLayout } from './layout';
import { LoginScreen } from './login';
import { NotFound } from './not-found';
import { makeScreen } from './route-screens';

const rootRoute = createRootRoute({ component: Outlet, notFoundComponent: NotFound });

const layoutRoute = createRoute({ getParentRoute: () => rootRoute, id: 'layout', component: RootLayout });
const tab = <const P extends string>(path: P, title: string, testId: string) =>
  createRoute({ getParentRoute: () => layoutRoute, path, component: makeScreen(title, undefined, testId) });

const inbox = createRoute({
  getParentRoute: () => layoutRoute,
  path: '/inbox',
  component: lazyRouteComponent(() => import('./inbox/screen'), 'InboxScreen'),
});
// Hours and menu are real screens, in one lazy chunk with the item editor.
type OutletExport = 'HoursScreen' | 'MenuScreen' | 'NewItemRoute' | 'EditItemRoute';
const outletScreen = (name: OutletExport) => lazyRouteComponent(() => import('./outlet/routes'), name);
const menu = createRoute({ getParentRoute: () => layoutRoute, path: '/menu', component: outletScreen('MenuScreen') });
const hours = createRoute({ getParentRoute: () => layoutRoute, path: '/hours', component: outletScreen('HoursScreen') });
const accountScreen = (name: 'AccountScreen' | 'HelpScreen') => lazyRouteComponent(() => import('./account'), name);
const analytics = tab('/analytics', 'screens.analytics.title', 'analytics-screen');
const payouts = tab('/payouts', 'screens.payouts.title', 'payouts-screen');

const full = <const P extends string>(path: P, title: string, testId: string, note?: string) =>
  createRoute({ getParentRoute: () => rootRoute, path, component: makeScreen(title, note, testId, true) });

const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/login',
  validateSearch: (s: Record<string, unknown>): { redirect?: string } => ({ redirect: typeof s.redirect === 'string' ? s.redirect : undefined }),
  component: LoginScreen,
});

// Onboarding: applicants have no outlet role yet, so these screens only need a session.
type OnboardingExport = 'ApplicationsScreen' | 'NewApplicationScreen' | 'ApplicationRoute' | 'DetailsRoute' | 'DocumentsRoute' | 'SubmitRoute';
const onboarding = <const P extends string>(path: P, name: OnboardingExport) =>
  createRoute({ getParentRoute: () => rootRoute, path, component: lazyRouteComponent(() => import('./onboarding/routes'), name) });

// The host root opens the order inbox (the app's home tab).
const indexRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/',
  beforeLoad: () => {
    throw redirect({ to: '/inbox', replace: true });
  },
});

const routeTree = rootRoute.addChildren([
  indexRoute,
  layoutRoute.addChildren([inbox, menu, hours, analytics, payouts]),
  loginRoute,
  onboarding('/onboarding', 'ApplicationsScreen'),
  onboarding('/onboarding/new', 'NewApplicationScreen'),
  onboarding('/onboarding/$restaurantId', 'ApplicationRoute'),
  onboarding('/onboarding/$restaurantId/details', 'DetailsRoute'),
  onboarding('/onboarding/$restaurantId/documents', 'DocumentsRoute'),
  onboarding('/onboarding/$restaurantId/submit', 'SubmitRoute'),
  full('/outlets', 'screens.outlets.title', 'outlets-screen'),
  full('/start', 'screens.start.title', 'start-shift-screen', 'One tap unlocks audio, takes the wake lock, checks notification permission and connects SSE (doc 18 §7).'),
  full('/orders', 'screens.orders.title', 'orders-history-screen'),
  full('/orders/$orderId', 'screens.orderDetail.title', 'order-detail-screen'),
  full('/availability', 'screens.availability.title', 'availability-screen'),
  full('/menu/categories', 'screens.menu.title', 'menu-categories-screen'),
  createRoute({ getParentRoute: () => rootRoute, path: '/menu/items/new', component: outletScreen('NewItemRoute') }),
  createRoute({ getParentRoute: () => rootRoute, path: '/menu/items/$itemId', component: outletScreen('EditItemRoute') }),
  full('/devices', 'screens.devices.title', 'devices-screen'),
  full('/payouts/$payoutId', 'screens.payoutDetail.title', 'payout-detail-screen'),
  createRoute({ getParentRoute: () => rootRoute, path: '/profile', component: accountScreen('AccountScreen') }),
  full('/settings/alerts', 'screens.alerts.title', 'alerts-screen'),
  createRoute({ getParentRoute: () => rootRoute, path: '/help', component: accountScreen('HelpScreen') }),
]);

/** `history` is injectable so tests can drive the app with a memory history. */
export function createAppRouter(history?: RouterHistory) {
  return createRouter({ routeTree, history, defaultPreload: 'intent', defaultNotFoundComponent: NotFound, scrollRestoration: true });
}

export const router = createAppRouter();

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router;
  }
}

export { Link };
