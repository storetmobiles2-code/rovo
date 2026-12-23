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
import { guarded } from './route-screens';
// Each customer screen is its own lazy chunk so the first load stays inside the budget (doc 17 §12).
const HomeScreen = lazyRouteComponent(() => import('./discovery/home'), 'HomeScreen');
const RestaurantScreen = lazyRouteComponent(
  () => import('./restaurant/screen'),
  'RestaurantScreen',
);
const SearchScreen = lazyRouteComponent(() => import('./discovery/search'), 'SearchScreen');
const CartScreen = lazyRouteComponent(() => import('./cart/screen'), 'CartScreen');
const LocationScreen = lazyRouteComponent(() => import('./location/screen'), 'LocationScreen');
const AddressesScreen = lazyRouteComponent(() => import('./addresses/list'), 'AddressesScreen');
const AddressNewScreen = lazyRouteComponent(() => import('./addresses/form'), 'AddressNewScreen');
const AddressEditScreen = lazyRouteComponent(() => import('./addresses/form'), 'AddressEditScreen');
const CheckoutScreen = lazyRouteComponent(() => import('./checkout/screen'), 'CheckoutScreen');
const OrdersScreen = lazyRouteComponent(() => import('./orders/list'), 'OrdersScreen');
const AccountScreen = lazyRouteComponent(() => import('./account/screen'), 'AccountScreen');
const PrivacyScreen = lazyRouteComponent(() => import('./account/privacy'), 'PrivacyScreen');
const HelpScreen = lazyRouteComponent(() => import('./account/help'), 'HelpScreen');
const OrderHelpScreen = lazyRouteComponent(() => import('./account/help'), 'OrderHelpScreen');
const LegalScreen = lazyRouteComponent(() => import('./legal/screen'), 'LegalScreen');
const OrderScreen = lazyRouteComponent(() => import('./orders/tracking'), 'OrderScreen');

const redirectSearch = (s: Record<string, unknown>): { redirect?: string } => ({
  redirect: typeof s.redirect === 'string' ? s.redirect : undefined,
});

const rootRoute = createRootRoute({
  component: Outlet,
  notFoundComponent: NotFound,
});

// Layout route hosts the tabbed, public-shell pages.
const layoutRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: 'layout',
  component: RootLayout,
});

const indexRoute = createRoute({
  getParentRoute: () => layoutRoute,
  path: '/',
  component: HomeScreen,
});
const cityRoute = createRoute({
  getParentRoute: () => layoutRoute,
  path: '/$city',
  component: HomeScreen,
});
// The last segment is the restaurant id: the public API looks restaurants up by id (doc 11).
const restaurantRoute = createRoute({
  getParentRoute: () => layoutRoute,
  path: '/$city/r/$restaurantId',
  validateSearch: (s: Record<string, unknown>): { item?: string } => ({
    item: typeof s.item === 'string' ? s.item : undefined,
  }),
  component: RestaurantScreen,
});
const searchRoute = createRoute({
  getParentRoute: () => layoutRoute,
  path: '/search',
  component: SearchScreen,
});
const cartRoute = createRoute({
  getParentRoute: () => layoutRoute,
  path: '/cart',
  component: CartScreen,
});
const ordersRoute = createRoute({
  getParentRoute: () => layoutRoute,
  path: '/orders',
  component: OrdersScreen,
});
const accountRoute = createRoute({
  getParentRoute: () => layoutRoute,
  path: '/account',
  component: AccountScreen,
});

// Full-screen routes (no bottom nav).
const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/login',
  validateSearch: redirectSearch,
  component: LoginScreen,
});
// First open and "change location" (E17-S01): full screen, no tab bar.
const locationRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/location',
  validateSearch: redirectSearch,
  component: LocationScreen,
});
const checkoutRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/checkout',
  component: CheckoutScreen,
});
const payRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/checkout/pay/$orderId',
  component: guarded('screens.payment.title', undefined, 'payment-screen'),
});
const orderDetailRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/orders/$orderId',
  component: OrderScreen,
});
const orderRateRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/orders/$orderId/rate',
  component: guarded('screens.orderRate.title', undefined, 'order-rate-screen'),
});
const orderHelpRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/orders/$orderId/help',
  component: OrderHelpScreen,
});
// Saved addresses (CUS-ADDR-004). `redirect` brings the customer back to the cart after picking
// or adding one.
const addressesRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/account/addresses',
  validateSearch: redirectSearch,
  component: AddressesScreen,
});
const addressNewRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/account/addresses/new',
  validateSearch: redirectSearch,
  component: AddressNewScreen,
});
const addressEditRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/account/addresses/$addressId',
  validateSearch: redirectSearch,
  component: AddressEditScreen,
});
const privacyRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/account/privacy',
  component: PrivacyScreen,
});
const helpRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/help',
  component: HelpScreen,
});
const legalRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/legal/$doc',
  component: LegalScreen,
});

const routeTree = rootRoute.addChildren([
  layoutRoute.addChildren([
    indexRoute,
    cityRoute,
    restaurantRoute,
    searchRoute,
    cartRoute,
    ordersRoute,
    accountRoute,
  ]),
  loginRoute,
  locationRoute,
  checkoutRoute,
  payRoute,
  orderDetailRoute,
  orderRateRoute,
  orderHelpRoute,
  addressesRoute,
  addressNewRoute,
  addressEditRoute,
  privacyRoute,
  helpRoute,
  legalRoute,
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
