import { beforeEach, describe, expect, it } from 'vitest';
import { expectNoAxeViolations, screen, userEvent, waitFor } from '@rovo/testing';
import { clientConfig } from '@rovo/testing/client-config';
import { API, authHandlers, createAuthState, type FakeAuthState, fixtures, http, HttpResponse, setupMsw } from '@rovo/testing/msw';
import { renderAt } from './test/render';

const server = setupMsw();
let state: FakeAuthState;

beforeEach(() => {
  state = createAuthState();
  state.session = fixtures.restaurantOwner();
  server.use(
    ...authHandlers(state),
    http.get(`${API}/config/client`, () => HttpResponse.json(clientConfig())),
    http.get(`${API}/partner/restaurants`, () => HttpResponse.json([])),
  );
});

describe('restaurant account and help', () => {
  it('shows who is signed in, the policies, and logs out', async () => {
    const user = userEvent.setup();
    const router = renderAt('/profile');
    expect(await screen.findByRole('heading', { name: 'Srinivas' })).toBeInTheDocument();
    expect(screen.getByText('+91 ••••• •1111')).toBeInTheDocument();
    expect(await screen.findByRole('link', { name: 'Privacy policy' })).toHaveAttribute('href', 'https://app.example.com/legal/privacy');
    await expectNoAxeViolations();
    await user.click(screen.getByTestId('logout-button'));
    await waitFor(() => expect(router.state.location.pathname).toBe('/login'));
  });

  it('is open to an applicant, from the applications list', async () => {
    state.session = fixtures.applicant();
    const user = userEvent.setup();
    renderAt('/onboarding');
    await user.click(await screen.findByTestId('open-account'));
    expect(await screen.findByTestId('profile-screen')).toBeInTheDocument();
  });

  it('gives a guest the support contact and common answers', async () => {
    state.session = null;
    renderAt('/help');
    expect(await screen.findByTestId('support-call')).toHaveAttribute('href', 'tel:+910000000000');
    expect(screen.getByText('When am I paid?')).toBeInTheDocument();
    await expectNoAxeViolations();
  });
});
