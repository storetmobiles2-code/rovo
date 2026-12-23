import { beforeEach, describe, expect, it } from 'vitest';
import type { ClientConfig } from '@rovo/api-client';
import { i18n } from '@rovo/i18n';
import { expectNoAxeViolations, screen, userEvent, waitFor, within } from '@rovo/testing';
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
