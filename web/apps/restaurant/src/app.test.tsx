import { beforeEach, describe, expect, it } from 'vitest';
import { expectNoAxeViolations, screen, userEvent, waitFor } from '@rovo/testing';
import { API, authHandlers, createAuthState, type FakeAuthState, fixtures, http, HttpResponse, setupMsw } from '@rovo/testing/msw';
import { partnerRestaurant, renderAt } from './test/render';

let state: FakeAuthState;
const server = setupMsw();

beforeEach(() => {
  state = createAuthState({ loginAs: fixtures.restaurantOwner() });
  server.use(
    ...authHandlers(state),
    http.get(`${API}/partner/restaurants`, () =>
      HttpResponse.json([partnerRestaurant({ id: 'rst_1', status: 'ACTIVE', acceptingOrders: true })]),
    ),
    http.get(`${API}/partner/restaurants/:id/orders`, () => HttpResponse.json({ items: [], nextCursor: null })),
  );
});

describe('restaurant app shell', () => {
  it('opens the order inbox with the tab bar for an owner and passes axe', async () => {
    state.session = fixtures.restaurantOwner();
    renderAt('/inbox');
    expect(await screen.findByTestId('inbox-screen')).toBeInTheDocument();
    expect(screen.getByTestId('nav-inbox')).toHaveAttribute('aria-current', 'page');
    for (const tab of ['menu', 'hours', 'analytics', 'payouts']) expect(screen.getByTestId(`nav-${tab}`)).toBeInTheDocument();
    await expectNoAxeViolations();
  });

  it('redirects the host root to the inbox', async () => {
    state.session = fixtures.restaurantOwner();
    const router = renderAt('/');
    await waitFor(() => expect(router.state.location.pathname).toBe('/inbox'));
    expect(await screen.findByTestId('inbox-screen')).toBeInTheDocument();
  });

  it('shows the phone login screen and passes axe', async () => {
    renderAt('/login');
    expect(await screen.findByTestId('login-phone-form')).toBeInTheDocument();
    await expectNoAxeViolations();
  });

  it('sends a guest who opens a protected screen to /login with a return path', async () => {
    const router = renderAt('/menu');
    expect(await screen.findByTestId('login-phone-form')).toBeInTheDocument();
    expect(router.state.location.pathname).toBe('/login');
    expect(router.state.location.search).toEqual({ redirect: '/menu' });
  });

  it('signs in from a protected screen and comes back to it', async () => {
    const router = renderAt('/inbox');
    await userEvent.type(await screen.findByLabelText('Mobile number'), '9999900021');
    await userEvent.click(screen.getByTestId('login-request-otp'));
    // The last digit submits the code.
    await userEvent.type(await screen.findByLabelText('6-digit code'), state.otp);
    expect(await screen.findByTestId('inbox-screen')).toBeInTheDocument();
    expect(router.state.location.pathname).toBe('/inbox');
  });

  it('shows "wrong app" to an account with another role', async () => {
    state.session = fixtures.rider();
    renderAt('/menu');
    expect(await screen.findByTestId('page-wrong-app')).toBeInTheDocument();
  });

  it('sends a signed-in member without an outlet role to onboarding', async () => {
    state.session = fixtures.applicant();
    server.use(http.get(`${API}/partner/restaurants`, () => HttpResponse.json([])));
    const router = renderAt('/inbox');
    expect(await screen.findByTestId('onboarding-screen')).toBeInTheDocument();
    expect(router.state.location.pathname).toBe('/onboarding');
  });

  it('shows 404 for an unknown path', async () => {
    renderAt('/no/such/page/here');
    expect(await screen.findByTestId('page-not-found')).toBeInTheDocument();
    await expectNoAxeViolations();
  });
});
