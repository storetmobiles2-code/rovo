import { beforeEach, describe, expect, it } from 'vitest';
import { expectNoAxeViolations, render, screen, userEvent, waitFor } from '@rovo/testing';
import { clientConfig } from '@rovo/testing/client-config';
import { API, authHandlers, createAuthState, type FakeAuthState, fixtures, http, HttpResponse, setupMsw } from '@rovo/testing/msw';
import { Toaster } from '@rovo/ui';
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

  it('tells the only owner of an open outlet to have it closed before deleting the account', async () => {
    server.use(
      http.post(`${API}/me/erasure-request/otp`, () =>
        HttpResponse.json(
          { type: 'about:blank', title: 'x', status: 409, code: 'ACCOUNT_DELETION_BLOCKED', holds: ['ACTIVE_OUTLET'] },
          { status: 409 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderAt('/profile');
    await user.click(await screen.findByTestId('delete-start'));
    expect(await screen.findByTestId('delete-blocked')).toHaveTextContent('Contact us to close it first.');
    await expectNoAxeViolations();
  });

  it('deletes the account and goes back to the login page', async () => {
    server.use(
      http.post(`${API}/me/erasure-request/otp`, () =>
        HttpResponse.json(
          { challengeId: '0199d0a0-0000-7000-8000-0000000000c1', resendAfterSeconds: 30, expiresAt: '2026-12-23T12:05:00Z', channel: 'SMS' },
          { status: 202 },
        ),
      ),
      http.post(`${API}/me/erasure-request`, () => {
        state.session = null;
        return HttpResponse.json(
          { erasureRequestId: '0199d0a0-0000-7000-8000-0000000000c2', status: 'EXECUTING', dueAt: '2027-01-22T12:00:00Z' },
          { status: 202 },
        );
      }),
    );
    const user = userEvent.setup();
    const router = renderAt('/profile');
    render(<Toaster />);
    await user.click(await screen.findByTestId('delete-start'));
    expect(await screen.findByText(/by SMS to/)).toBeInTheDocument();
    await user.type(screen.getByLabelText('6-digit code'), '482915');
    await user.click(screen.getByTestId('delete-confirm'));
    await waitFor(() => expect(router.state.location.pathname).toBe('/login'));
    expect(await screen.findByText('Your account is deleted')).toBeInTheDocument();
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
