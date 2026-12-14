import { useNavigate } from '@tanstack/react-router';
import { type FormEvent, useMemo, useState } from 'react';
import {
  type ApplicationInput,
  type ApplicationPatch,
  type PartnerRestaurant,
} from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';
import { Button, Checkbox, Input, PhoneInput, RadioGroup, Select, toast } from '@rovo/ui';
import {
  isValidPinCode,
  kolkataDateKey,
  normalizeIndianMobile,
  toNationalMobile,
} from '@rovo/utils';
import { SignedIn } from '../guard';
import { errorMessage, fieldMessages } from '../lib/errors';
import { useLocalName } from '../lib/names';
import { QueryState, Screen } from '../lib/screen';
import {
  isEditable,
  useApplication,
  useApplyCity,
  useCreateApplication,
  useCuisines,
  useLocalities,
  useUpdateApplication,
} from './api';

const MAX_CUISINES = 3;

interface FormState {
  name: string;
  phone: string;
  legalName: string;
  address: string;
  landmark: string;
  localityId: string;
  pinCode: string;
  lat: string;
  lng: string;
  cuisineCodes: string[];
  dietType: '' | 'PURE_VEG' | 'MIXED';
  fssaiLicenseNo: string;
  fssaiValidUntil: string;
}

function initialState(r?: PartnerRestaurant): FormState {
  return {
    name: r?.name ?? '',
    phone: (r && toNationalMobile(r.phone)) ?? '',
    legalName: r?.legalName ?? '',
    address: r?.addressLine ?? '',
    landmark: r?.landmark ?? '',
    localityId: '',
    pinCode: r?.pinCode ?? '',
    lat: r ? String(r.location.lat) : '',
    lng: r ? String(r.location.lng) : '',
    cuisineCodes: r?.cuisineCodes ?? [],
    dietType: r?.dietType ?? '',
    fssaiLicenseNo: r?.fssaiLicenseNo ?? '',
    fssaiValidUntil: r?.fssaiValidUntil ?? '',
  };
}

type Errors = Partial<Record<keyof FormState | 'coordinates', string>>;

/** Server field names to the form field that shows the message. */
function formField(field: string): keyof Errors {
  if (field.startsWith('location') || field === 'lat' || field === 'lng') return 'coordinates';
  if (field.startsWith('cuisineCodes')) return 'cuisineCodes';
  if (field === 'addressLine') return 'address';
  return field as keyof Errors;
}

function parseCoordinate(v: string, limit: number): number | null {
  if (!/^-?\d{1,3}(\.\d+)?$/.test(v.trim())) return null;
  const n = Number(v);
  return Math.abs(n) <= limit ? n : null;
}

export function NewApplicationScreen() {
  return (
    <SignedIn>
      <ApplicationForm />
    </SignedIn>
  );
}

export function EditApplicationScreen({ restaurantId }: { restaurantId: string }) {
  return (
    <SignedIn>
      <EditLoader restaurantId={restaurantId} />
    </SignedIn>
  );
}

function EditLoader({ restaurantId }: { restaurantId: string }) {
  const { t } = useTranslation('restaurant');
  const navigate = useNavigate();
  const query = useApplication(restaurantId);
  const back = () => void navigate({ to: '/onboarding/$restaurantId', params: { restaurantId } });
  if (!query.data) {
    return (
      <Screen
        title={t('onboarding.form.editTitle')}
        testId="application-details-screen"
        onBack={back}
      >
        <QueryState
          isPending={query.isPending}
          error={query.error}
          onRetry={() => void query.refetch()}
        />
      </Screen>
    );
  }
  // Keyed by version so a refetch after a conflict starts the form from the latest values.
  return <ApplicationForm key={query.data.version} restaurant={query.data} />;
}

function ApplicationForm({ restaurant }: { restaurant?: PartnerRestaurant }) {
  const { t } = useTranslation('restaurant');
  const localName = useLocalName();
  const navigate = useNavigate();
  const editing = !!restaurant;
  const city = useApplyCity(restaurant?.cityId);
  const localities = useLocalities(city.data?.id);
  const cuisines = useCuisines(city.data?.id);
  const create = useCreateApplication();
  const update = useUpdateApplication(restaurant?.id ?? '');
  const mutation = editing ? update : create;
  const [form, setForm] = useState<FormState>(() => initialState(restaurant));
  const [clientErrors, setClientErrors] = useState<Errors>({});
  const today = kolkataDateKey(Date.now());

  const set = <K extends keyof FormState>(key: K, value: FormState[K]) => {
    setForm((f) => ({ ...f, [key]: value }));
    setClientErrors((e) => ({
      ...e,
      [key]: undefined,
      ...(key === 'lat' || key === 'lng' || key === 'localityId' ? { coordinates: undefined } : {}),
    }));
  };

  const serverErrors = useMemo(() => {
    const out: Errors = {};
    for (const [field, message] of Object.entries(
      fieldMessages(mutation.error, t, 'onboarding.fieldErrors'),
    ))
      out[formField(field)] ??= message;
    return out;
  }, [mutation.error, t]);
  const errors: Errors = {
    ...serverErrors,
    ...Object.fromEntries(Object.entries(clientErrors).filter(([, v]) => v)),
  };
  const generalError =
    mutation.error && Object.keys(serverErrors).length === 0
      ? errorMessage(mutation.error, t)
      : null;

  const back = () =>
    restaurant
      ? void navigate({ to: '/onboarding/$restaurantId', params: { restaurantId: restaurant.id } })
      : void navigate({ to: '/onboarding' });

  if (restaurant && !isEditable(restaurant.status)) {
    return (
      <Screen
        title={t('onboarding.form.editTitle')}
        testId="application-details-screen"
        onBack={back}
      >
        <p role="status" className="text-fg">
          {t('onboarding.notEditable', { status: t(`onboarding.status.${restaurant.status}`) })}
        </p>
      </Screen>
    );
  }

  const fe = (code: string) => t(`onboarding.fieldErrors.${code}`);

  function resolveLocation(): { lat: number; lng: number } | 'keep' | null {
    if (form.lat.trim() || form.lng.trim()) {
      const lat = parseCoordinate(form.lat, 90);
      const lng = parseCoordinate(form.lng, 180);
      return lat === null || lng === null ? null : { lat, lng };
    }
    const centroid = localities.data?.find((l) => l.id === form.localityId)?.centroid;
    if (centroid) return { lat: centroid.lat, lng: centroid.lng };
    return editing ? 'keep' : null;
  }

  function validate(): Errors {
    const e: Errors = {};
    const name = form.name.trim();
    if (!name) e.name = fe('REQUIRED');
    else if (name.length < 2 || name.length > 80) e.name = fe('OUT_OF_RANGE');
    if (!form.phone) e.phone = fe('REQUIRED');
    else if (!normalizeIndianMobile(form.phone)) e.phone = fe('INVALID_PHONE');
    const address = form.address.trim();
    if (!address) e.address = fe('REQUIRED');
    else if (address.length < 5 || address.length > 200) e.address = fe('OUT_OF_RANGE');
    if (!isValidPinCode(form.pinCode))
      e.pinCode = fe(form.pinCode ? 'INVALID_PIN_CODE' : 'REQUIRED');
    if (form.cuisineCodes.length === 0) e.cuisineCodes = fe('REQUIRED');
    if (!form.dietType) e.dietType = fe('REQUIRED');
    if (form.fssaiLicenseNo && !/^\d{14}$/.test(form.fssaiLicenseNo))
      e.fssaiLicenseNo = fe('INVALID_FSSAI');
    if (form.fssaiValidUntil && form.fssaiValidUntil <= today) e.fssaiValidUntil = fe('EXPIRED');
    const location = resolveLocation();
    if (location === null) {
      if (form.lat.trim() || form.lng.trim()) e.coordinates = fe('INVALID_LOCATION');
      else e.localityId = fe('REQUIRED');
    }
    return e;
  }

  function onSubmit(event: FormEvent) {
    event.preventDefault();
    const e = validate();
    setClientErrors(e);
    if (Object.keys(e).length > 0) {
      // Move focus to the first invalid field so keyboard and screen-reader users land on it.
      requestAnimationFrame(() =>
        document.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus(),
      );
      return;
    }
    const location = resolveLocation();
    const common = {
      name: form.name.trim(),
      phone: normalizeIndianMobile(form.phone)!,
      address: form.address.trim(),
      pinCode: form.pinCode,
      cuisineCodes: form.cuisineCodes,
      dietType: form.dietType as 'PURE_VEG' | 'MIXED',
      legalName: form.legalName.trim() || null,
      landmark: form.landmark.trim() || null,
      fssaiLicenseNo: form.fssaiLicenseNo || null,
      fssaiValidUntil: form.fssaiValidUntil || null,
    };
    if (restaurant) {
      const patch: ApplicationPatch = {
        ...common,
        ...(location && location !== 'keep' ? { location } : {}),
      };
      update.mutate(
        { version: restaurant.version, patch },
        {
          onSuccess: (r) => {
            toast({ title: t('onboarding.form.saved'), tone: 'success' });
            void navigate({ to: '/onboarding/$restaurantId', params: { restaurantId: r.id } });
          },
        },
      );
      return;
    }
    if (!location || location === 'keep') return;
    const body: ApplicationInput = { ...common, location, localityId: form.localityId || null };
    create.mutate(body, {
      onSuccess: (created) => {
        toast({
          title: t('onboarding.form.created'),
          description: created.outsideServiceArea ? t('onboarding.outsideArea') : undefined,
          tone: 'success',
        });
        void navigate({
          to: '/onboarding/$restaurantId',
          params: { restaurantId: created.restaurantId },
        });
      },
    });
  }

  const cuisineError = errors.cuisineCodes;
  const title = editing ? t('onboarding.form.editTitle') : t('onboarding.form.createTitle');
  return (
    <Screen
      title={title}
      testId={editing ? 'application-details-screen' : 'application-new-screen'}
      onBack={back}
    >
      <form noValidate onSubmit={onSubmit} className="flex flex-col gap-5">
        {generalError && (
          <p role="alert" className="rounded-md bg-danger-bg p-3 font-medium text-danger">
            {generalError}
          </p>
        )}
        {(localities.isError || cuisines.isError || city.isError) && (
          <p role="alert" className="rounded-md bg-danger-bg p-3 font-medium text-danger">
            {t('onboarding.form.loadFailed')}
          </p>
        )}
        <Input
          label={t('onboarding.form.name')}
          hint={t('onboarding.form.nameHint')}
          error={errors.name}
          value={form.name}
          onChange={(e) => set('name', e.target.value)}
          maxLength={80}
          autoComplete="organization"
          required
        />
        <PhoneInput
          label={t('onboarding.form.phone')}
          hint={t('onboarding.form.phoneHint')}
          error={errors.phone}
          value={form.phone}
          onValueChange={(v) => set('phone', v)}
          required
        />
        <Input
          label={t('onboarding.form.legalName')}
          error={errors.legalName}
          value={form.legalName}
          onChange={(e) => set('legalName', e.target.value)}
          maxLength={120}
        />
        <Input
          label={t('onboarding.form.address')}
          error={errors.address}
          value={form.address}
          onChange={(e) => set('address', e.target.value)}
          maxLength={200}
          autoComplete="street-address"
          required
        />
        <Input
          label={t('onboarding.form.landmark')}
          hint={t('onboarding.form.landmarkHint')}
          error={errors.landmark}
          value={form.landmark}
          onChange={(e) => set('landmark', e.target.value)}
          maxLength={100}
        />
        <Select
          label={t('onboarding.form.locality')}
          placeholder={t('onboarding.form.localityPlaceholder')}
          hint={t('onboarding.form.locationHint')}
          error={errors.localityId}
          value={form.localityId || undefined}
          onValueChange={(v) => {
            set('localityId', v);
            const pins = localities.data?.find((l) => l.id === v)?.pinCodes;
            if (pins?.length === 1 && !form.pinCode) set('pinCode', pins[0]!);
          }}
          options={(localities.data ?? []).map((l) => ({
            value: l.id,
            label: localName(l.name, l.nameI18n),
          }))}
        />
        <Input
          label={t('onboarding.form.pinCode')}
          error={errors.pinCode}
          value={form.pinCode}
          onChange={(e) => set('pinCode', e.target.value.replace(/\D/g, '').slice(0, 6))}
          inputMode="numeric"
          autoComplete="postal-code"
          required
        />
        <fieldset className="flex flex-col gap-2" aria-describedby="coordinates-hint">
          <legend className="mb-1 text-sm font-semibold text-fg">
            {t('onboarding.form.coordinates')}
          </legend>
          <p id="coordinates-hint" className="text-sm text-fg-muted">
            {t('onboarding.form.coordinatesHint')}
          </p>
          <div className="grid grid-cols-2 gap-3">
            <Input
              label={t('onboarding.form.lat')}
              value={form.lat}
              onChange={(e) => set('lat', e.target.value)}
              inputMode="decimal"
              aria-invalid={errors.coordinates ? true : undefined}
            />
            <Input
              label={t('onboarding.form.lng')}
              value={form.lng}
              onChange={(e) => set('lng', e.target.value)}
              inputMode="decimal"
              aria-invalid={errors.coordinates ? true : undefined}
            />
          </div>
          {errors.coordinates && (
            <p role="alert" className="text-sm font-medium text-danger">
              {errors.coordinates}
            </p>
          )}
        </fieldset>
        <fieldset
          className="flex flex-col gap-1"
          aria-describedby={cuisineError ? 'cuisines-hint cuisines-error' : 'cuisines-hint'}
        >
          <legend className="mb-1 text-sm font-semibold text-fg">
            {t('onboarding.form.cuisines')}
          </legend>
          <p id="cuisines-hint" className="text-sm text-fg-muted">
            {t('onboarding.form.cuisinesHint')}
          </p>
          <div className="grid grid-cols-1 gap-x-4 sm:grid-cols-2">
            {(cuisines.data ?? []).map((c) => {
              const checked = form.cuisineCodes.includes(c.code);
              return (
                <Checkbox
                  key={c.code}
                  label={localName(c.name, c.nameI18n)}
                  checked={checked}
                  disabled={!checked && form.cuisineCodes.length >= MAX_CUISINES}
                  onCheckedChange={(on) =>
                    set(
                      'cuisineCodes',
                      on
                        ? [...form.cuisineCodes, c.code]
                        : form.cuisineCodes.filter((x) => x !== c.code),
                    )
                  }
                />
              );
            })}
          </div>
          {cuisineError && (
            <p id="cuisines-error" role="alert" className="text-sm font-medium text-danger">
              {cuisineError}
            </p>
          )}
        </fieldset>
        <div className="flex flex-col gap-1">
          <RadioGroup
            label={t('onboarding.form.dietType')}
            value={form.dietType || undefined}
            onValueChange={(v) => set('dietType', v as FormState['dietType'])}
            options={[
              { value: 'PURE_VEG', label: t('onboarding.form.diet.PURE_VEG') },
              { value: 'MIXED', label: t('onboarding.form.diet.MIXED') },
            ]}
          />
          {errors.dietType && (
            <p role="alert" className="text-sm font-medium text-danger">
              {errors.dietType}
            </p>
          )}
        </div>
        <Input
          label={t('onboarding.form.fssaiNo')}
          hint={t('onboarding.form.fssaiNoHint')}
          error={errors.fssaiLicenseNo}
          value={form.fssaiLicenseNo}
          onChange={(e) => set('fssaiLicenseNo', e.target.value.replace(/\D/g, '').slice(0, 14))}
          inputMode="numeric"
        />
        <Input
          type="date"
          label={t('onboarding.form.fssaiValidUntil')}
          error={errors.fssaiValidUntil}
          value={form.fssaiValidUntil}
          min={today}
          onChange={(e) => set('fssaiValidUntil', e.target.value)}
        />
        <Button type="submit" size="lg" loading={mutation.isPending}>
          {editing ? t('onboarding.form.save') : t('onboarding.form.create')}
        </Button>
      </form>
    </Screen>
  );
}
