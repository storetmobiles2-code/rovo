import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { KycDocument, PartnerRestaurant } from '@rovo/api-client';
import type * as UI from '@rovo/ui';
import { expectNoAxeViolations, screen, userEvent, waitFor, within } from '@rovo/testing';
import {
  API,
  authHandlers,
  createAuthState,
  fixtures,
  http,
  HttpResponse,
  setupMsw,
} from '@rovo/testing/msw';
import { kycDocument, partnerRestaurant, problem, renderAt } from '../test/render';

// jsdom has no canvas or image decoding: stand in for the browser-side image work.
vi.mock('@rovo/ui', async (importOriginal) => {
  const actual = await importOriginal<typeof UI>();
  return {
    ...actual,
    prepareImage: vi.fn(async () => ({
      blob: new Blob(['x'.repeat(2048)], { type: 'image/jpeg' }),
      contentType: 'image/jpeg',
      width: 1200,
      height: 900,
    })),
    sha256Hex: vi.fn(async () => 'a'.repeat(64)),
    putWithProgress: vi.fn(async (opts: { onProgress?: (f: number) => void }) => {
      opts.onProgress?.(0.5);
      opts.onProgress?.(1);
    }),
  };
});

interface Fake {
  restaurant: PartnerRestaurant | null;
  docs: KycDocument[];
  bodies: Record<string, unknown>;
  headers: Record<string, string | null>;
  completeRejects?: string;
  submitProblem?: Response;
}

let fake: Fake;
const server = setupMsw();

function partnerHandlers(f: Fake) {
  return [
    http.get(`${API}/public/cities`, () =>
      HttpResponse.json([
        {
          id: 'city_mbnr',
          code: 'MBNR',
          name: 'Mahabubnagar',
          status: 'LIVE',
          centroid: { lat: 16.73, lng: 77.98 },
        },
      ]),
    ),
    http.get(`${API}/public/localities`, () =>
      HttpResponse.json([
        {
          id: 'loc_1',
          name: 'New Town',
          nameI18n: { te: 'న్యూ టౌన్' },
          centroid: { lat: 16.75, lng: 78.0 },
          pinCodes: ['509001'],
        },
      ]),
    ),
    http.get(`${API}/public/cuisines`, () =>
      HttpResponse.json([
        { code: 'SOUTH_INDIAN', name: 'South Indian' },
        { code: 'BIRYANI', name: 'Biryani' },
        { code: 'CHINESE', name: 'Chinese' },
        { code: 'TIFFINS', name: 'Tiffins' },
      ]),
    ),
    http.get(`${API}/partner/restaurants`, () =>
      HttpResponse.json(f.restaurant ? [f.restaurant] : []),
    ),
    http.get(`${API}/partner/restaurants/:id`, () =>
      f.restaurant ? HttpResponse.json(f.restaurant) : problem(404, 'NOT_FOUND'),
    ),
    http.post(`${API}/partner/restaurant-applications`, async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>;
      f.bodies.create = body;
      f.restaurant = partnerRestaurant({
        name: String(body.name),
        cuisineCodes: body.cuisineCodes as string[],
      });
      return HttpResponse.json(
        {
          restaurantId: f.restaurant.id,
          status: 'DRAFT',
          outsideServiceArea: false,
          restaurant: f.restaurant,
        },
        { status: 201 },
      );
    }),
    http.patch(`${API}/partner/restaurant-applications/:id`, async ({ request }) => {
      const body = (await request.json()) as Record<string, unknown>;
      f.bodies.patch = body;
      f.headers.ifMatch = request.headers.get('If-Match');
      if (body.fssaiLicenseNo === '00000000000000') {
        return problem(422, 'VALIDATION_FAILED', {
          fieldErrors: [{ field: 'fssaiLicenseNo', code: 'INVALID_FSSAI' }],
        });
      }
      f.restaurant = {
        ...f.restaurant!,
        ...(body as Partial<PartnerRestaurant>),
        version: f.restaurant!.version + 1,
      };
      return HttpResponse.json(f.restaurant);
    }),
    http.get(`${API}/partner/restaurant-applications/:id/documents`, () =>
      HttpResponse.json({ items: f.docs }),
    ),
    http.post(`${API}/kyc/uploads`, async ({ request }) => {
      f.bodies.ticket = await request.json();
      return HttpResponse.json({
        fileId: 'file_9',
        uploadUrl: 'https://storage.test/kyc/file_9',
        uploadMethod: 'PUT',
        uploadHeaders: { 'Content-Type': 'image/jpeg' },
        expiresAt: new Date(Date.now() + 300_000).toISOString(),
      });
    }),
    http.post(`${API}/uploads/:id/complete`, () =>
      f.completeRejects
        ? problem(422, 'UPLOAD_REJECTED', { reason: f.completeRejects })
        : HttpResponse.json({
            id: 'file_9',
            purpose: 'KYC_DOC',
            status: 'READY',
            contentType: 'image/jpeg',
            sizeBytes: 2048,
            width: 1200,
            height: 900,
            url: null,
          }),
    ),
    http.post(`${API}/partner/restaurant-applications/:id/documents`, async ({ request }) => {
      const body = (await request.json()) as { docType: KycDocument['docType']; fileId: string };
      f.bodies.attach = body;
      const doc = kycDocument({
        id: `doc_${f.docs.length + 1}`,
        docType: body.docType,
        fileId: body.fileId,
      });
      f.docs = [doc, ...f.docs];
      return HttpResponse.json(doc, { status: 201 });
    }),
    http.post(`${API}/partner/restaurant-applications/:id/agreement-otp`, () =>
      HttpResponse.json(
        {
          challengeId: 'chl_9',
          agreementVersion: '2026-11',
          resendAfterSeconds: 30,
          expiresAt: new Date(Date.now() + 300_000).toISOString(),
        },
        { status: 202 },
      ),
    ),
    http.post(`${API}/partner/restaurant-applications/:id/submit`, async ({ request }) => {
      f.bodies.submit = await request.json();
      f.headers.idempotency = request.headers.get('Idempotency-Key');
      if (f.submitProblem) return f.submitProblem;
      f.restaurant = { ...f.restaurant!, status: 'SUBMITTED', submittedAt: '2026-12-14T09:00:00Z' };
      return HttpResponse.json({ status: 'SUBMITTED' });
    }),
  ];
}

const complete = () =>
  partnerRestaurant({ fssaiLicenseNo: '12345678901234', fssaiValidUntil: '2030-01-01' });
const allDocs = () =>
  (['FSSAI_LICENSE', 'PAN_CARD', 'BANK_PROOF', 'OUTLET_PHOTO'] as const).map((docType, i) =>
    kycDocument({ id: `doc_${i}`, docType }),
  );

beforeEach(() => {
  fake = { restaurant: null, docs: [], bodies: {}, headers: {} };
  const auth = createAuthState({ session: fixtures.applicant() });
  server.use(...authHandlers(auth), ...partnerHandlers(fake));
});

describe('restaurant onboarding', () => {
  it('lists nothing yet and offers a new application (axe)', async () => {
    renderAt('/onboarding');
    expect(await screen.findByText('No applications yet')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Start a new application' })).toHaveAttribute(
      'href',
      '/onboarding/new',
    );
    await expectNoAxeViolations();
  });

  it('checks the form, then creates an application with the typed location', async () => {
    const user = userEvent.setup();
    const router = renderAt('/onboarding/new');
    expect(await screen.findByTestId('application-new-screen')).toBeInTheDocument();
    await screen.findByLabelText('Biryani');
    await expectNoAxeViolations();

    await user.click(screen.getByRole('button', { name: 'Create application' }));
    expect(screen.getByLabelText('Outlet name')).toHaveAttribute('aria-invalid', 'true');
    expect(fake.bodies.create).toBeUndefined();

    await user.type(screen.getByLabelText('Outlet name'), 'Sri Sai Tiffins');
    await user.type(screen.getByLabelText('Outlet phone number'), '9876543210');
    await user.type(screen.getByLabelText('Shop number and street'), 'Shop 4, Main Road');
    await user.type(screen.getByLabelText('PIN code'), '509001');
    await user.type(screen.getByLabelText('Latitude'), '16.7488');
    await user.type(screen.getByLabelText('Longitude'), '77.9856');
    await user.click(screen.getByLabelText('Tiffins'));
    await user.click(screen.getByLabelText('Pure veg'));
    await user.click(screen.getByRole('button', { name: 'Create application' }));

    await waitFor(() => expect(router.state.location.pathname).toBe('/onboarding/rst_new'));
    expect(fake.bodies.create).toMatchObject({
      name: 'Sri Sai Tiffins',
      phone: '+919876543210',
      address: 'Shop 4, Main Road',
      pinCode: '509001',
      location: { lat: 16.7488, lng: 77.9856 },
      cuisineCodes: ['TIFFINS'],
      dietType: 'PURE_VEG',
    });
    expect(await screen.findByText('Application steps')).toBeInTheDocument();
    expect(screen.getByText('0 of 3 steps done')).toBeInTheDocument();
  }, 15_000);

  it('allows at most three cuisines', async () => {
    const user = userEvent.setup();
    renderAt('/onboarding/new');
    for (const name of ['South Indian', 'Biryani', 'Chinese'])
      await user.click(await screen.findByLabelText(name));
    expect(screen.getByLabelText('Tiffins')).toBeDisabled();
  });

  it('shows the review note when changes are requested (axe)', async () => {
    fake.restaurant = partnerRestaurant({
      status: 'CHANGES_REQUESTED',
      reviewNote: 'The FSSAI photo is blurred.',
    });
    renderAt('/onboarding/rst_new');
    expect(await screen.findByText('Changes needed')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Note from the rovo team' })).toBeInTheDocument();
    expect(screen.getByText('The FSSAI photo is blurred.')).toBeInTheDocument();
    await expectNoAxeViolations();
  });

  it('saves details with If-Match and shows the server field error', async () => {
    const user = userEvent.setup();
    fake.restaurant = partnerRestaurant();
    renderAt('/onboarding/rst_new/details');
    const fssai = await screen.findByLabelText('FSSAI licence number');
    await user.type(fssai, '00000000000000');
    await user.click(screen.getByRole('button', { name: 'Save details' }));
    expect(await screen.findByText('The FSSAI number has 14 digits.')).toBeInTheDocument();
    expect(fake.headers.ifMatch).toBe('"v3"');

    await user.clear(fssai);
    await user.type(fssai, '12345678901234');
    await user.click(screen.getByRole('button', { name: 'Save details' }));
    await waitFor(() =>
      expect(fake.bodies.patch).toMatchObject({ fssaiLicenseNo: '12345678901234' }),
    );
  });

  it('uploads a KYC photo with progress, then attaches it', async () => {
    const user = userEvent.setup();
    fake.restaurant = partnerRestaurant();
    renderAt('/onboarding/rst_new/documents');
    const pan = await screen.findByRole('region', { name: 'PAN card' });
    await user.type(within(pan).getByLabelText('PAN number (optional)'), 'abcde1234f');
    await user.upload(
      screen.getByTestId('file-PAN_CARD'),
      new File(['raw'], 'pan.heic', { type: 'image/heic' }),
    );

    await waitFor(() =>
      expect(fake.bodies.attach).toEqual({
        docType: 'PAN_CARD',
        fileId: 'file_9',
        docNumber: 'ABCDE1234F',
      }),
    );
    expect(fake.bodies.ticket).toEqual({
      docType: 'PAN_CARD',
      contentType: 'image/jpeg',
      sizeBytes: 2048,
      sha256: 'a'.repeat(64),
    });
    expect(await within(pan).findByText('Uploaded, waiting for review')).toBeInTheDocument();
    await expectNoAxeViolations();
  });

  it("shows the server's reason when it refuses an upload", async () => {
    const user = userEvent.setup();
    fake.restaurant = partnerRestaurant();
    fake.completeRejects = 'IMAGE_TOO_SMALL';
    renderAt('/onboarding/rst_new/documents');
    const fssai = await screen.findByRole('region', { name: 'FSSAI licence' });
    await user.upload(
      screen.getByTestId('file-FSSAI_LICENSE'),
      new File(['raw'], 'f.jpg', { type: 'image/jpeg' }),
    );
    expect(await within(fssai).findByRole('alert')).toHaveTextContent(
      'This photo is too small to read. Take a closer photo.',
    );
    expect(fake.bodies.attach).toBeUndefined();
  });

  it('lists what is missing before submit', async () => {
    fake.restaurant = partnerRestaurant();
    renderAt('/onboarding/rst_new/submit');
    expect(await screen.findByText('Before you submit, add:')).toBeInTheDocument();
    expect(screen.getByText('FSSAI licence number')).toBeInTheDocument();
    expect(screen.getByText('Photo of the PAN card')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Send code to my phone' })).toBeDisabled();
  });

  it('accepts the agreement with an OTP and submits once (axe)', async () => {
    const user = userEvent.setup();
    fake.restaurant = complete();
    fake.docs = allDocs();
    const router = renderAt('/onboarding/rst_new/submit');
    const send = await screen.findByRole('button', { name: 'Send code to my phone' });
    await user.click(send);
    expect(await screen.findByText('Tick the agreement box to continue.')).toBeInTheDocument();

    await user.click(screen.getByLabelText('I have read and accept the rovo partner agreement'));
    await user.click(send);
    expect(await screen.findByText('Agreement version 2026-11')).toBeInTheDocument();
    await expectNoAxeViolations();
    await user.type(screen.getByLabelText('Code from WhatsApp'), '123456');
    await user.click(screen.getByRole('button', { name: 'Submit application' }));

    await waitFor(() => expect(router.state.location.pathname).toBe('/onboarding/rst_new'));
    expect(fake.bodies.submit).toEqual({
      agreementVersion: '2026-11',
      otpChallengeId: 'chl_9',
      otpCode: '123456',
    });
    expect(fake.headers.idempotency).toBeTruthy();
    expect(await screen.findByText('Under review')).toBeInTheDocument();
  });

  it("shows the server's missing list on KYC_INCOMPLETE", async () => {
    const user = userEvent.setup();
    fake.restaurant = complete();
    fake.docs = allDocs();
    fake.submitProblem = problem(422, 'KYC_INCOMPLETE', { missing: ['DOC_BANK_PROOF'] });
    renderAt('/onboarding/rst_new/submit');
    await user.click(
      await screen.findByLabelText('I have read and accept the rovo partner agreement'),
    );
    await user.click(screen.getByRole('button', { name: 'Send code to my phone' }));
    await user.type(await screen.findByLabelText('Code from WhatsApp'), '123456');
    await user.click(screen.getByRole('button', { name: 'Submit application' }));
    expect(await screen.findByText('Photo of a cancelled cheque or passbook')).toBeInTheDocument();
  });
});
