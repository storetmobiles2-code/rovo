import { beforeEach, describe, expect, it } from 'vitest';
import type { ClientConfig } from '@rovo/api-client';
import { i18n, loadCatalog } from '@rovo/i18n';
import { expectNoAxeViolations, screen } from '@rovo/testing';
import { clientConfig } from '@rovo/testing/client-config';
import { API, authHandlers, createAuthState, http, HttpResponse, setupMsw } from '@rovo/testing/msw';
import { renderAt, resetStores } from '../test/render';

const server = setupMsw();
let config: ClientConfig;

beforeEach(() => {
  resetStores();
  config = clientConfig();
  server.use(
    ...authHandlers(createAuthState()),
    http.get(`${API}/config/client`, () => HttpResponse.json(config)),
  );
});

describe('legal pages', () => {
  it.each([
    ['privacy', 'Privacy policy', 'What we keep about customers'],
    ['terms', 'Terms of use', 'Prices and fees'],
    ['refunds', 'Cancellation and refund policy', 'If you cancel'],
    ['contact', 'Company details and complaints', 'How to complain'],
    ['delete-account', 'How to delete your account', 'Before you delete'],
  ])('shows %s to a guest', async (doc, title, heading) => {
    renderAt(`/legal/${doc}`);
    expect(await screen.findByRole('heading', { level: 1, name: title })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: heading })).toBeInTheDocument();
    expect(await screen.findByTestId('company-details')).toHaveTextContent('Test Company');
    expect(screen.getByTestId('grievance-officer')).toHaveTextContent('Test Officer');
    await expectNoAxeViolations();
  });

  it('leads from the public page to deleting the account', async () => {
    renderAt('/legal/delete-account');
    expect(await screen.findByTestId('legal-delete-account')).toHaveAttribute('href', '/account/privacy');
  });

  it('marks unset company details as not published', async () => {
    const none = { phone: null, email: null };
    config = clientConfig({
      company: { legalName: null, address: null, cin: null, gstin: null, fssaiLicenseNo: null },
      support: { ...none, whatsapp: null, hours: null },
      grievanceOfficer: { ...none, name: null, designation: null },
    });
    renderAt('/legal/contact');
    const company = await screen.findByTestId('company-details');
    expect(company.textContent?.match(/Not published yet/g)).toHaveLength(6);
    expect(company).not.toHaveTextContent('CIN');
    expect(screen.getByTestId('grievance-officer').textContent?.match(/Not published yet/g)).toHaveLength(4);
  });

  it('is available in Telugu', async () => {
    await i18n.changeLanguage('te');
    renderAt('/legal/privacy');
    expect(await screen.findByRole('heading', { level: 1, name: 'గోప్యతా విధానం' })).toBeInTheDocument();
  });

  it('has the same sections, paragraphs and list items in both languages', async () => {
    const shape = (v: unknown): unknown =>
      Array.isArray(v) ? v.length : v && typeof v === 'object' ? Object.fromEntries(Object.entries(v).map(([k, x]) => [k, shape(x)])) : typeof v;
    expect(shape(await loadCatalog('te', 'legal'))).toEqual(shape(await loadCatalog('en', 'legal')));
  });

  it('answers 404 for a document that does not exist', async () => {
    renderAt('/legal/constructor');
    expect(await screen.findByTestId('page-not-found')).toBeInTheDocument();
  });
});
