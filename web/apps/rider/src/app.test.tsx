import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryHistory, RouterProvider } from '@tanstack/react-router';
import { beforeEach, describe, expect, it } from 'vitest';
import { createApiClient } from '@rovo/api-client';
import { ApiClientProvider } from '@rovo/api-client/react';
import { SessionProvider } from '@rovo/auth';
import { expectNoAxeViolations, render, screen, userEvent, waitFor } from '@rovo/testing';
import {
  API,
  authHandlers,
  createAuthState,
  type FakeAuthState,
  fixtures,
  http,
  HttpResponse,
  setupMsw,
} from '@rovo/testing/msw';
import { clientConfig } from '@rovo/testing/client-config';
import { createAppRouter } from './router';

let state: FakeAuthState;
const server = setupMsw();

beforeEach(() => {
  state = createAuthState({ loginAs: fixtures.rider() });
  server.use(
    ...authHandlers(state),
    http.get(`${API}/rider/me`, () =>
      HttpResponse.json(
        { type: '/problems/not_found', title: 'Not found', status: 404, code: 'NOT_FOUND' },
        { status: 404, headers: { 'Content-Type': 'application/problem+json' } },
      ),
    ),
    http.get(`${API}/public/cities`, () => HttpResponse.json([])),
    http.get(`${API}/config/client`, () => HttpResponse.json(clientConfig())),
  );
});

function renderAt(path: string) {
  const router = createAppRouter(createMemoryHistory({ initialEntries: [path] }));
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const client = createApiClient({ app: 'rider', version: '0.0.0-test' });
  render(
    <QueryClientProvider client={queryClient}>
      <ApiClientProvider client={client}>
        <SessionProvider>
          <RouterProvider router={router} />
        </SessionProvider>
      </ApiClientProvider>
    </QueryClientProvider>,
  );
  return router;
}

describe('rider app shell', () => {
  it('opens home with the tab bar for a delivery partner and passes axe', async () => {
    state.session = fixtures.rider();
    renderAt('/');
    expect(await screen.findByTestId('home-screen')).toBeInTheDocument();
    expect(screen.getByTestId('nav-home')).toHaveAttribute('aria-current', 'page');
    for (const tab of ['earnings', 'cash', 'history', 'profile'])
      expect(screen.getByTestId(`nav-${tab}`)).toBeInTheDocument();
    await expectNoAxeViolations();
  });

  it('shows the phone login screen and passes axe', async () => {
    renderAt('/login');
    expect(await screen.findByTestId('login-phone-form')).toBeInTheDocument();
    await expectNoAxeViolations();
  });

  it('sends a guest who opens a protected screen to /login with a return path', async () => {
    const router = renderAt('/earnings');
    expect(await screen.findByTestId('login-phone-form')).toBeInTheDocument();
    expect(router.state.location.pathname).toBe('/login');
    expect(router.state.location.search).toEqual({ redirect: '/earnings' });
  });

  it('shows "wrong app" to a restaurant account', async () => {
    state.session = fixtures.restaurantOwner();
    renderAt('/earnings');
    expect(await screen.findByTestId('page-wrong-app')).toBeInTheDocument();
  });

  it('sends a signed-in person without the partner role to the application', async () => {
    state.session = fixtures.customer();
    const router = renderAt('/earnings');
    expect(await screen.findByTestId('onboarding-screen')).toBeInTheDocument();
    expect(router.state.location.pathname).toBe('/onboarding');
  });

  it('shows 404 for an unknown path', async () => {
    renderAt('/no/such/page/here');
    expect(await screen.findByTestId('page-not-found')).toBeInTheDocument();
    await expectNoAxeViolations();
  });

  it('opens account and privacy for an applicant, and logs out', async () => {
    state.session = fixtures.customer();
    const user = userEvent.setup();
    const router = renderAt('/onboarding');
    await user.click(await screen.findByTestId('open-settings'));
    expect(await screen.findByTestId('settings-screen')).toBeInTheDocument();
    expect(await screen.findByRole('link', { name: 'Privacy policy' })).toHaveAttribute(
      'href',
      'https://app.example.com/legal/privacy',
    );
    expect(screen.getByTestId('delete-start')).toBeInTheDocument();
    await expectNoAxeViolations();
    await user.click(screen.getByTestId('logout-button'));
    await waitFor(() => expect(router.state.location.pathname).toBe('/login'));
  });

  it('shows help to a guest', async () => {
    renderAt('/help');
    expect(await screen.findByTestId('support-call')).toBeInTheDocument();
    expect(screen.getByText('What do I do with the cash?')).toBeInTheDocument();
    await expectNoAxeViolations();
  });
});
