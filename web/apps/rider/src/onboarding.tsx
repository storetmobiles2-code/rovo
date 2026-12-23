import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useNavigate } from '@tanstack/react-router';
import { CircleUserRound } from 'lucide-react';
import { type FormEvent, useMemo, useState } from 'react';
import {
  type City,
  qk,
  type RiderApplicationInput,
  type RiderProfile,
  unwrap,
  type VehicleType,
} from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';
import { useTranslation } from '@rovo/i18n';
import { readRuntimeConfig } from '@rovo/shell';
import {
  Badge,
  type BadgeTone,
  Button,
  Card,
  Checkbox,
  ErrorState,
  Field,
  Input,
  inputClass,
  PhoneInput,
  SkeletonList,
} from '@rovo/ui';
import { normalizeIndianMobile, toNationalMobile } from '@rovo/utils';
import {
  documentsReady,
  useApply,
  useRiderDocuments,
  useRiderMe,
  useSubmitApplication,
} from './api';
import { DocumentList } from './documents';
import { SignedIn } from './guard';
import { errorMessage, fieldMessages } from './lib/errors';
import { Screen } from './lib/screen';

const VEHICLES: VehicleType[] = ['MOTORCYCLE', 'SCOOTER', 'EV_SCOOTER', 'BICYCLE', 'EV_CYCLE'];
const PEDAL = new Set<VehicleType>(['BICYCLE', 'EV_CYCLE']);
const GENDERS = ['FEMALE', 'MALE', 'TRANSGENDER', 'UNDISCLOSED'] as const;
type Gender = (typeof GENDERS)[number];
const EDITABLE = new Set(['APPLIED', 'CHANGES_REQUESTED']);

const TONE: Record<RiderProfile['status'], BadgeTone> = {
  APPLIED: 'neutral',
  UNDER_REVIEW: 'info',
  CHANGES_REQUESTED: 'warning',
  ACTIVE: 'success',
  SUSPENDED: 'danger',
  REJECTED: 'danger',
  OFFBOARDED: 'neutral',
};

export function OnboardingRoute() {
  return (
    <SignedIn>
      <OnboardingScreen />
    </SignedIn>
  );
}

function OnboardingScreen() {
  const { t } = useTranslation('rider');
  const me = useRiderMe();
  const [editing, setEditing] = useState(false);
  return (
    <Screen
      title={t('screens.onboarding.title')}
      testId="onboarding-screen"
      actions={
        <Link
          to="/settings"
          aria-label={t('screens.settings.title')}
          className="flex size-11 items-center justify-center rounded-full text-fg hover:bg-surface-muted"
          data-testid="open-settings"
        >
          <CircleUserRound aria-hidden className="size-6" />
        </Link>
      }
    >
      {me.isPending ? (
        <SkeletonList rows={5} />
      ) : me.isError ? (
        <ErrorState error={me.error} onRetry={() => void me.refetch()} />
      ) : !me.data || editing ? (
        <ApplicationForm rider={me.data ?? undefined} onSaved={() => setEditing(false)} />
      ) : (
        <Status rider={me.data} onEdit={() => setEditing(true)} />
      )}
    </Screen>
  );
}

function Status({ rider: r, onEdit }: { rider: RiderProfile; onEdit: () => void }) {
  const { t } = useTranslation('rider');
  const submit = useSubmitApplication();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const editable = EDITABLE.has(r.status);
  const showDocs = editable || r.status === 'UNDER_REVIEW';
  const docs = useRiderDocuments(showDocs);
  const ready = documentsReady(docs.data);
  return (
    <>
      <Card as="section" aria-labelledby="status-heading" className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <h2 id="status-heading" className="text-lg font-semibold text-fg">
            {t('onboarding.statusHeading')}
          </h2>
          <Badge tone={TONE[r.status]}>{t(`onboarding.status.${r.status}`)}</Badge>
        </div>
        <p className="text-fg">{t(`onboarding.statusBody.${r.status}`)}</p>
        {r.statusReason && (
          <p className="whitespace-pre-line text-fg">
            <span className="font-semibold">{t('onboarding.reason')} </span>
            {r.statusReason}
          </p>
        )}
      </Card>
      {showDocs &&
        (docs.data ? (
          <DocumentList docs={docs.data} editable={editable} />
        ) : docs.isError ? (
          <ErrorState error={docs.error} onRetry={() => void docs.refetch()} />
        ) : (
          <SkeletonList rows={3} />
        ))}
      {editable && (
        <div className="flex flex-col gap-2">
          {docs.data && !ready && <p className="text-fg-muted">{t('onboarding.docs.needAll')}</p>}
          {submit.error && (
            <p role="alert" className="font-medium text-danger">
              {errorMessage(submit.error, t)}
            </p>
          )}
          <Button
            size="lg"
            loading={submit.isPending}
            disabled={!ready}
            onClick={() => submit.mutate()}
          >
            {t('onboarding.submit')}
          </Button>
          <Button variant="secondary" onClick={onEdit}>
            {t('onboarding.edit')}
          </Button>
        </div>
      )}
      {r.status === 'ACTIVE' && (
        <Button
          size="lg"
          onClick={() => {
            // Approval grants the rider role; reload the session so the delivery screens admit us.
            void queryClient
              .invalidateQueries({ queryKey: qk.me() })
              .then(() => navigate({ to: '/' }));
          }}
        >
          {t('onboarding.start')}
        </Button>
      )}
    </>
  );
}

interface FormState {
  vehicleType: VehicleType;
  vehicleRegNo: string;
  legalName: string;
  dateOfBirth: string;
  gender: Gender | '';
  residentialState: string;
  residentialDistrict: string;
  portalWorkerId: string;
  contactName: string;
  contactPhone: string;
  adult: boolean;
}

type Errors = Partial<Record<keyof FormState, string>>;

const FIELD_MAP: Record<string, keyof FormState> = {
  vehicleType: 'vehicleType',
  vehicleRegNo: 'vehicleRegNo',
  'gigRegistration.legalName': 'legalName',
  'gigRegistration.dateOfBirth': 'dateOfBirth',
  'gigRegistration.gender': 'gender',
  'gigRegistration.residentialState': 'residentialState',
  'gigRegistration.residentialDistrict': 'residentialDistrict',
  'gigRegistration.portalWorkerId': 'portalWorkerId',
  'emergencyContact.name': 'contactName',
  'emergencyContact.phone': 'contactPhone',
  adultDeclaration: 'adult',
};

function initial(r?: RiderProfile): FormState {
  return {
    vehicleType: r?.vehicleType ?? 'MOTORCYCLE',
    vehicleRegNo: r?.vehicleRegNo ?? '',
    legalName: r?.legalName ?? '',
    dateOfBirth: r?.dateOfBirth ?? '',
    gender: (GENDERS as readonly string[]).includes(r?.gender ?? '') ? (r?.gender as Gender) : '',
    residentialState: r?.residentialState ?? 'Telangana',
    residentialDistrict: r?.residentialDistrict ?? '',
    portalWorkerId: '',
    contactName: r?.emergencyContact.name ?? '',
    contactPhone: r ? (toNationalMobile(r.emergencyContact.phone) ?? '') : '',
    adult: false,
  };
}

/** The city partners apply in: the deploy's default city, else the first live one. */
function useApplyCity(cityId?: string) {
  const { api } = useApiClient();
  return useQuery<City[], unknown, City | undefined>({
    queryKey: qk.geo.cities(),
    queryFn: () => unwrap(api.GET('/public/cities')),
    staleTime: 60 * 60_000,
    select: (cities) =>
      cities.find((c) => c.id === cityId) ??
      cities.find((c) => c.code === readRuntimeConfig().cityDefault) ??
      cities.find((c) => c.status === 'LIVE') ??
      cities[0],
  });
}

function ApplicationForm({ rider, onSaved }: { rider?: RiderProfile; onSaved: () => void }) {
  const { t } = useTranslation('rider');
  const city = useApplyCity(rider?.cityId);
  const apply = useApply();
  const [form, setForm] = useState<FormState>(() => initial(rider));
  const [clientErrors, setClientErrors] = useState<Errors>({});
  const set = <K extends keyof FormState>(key: K, value: FormState[K]) => {
    setForm((f) => ({ ...f, [key]: value }));
    setClientErrors((e) => ({ ...e, [key]: undefined }));
  };
  const serverErrors = useMemo(() => {
    const out: Errors = {};
    for (const [field, message] of Object.entries(
      fieldMessages(apply.error, t, 'onboarding.fieldErrors'),
    )) {
      const key = FIELD_MAP[field];
      if (key) out[key] ??= message;
    }
    return out;
  }, [apply.error, t]);
  const errors: Errors = {
    ...serverErrors,
    ...Object.fromEntries(Object.entries(clientErrors).filter(([, v]) => v)),
  };
  const general =
    apply.error && Object.keys(serverErrors).length === 0 ? errorMessage(apply.error, t) : null;
  const motor = !PEDAL.has(form.vehicleType);
  const fe = (code: string) => t(`onboarding.fieldErrors.${code}`);

  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    const next: Errors = {};
    const need = (k: keyof FormState, v: string, min = 2) => {
      if (!v.trim()) next[k] = fe('REQUIRED');
      else if (v.trim().length < min) next[k] = fe('OUT_OF_RANGE');
    };
    if (motor) need('vehicleRegNo', form.vehicleRegNo, 4);
    need('legalName', form.legalName);
    if (!form.dateOfBirth) next.dateOfBirth = fe('REQUIRED');
    if (!form.gender) next.gender = fe('REQUIRED');
    need('residentialState', form.residentialState);
    need('residentialDistrict', form.residentialDistrict);
    need('contactName', form.contactName);
    const phone = normalizeIndianMobile(form.contactPhone);
    if (!phone) next.contactPhone = fe('INVALID_FORMAT');
    if (!form.adult) next.adult = fe('REQUIRED');
    setClientErrors(next);
    if (Object.values(next).some(Boolean) || !phone || !form.gender || !city.data) return;
    const body: RiderApplicationInput = {
      cityId: city.data.id,
      vehicleType: form.vehicleType,
      vehicleRegNo: motor ? form.vehicleRegNo.trim() : null,
      emergencyContact: { name: form.contactName.trim(), phone },
      adultDeclaration: true,
      gigRegistration: {
        legalName: form.legalName.trim(),
        dateOfBirth: form.dateOfBirth,
        gender: form.gender,
        residentialState: form.residentialState.trim(),
        residentialDistrict: form.residentialDistrict.trim(),
        portalWorkerId: form.portalWorkerId.trim() || null,
      },
    };
    apply.mutate(body, { onSuccess: onSaved });
  };

  return (
    <form
      noValidate
      onSubmit={onSubmit}
      className="flex flex-col gap-4"
      aria-labelledby="form-heading"
    >
      <div>
        <h2 id="form-heading" className="text-lg font-semibold text-fg">
          {t('onboarding.formHeading')}
        </h2>
        <p className="text-fg-muted">{t('onboarding.formIntro')}</p>
      </div>
      <Field label={t('onboarding.vehicleType')} error={errors.vehicleType}>
        {(field) => (
          <select
            {...field}
            className={inputClass}
            value={form.vehicleType}
            onChange={(e) => set('vehicleType', e.target.value as VehicleType)}
          >
            {VEHICLES.map((v) => (
              <option key={v} value={v}>
                {t(`vehicleType.${v}`)}
              </option>
            ))}
          </select>
        )}
      </Field>
      {motor && (
        <Input
          label={t('onboarding.vehicleRegNo')}
          hint={t('onboarding.vehicleRegNoHint')}
          value={form.vehicleRegNo}
          autoCapitalize="characters"
          error={errors.vehicleRegNo}
          onChange={(e) => set('vehicleRegNo', e.target.value)}
        />
      )}
      <Input
        label={t('onboarding.legalName')}
        hint={t('onboarding.legalNameHint')}
        value={form.legalName}
        autoComplete="name"
        error={errors.legalName}
        onChange={(e) => set('legalName', e.target.value)}
      />
      <Input
        label={t('onboarding.dateOfBirth')}
        type="date"
        value={form.dateOfBirth}
        error={errors.dateOfBirth}
        onChange={(e) => set('dateOfBirth', e.target.value)}
      />
      <Field label={t('onboarding.gender')} error={errors.gender}>
        {(field) => (
          <select
            {...field}
            className={inputClass}
            value={form.gender}
            onChange={(e) => set('gender', e.target.value as Gender | '')}
          >
            <option value="">{t('onboarding.choose')}</option>
            {GENDERS.map((g) => (
              <option key={g} value={g}>
                {t(`onboarding.genders.${g}`)}
              </option>
            ))}
          </select>
        )}
      </Field>
      <Input
        label={t('onboarding.residentialState')}
        value={form.residentialState}
        error={errors.residentialState}
        onChange={(e) => set('residentialState', e.target.value)}
      />
      <Input
        label={t('onboarding.residentialDistrict')}
        value={form.residentialDistrict}
        error={errors.residentialDistrict}
        onChange={(e) => set('residentialDistrict', e.target.value)}
      />
      <Input
        label={t('onboarding.portalWorkerId')}
        hint={t('onboarding.portalWorkerIdHint')}
        value={form.portalWorkerId}
        error={errors.portalWorkerId}
        onChange={(e) => set('portalWorkerId', e.target.value)}
      />
      <fieldset className="flex flex-col gap-3">
        <legend className="mb-1 font-semibold text-fg">{t('onboarding.emergency')}</legend>
        <Input
          label={t('onboarding.contactName')}
          value={form.contactName}
          error={errors.contactName}
          onChange={(e) => set('contactName', e.target.value)}
        />
        <PhoneInput
          label={t('onboarding.contactPhone')}
          value={form.contactPhone}
          error={errors.contactPhone}
          onValueChange={(v) => set('contactPhone', v)}
        />
      </fieldset>
      <div className="flex flex-col gap-1">
        <Checkbox
          label={t('onboarding.adult')}
          checked={form.adult}
          onCheckedChange={(c) => set('adult', c)}
        />
        {errors.adult && (
          <p role="alert" className="text-sm font-medium text-danger">
            {errors.adult}
          </p>
        )}
      </div>
      {general && (
        <p role="alert" className="font-medium text-danger">
          {general}
        </p>
      )}
      <Button type="submit" size="lg" loading={apply.isPending} disabled={!city.data}>
        {t('onboarding.save')}
      </Button>
    </form>
  );
}
