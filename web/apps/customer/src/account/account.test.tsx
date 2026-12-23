import { beforeEach, describe, expect, it } from 'vitest';
import type { ClientConfig } from '@rovo/api-client';
import { i18n } from '@rovo/i18n';
import { expectNoAxeViolations, render, screen, userEvent, waitFor, within } from '@rovo/testing';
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
import { Toaster } from '@rovo/ui';
import { pickedAddressStore } from '../addresses/store';
import { order, ORDER_ID } from '../test/orders';
import { city, problem, renderAt, resetStores } from '../test/render';

const server = setupMsw();
let state: FakeAuthState;
let config: ClientConfig;
let patches: unknown[];

beforeEach(() => {
  resetStores();
  config = clientConfig({ cities: [city()] });
  patches = [];
  state = createAuthState();
  state.session = fixtures.customer();
  server.use(
    http.patch(`${API}/me`, async ({ request }) => {
      const body = (await request.json()) as Partial<NonNullable<FakeAuthState['session']>>;
      patches.push(body);
      state.session = { ...state.session!, ...body };
      return HttpResponse.json(state.session);
    }),
    ...authHandlers(state),
    http.get(`${API}/config/client`, () => HttpResponse.json(config)),
    http.get(`${API}/orders/:id`, () => HttpResponse.json(order())),
  );
});

describe('account', () => {
  it('shows the profile with a masked number and links to everything else', async () => {
    renderAt('/account');
    expect(await screen.findByTestId('account-name')).toHaveTextContent('Lakshmi');
    expect(screen.getByTestId('account-phone')).toHaveTextContent('+91 ••••• •3210');
    const links = { orders: '/orders', addresses: '/account/addresses', privacy: '/account/privacy', help: '/help', legal: '/legal/terms' };
    for (const [id, href] of Object.entries(links)) expect(screen.getByTestId(`account-${id}`)).toHaveAttribute('href', href);
    await expectNoAxeViolations();
  });

  it('saves a new name', async () => {
    const user = userEvent.setup();
    renderAt('/account');
    await user.click(await screen.findByTestId('account-edit-name'));
    const input = screen.getByLabelText('Your name');
    await user.clear(input);
    await user.type(input, '  Lakshmi Devi ');
    await expectNoAxeViolations();
    await user.click(screen.getByRole('button', { name: 'Save name' }));
    expect(await screen.findByTestId('account-name')).toHaveTextContent('Lakshmi Devi');
    expect(patches).toEqual([{ fullName: 'Lakshmi Devi' }]);
  });

  it('keeps the form open with the reason when the name is not saved', async () => {
    server.use(http.patch(`${API}/me`, () => problem(500, 'INTERNAL')));
    const user = userEvent.setup();
    renderAt('/account');
    await user.click(await screen.findByTestId('account-edit-name'));
    await user.click(screen.getByRole('button', { name: 'Save name' }));
    expect(await screen.findByText('Something went wrong on our side. Please try again.')).toBeInTheDocument();
    expect(screen.getByLabelText('Your name')).toHaveValue('Lakshmi');
  });

  it('stores the chosen language for messages too', async () => {
    const user = userEvent.setup();
    renderAt('/account');
    await user.click(await screen.findByRole('button', { name: 'తెలుగు' }));
    await waitFor(() => expect(patches).toEqual([{ preferredLocale: 'te' }]));
    expect(i18n.language).toBe('te');
  });

  it('asks before logging out, then ends the session', async () => {
    const user = userEvent.setup();
    const router = renderAt('/account');
    await user.click(await screen.findByTestId('account-logout'));
    expect(state.calls).not.toContain('logout');
    await user.click(await screen.findByTestId('account-logout-confirm'));
    await waitFor(() => expect(state.calls).toContain('logout'));
    expect(router.state.location.pathname).toBe('/');
  });

  it('explains what is kept and links to the policy', async () => {
    renderAt('/account/privacy');
    expect(await screen.findByTestId('privacy-screen')).toHaveTextContent('Your saved addresses');
    expect(screen.getByTestId('privacy-policy')).toHaveAttribute('href', '/legal/privacy');
    await expectNoAxeViolations();
  });
});

describe('deleting the account', () => {
  const CHALLENGE = '0199d0a0-0000-7000-8000-0000000000c1';
  let sent: number;
  let tried: unknown[];

  beforeEach(() => {
    sent = 0;
    tried = [];
    server.use(
      http.post(`${API}/me/erasure-request/otp`, () => {
        sent += 1;
        return HttpResponse.json(
          { challengeId: CHALLENGE, resendAfterSeconds: 30, expiresAt: '2026-12-23T12:05:00Z', channel: 'WHATSAPP' },
          { status: 202 },
        );
      }),
      http.post(`${API}/me/erasure-request`, async ({ request }) => {
        const body = (await request.json()) as { code: string };
        tried.push(body);
        if (body.code !== '482915') return problem(422, 'OTP_INVALID', { attemptsLeft: 4 });
        state.session = null;
        return HttpResponse.json({ erasureRequestId: CHALLENGE, status: 'COMPLETED', dueAt: '2027-01-22T12:00:00Z' }, { status: 202 });
      }),
    );
  });

  it('says what goes and what stays, then deletes with the code', async () => {
    const user = userEvent.setup();
    pickedAddressStore.set('address-1');
    const router = renderAt('/account/privacy');
    render(<Toaster />);
    const card = await screen.findByTestId('delete-account');
    expect(await within(card).findByText(/that account goes too/)).toBeInTheDocument();
    expect(card).toHaveTextContent('because tax law asks for them');
    await user.click(screen.getByTestId('delete-start'));

    const input = await screen.findByLabelText('6-digit code');
    expect(input).toHaveFocus();
    expect(card).toHaveTextContent('+91 ••••• •3210 on WhatsApp');
    expect(screen.getByTestId('delete-resend')).toBeDisabled();
    expect(screen.getByTestId('delete-confirm')).toBeDisabled();
    await expectNoAxeViolations();

    // The last digit alone does not delete anything, and a wrong code can be corrected.
    await user.type(input, '111111');
    expect(tried).toEqual([]);
    await user.click(screen.getByTestId('delete-confirm'));
    expect(await screen.findByText('That code is not correct. Please check and try again.')).toBeInTheDocument();
    expect(input).toHaveValue('');
    await user.type(input, '482915');
    await user.click(screen.getByTestId('delete-confirm'));

    expect(await screen.findByText('Your account is deleted')).toBeInTheDocument();
    expect(tried).toEqual([{ challengeId: CHALLENGE, code: '111111' }, { challengeId: CHALLENGE, code: '482915' }]);
    expect(router.state.location.pathname).toBe('/');
    expect(pickedAddressStore.get()).toBeNull();
    expect(sent).toBe(1);
  });

  it('can be left before the code is entered', async () => {
    const user = userEvent.setup();
    renderAt('/account/privacy');
    await user.click(await screen.findByTestId('delete-start'));
    await user.click(await screen.findByTestId('delete-cancel'));
    expect(await screen.findByTestId('delete-start')).toBeInTheDocument();
    expect(tried).toEqual([]);
  });

  it('gives every reason why the account cannot be deleted yet', async () => {
    server.use(
      http.post(`${API}/me/erasure-request/otp`, () =>
        problem(409, 'ACCOUNT_DELETION_BLOCKED', { holds: ['OPEN_ORDER', 'CASH_IN_HAND'] }),
      ),
    );
    const user = userEvent.setup();
    renderAt('/account/privacy');
    await user.click(await screen.findByTestId('delete-start'));
    const blocked = await screen.findByTestId('delete-blocked');
    expect(within(blocked).getAllByRole('listitem').map((li) => li.textContent)).toEqual([
      'You have an order that is not finished. Wait until it is delivered or cancelled.',
      'You are holding cash from orders. Hand it to the rovo team first.',
    ]);
    expect(screen.queryByLabelText('6-digit code')).toBeNull();
    await expectNoAxeViolations();
  });

  it('shows why no code was sent', async () => {
    server.use(http.post(`${API}/me/erasure-request/otp`, () => problem(429, 'RATE_LIMITED')));
    const user = userEvent.setup();
    renderAt('/account/privacy');
    await user.click(await screen.findByTestId('delete-start'));
    expect(await screen.findByText(/^Too many/)).toBeInTheDocument();
  });
});

describe('help', () => {
  it('fills the order code into the WhatsApp message', async () => {
    renderAt(`/orders/${ORDER_ID}/help`);
    expect(await screen.findByTestId('order-help-code')).toHaveTextContent('RV-7Q2K9');
    const wa = new URL((await screen.findByTestId('support-whatsapp')).getAttribute('href')!);
    expect(wa.origin + wa.pathname).toBe('https://wa.me/910000000001');
    expect(wa.searchParams.get('text')).toBe('Hi rovo, I need help with order RV-7Q2K9.');
    expect(screen.getByTestId('support-call')).toHaveAttribute('href', 'tel:+910000000000');
    expect(within(screen.getByTestId('help-faq')).getByText('Where is my order?')).toBeInTheDocument();
    await expectNoAxeViolations();
  });

  it('is linked from the order', async () => {
    renderAt(`/orders/${ORDER_ID}`);
    expect(await screen.findByTestId('order-help')).toHaveAttribute('href', `/orders/${ORDER_ID}/help`);
  });

  it('says so when no contact is published, and never shows a made-up one', async () => {
    config = clientConfig({ support: { phone: null, whatsapp: null, email: null, hours: null } });
    state.session = null;
    renderAt('/help');
    expect(await screen.findByTestId('support-missing')).toHaveTextContent('not published yet');
    expect(document.querySelector('a[href^="tel:"], a[href^="mailto:"], a[href*="wa.me"]')).toBeNull();
    await expectNoAxeViolations();
  });
});
