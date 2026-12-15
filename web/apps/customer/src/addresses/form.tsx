import { useNavigate, useParams, useSearch } from '@tanstack/react-router';
import { Crosshair, MapPin } from 'lucide-react';
import { type FormEvent, useCallback, useEffect, useMemo, useState } from 'react';
import type { Address, AddressInput, ApiError } from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';
import {
  Button,
  Card,
  Checkbox,
  EmptyState,
  Input,
  PhoneInput,
  RadioGroup,
  Select,
} from '@rovo/ui';
import { safeRedirect } from '@rovo/utils';
import { Protected } from '../guard';
import { useLocalName } from '../lib/names';
import { QueryState, Screen } from '../lib/screen';
import {
  currentPosition,
  type GeoFailure,
  orderableCities,
  useCities,
  useLocalities,
} from '../location/api';
import { useDeliveryLocation } from '../location/store';
import { useAddresses, useSaveAddress } from './api';
import { usePinArea } from './map-config';
import { PinMap } from './pin-map';
import { pickedAddressStore } from './store';

/** Select value for "my area is not in the list" (CUS-ADDR-002: free text instead). */
const OTHER_AREA = 'other';

interface Pin {
  lat: number;
  lng: number;
  accuracyM?: number;
  /** Where the pin came from, for the customer: their saved place or "current location".
   * Absent when they placed it on the map. */
  from?: string;
}

interface FormState {
  label: Address['label'];
  labelCustom: string;
  houseNo: string;
  buildingStreet: string;
  locality: string;
  areaText: string;
  landmark: string;
  pinCode: string;
  deliveryInstructions: string;
  contactName: string;
  contactPhone: string;
  isDefault: boolean;
}

type Errors = Partial<Record<keyof FormState | 'location', string>>;

function initialState(a?: Address): FormState {
  return {
    label: a?.label ?? 'HOME',
    labelCustom: a?.labelCustom ?? '',
    houseNo: a?.houseNo ?? '',
    buildingStreet: a?.buildingStreet ?? '',
    locality: a?.localityId ?? (a?.areaText ? OTHER_AREA : ''),
    areaText: a?.areaText ?? '',
    landmark: a?.landmark ?? '',
    pinCode: a?.pinCode ?? '',
    deliveryInstructions: a?.deliveryInstructions ?? '',
    contactName: a?.contactName ?? '',
    contactPhone: a?.contactPhone?.replace(/^\+91/, '') ?? '',
    isDefault: a?.isDefault ?? false,
  };
}

/** Add a delivery address (CUS-ADDR-002). */
export function AddressNewScreen() {
  return (
    <Protected>
      <AddressForm />
    </Protected>
  );
}

/** Edit a saved address; orders already placed keep the old one. */
export function AddressEditScreen() {
  return (
    <Protected>
      <AddressEditBody />
    </Protected>
  );
}

function AddressEditBody() {
  const { t } = useTranslation('customer');
  const { addressId } = useParams({ from: '/account/addresses/$addressId' });
  const addresses = useAddresses();
  const address = addresses.data?.find((a) => a.id === addressId);
  if (addresses.isPending || addresses.isError) {
    return (
      <Screen title={t('screens.addressEdit.title')} testId="address-edit-screen">
        <QueryState
          isPending={addresses.isPending}
          error={addresses.error}
          onRetry={() => void addresses.refetch()}
        />
      </Screen>
    );
  }
  if (!address) {
    return (
      <Screen title={t('screens.addressEdit.title')} testId="address-edit-screen">
        <EmptyState icon={<MapPin aria-hidden />} title={t('addresses.notFound')} />
      </Screen>
    );
  }
  return <AddressForm address={address} />;
}

function AddressForm({ address }: { address?: Address }) {
  const { t } = useTranslation('customer');
  const navigate = useNavigate();
  const { redirect } = useSearch({ strict: false }) as { redirect?: string };
  const loc = useDeliveryLocation();
  const localName = useLocalName();
  const cities = useCities();
  const cityId = loc?.cityId ?? orderableCities(cities.data)[0]?.id;
  const localities = useLocalities(cityId, '');
  const save = useSaveAddress(address?.id);
  const [form, setForm] = useState<FormState>(() => {
    const s = initialState(address);
    if (!address && loc?.localityId) s.locality = loc.localityId;
    return s;
  });
  const [pin, setPin] = useState<Pin | null>(() =>
    address
      ? { ...address.location, from: t('addresses.pinSaved') }
      : loc
        ? { lat: loc.lat, lng: loc.lng, from: loc.label }
        : null,
  );
  const [errors, setErrors] = useState<Errors>({});
  const [locating, setLocating] = useState(false);
  const area = usePinArea(pin);
  const outside = area.data?.status === 'OUTSIDE_SERVICE_AREA';
  const guess = area.data?.localityGuess ?? null;
  const guessed = guess ? localities.data?.find((l) => l.id === guess.id) : undefined;
  const areaName = guess ? (guessed ? localName(guessed.name, guessed.nameI18n) : guess.name) : '';

  // The map starts at the pin, else the chosen area, else the city (C-12). A starting point
  // that is not a pin is never saved: the customer has to move the map or use their location.
  const chosenArea = localities.data?.find((l) => l.id === form.locality);
  const city = cities.data?.find((c) => c.id === cityId);
  const mapCenter = pin ?? chosenArea?.centroid ?? city?.centroid ?? null;

  const movePin = useCallback((p: { lat: number; lng: number }) => {
    setPin(p);
    setErrors((e) => ({ ...e, location: undefined }));
  }, []);

  // Fill the area from the pin when the customer hasn't picked one yet.
  useEffect(() => {
    if (!guessed) return;
    setForm((f) =>
      f.locality
        ? f
        : { ...f, locality: guessed.id, pinCode: f.pinCode || (guessed.pinCodes?.[0] ?? '') },
    );
  }, [guessed]);
  const [geoError, setGeoError] = useState<GeoFailure | null>(null);

  const areaOptions = useMemo(
    () => [
      ...(localities.data ?? []).map((l) => ({
        value: l.id,
        label: localName(l.name, l.nameI18n),
      })),
      { value: OTHER_AREA, label: t('addresses.otherArea') },
    ],
    [localities.data, localName, t],
  );

  const set = <K extends keyof FormState>(k: K, v: FormState[K]) =>
    setForm((f) => ({ ...f, [k]: v }));

  function chooseArea(value: string) {
    setForm((f) => {
      const l = localities.data?.find((x) => x.id === value);
      return { ...f, locality: value, pinCode: f.pinCode || (l?.pinCodes?.[0] ?? '') };
    });
  }

  async function locateMe() {
    setGeoError(null);
    setLocating(true);
    try {
      const p = await currentPosition();
      setPin({ ...p, from: t('location.current') });
      setErrors((e) => ({ ...e, location: undefined }));
    } catch (e) {
      setGeoError(typeof e === 'string' ? (e as GeoFailure) : 'unavailable');
    } finally {
      setLocating(false);
    }
  }

  function check(): Errors {
    const e: Errors = {};
    const need = (k: keyof FormState, ok: boolean, code = 'REQUIRED') => {
      if (!ok) e[k] = t(`addresses.fieldError.${code}`);
    };
    need('houseNo', form.houseNo.trim().length > 0);
    need('landmark', form.landmark.trim().length > 0);
    if (form.landmark.trim().length > 0)
      need('landmark', form.landmark.trim().length >= 3, 'TOO_SHORT');
    need('pinCode', /^[1-9][0-9]{5}$/.test(form.pinCode.trim()), 'INVALID_FORMAT');
    if (form.locality === OTHER_AREA) need('areaText', form.areaText.trim().length > 0);
    if (form.contactPhone)
      need('contactPhone', /^[6-9][0-9]{9}$/.test(form.contactPhone), 'INVALID_FORMAT');
    if (!pin) e.location = t('addresses.fieldError.PIN_REQUIRED');
    else if (outside) e.location = t('addresses.areaOutside');
    return e;
  }

  function serverErrors(err: ApiError): Errors | null {
    if (err.code === 'OUTSIDE_SERVICE_AREA') return { location: t('errors:OUTSIDE_SERVICE_AREA') };
    if (err.fieldErrors.length === 0) return null;
    const e: Errors = {};
    for (const f of err.fieldErrors) {
      const k = (f.field === 'localityId' ? 'locality' : f.field) as keyof Errors;
      e[k] = t([`addresses.fieldError.${f.code}`, 'addresses.fieldError.INVALID_VALUE']);
    }
    return e;
  }

  function submit(ev: FormEvent) {
    ev.preventDefault();
    const e = check();
    setErrors(e);
    if (Object.keys(e).length > 0 || !pin) return;
    const text = (s: string) => s.trim() || null;
    const body: AddressInput = {
      label: form.label,
      labelCustom: form.label === 'OTHER' ? text(form.labelCustom) : null,
      houseNo: form.houseNo.trim(),
      buildingStreet: text(form.buildingStreet),
      localityId: form.locality && form.locality !== OTHER_AREA ? form.locality : null,
      areaText: form.locality === OTHER_AREA ? text(form.areaText) : null,
      landmark: form.landmark.trim(),
      pinCode: form.pinCode.trim(),
      location: { lat: pin.lat, lng: pin.lng },
      locationAccuracyM: pin.accuracyM ?? null,
      contactName: text(form.contactName),
      contactPhone: form.contactPhone ? `+91${form.contactPhone}` : null,
      deliveryInstructions: text(form.deliveryInstructions),
      isDefault: form.isDefault,
    };
    save.mutate(body, {
      onSuccess: (saved) => {
        if (redirect) {
          pickedAddressStore.set(saved.id);
          void navigate({ to: safeRedirect(redirect, '/account/addresses'), replace: true });
        } else {
          void navigate({ to: '/account/addresses', replace: true });
        }
      },
      onError: (err) => {
        const mapped = serverErrors(err);
        if (mapped) setErrors(mapped);
      },
    });
  }

  const formError =
    save.error && !serverErrors(save.error)
      ? t([`errors:${save.error.code}`, 'errors:generic'])
      : null;

  return (
    <Screen
      title={address ? t('screens.addressEdit.title') : t('screens.addressNew.title')}
      testId={address ? 'address-edit-screen' : 'address-new-screen'}
      onBack={() => void navigate({ to: '/account/addresses', search: { redirect } })}
    >
      <form className="flex flex-col gap-4" onSubmit={submit} noValidate>
        <Card as="section" aria-labelledby="pin-h" className="flex flex-col gap-2">
          <h2 id="pin-h" className="font-semibold">
            {t('addresses.pinHeading')}
          </h2>
          {mapCenter && <PinMap center={mapCenter} onMove={movePin} />}
          <p className="text-sm text-fg-muted" data-testid="address-pin">
            {!pin
              ? t('addresses.pinNone')
              : pin.from
                ? t('addresses.pinFrom', { place: pin.from })
                : t('addresses.pinMoved')}
          </p>
          {pin && area.data && !outside && guess && (
            <p className="text-sm" data-testid="address-area">
              {t('addresses.areaFromPin', { name: areaName })}
            </p>
          )}
          {pin && outside && !errors.location && (
            <p role="alert" className="text-sm text-danger" data-testid="address-area-outside">
              {t('addresses.areaOutside')}
            </p>
          )}
          <Button
            variant="secondary"
            size="sm"
            className="self-start"
            onClick={() => void locateMe()}
            loading={locating}
            leadingIcon={<Crosshair aria-hidden className="size-4" />}
          >
            {t('addresses.useGps')}
          </Button>
          {geoError && (
            <p role="alert" className="text-sm text-danger">
              {t(`location.gpsError.${geoError}`)}
            </p>
          )}
          {errors.location && (
            <p role="alert" className="text-sm text-danger" data-testid="address-pin-error">
              {errors.location}
            </p>
          )}
        </Card>

        <RadioGroup
          label={t('addresses.labelHeading')}
          orientation="horizontal"
          value={form.label}
          onValueChange={(v) => set('label', v as Address['label'])}
          options={(['HOME', 'WORK', 'OTHER'] as const).map((v) => ({
            value: v,
            label: t(`addresses.label.${v}`),
          }))}
        />
        {form.label === 'OTHER' && (
          <Input
            label={t('addresses.labelCustom')}
            value={form.labelCustom}
            maxLength={30}
            onChange={(e) => set('labelCustom', e.target.value)}
          />
        )}
        <Input
          label={t('addresses.houseNo')}
          value={form.houseNo}
          maxLength={100}
          required
          error={errors.houseNo}
          onChange={(e) => set('houseNo', e.target.value)}
          autoComplete="address-line1"
        />
        <Input
          label={t('addresses.buildingStreet')}
          hint={t('addresses.optional')}
          value={form.buildingStreet}
          maxLength={150}
          error={errors.buildingStreet}
          onChange={(e) => set('buildingStreet', e.target.value)}
          autoComplete="address-line2"
        />
        <Select
          label={t('addresses.area')}
          value={form.locality}
          onValueChange={chooseArea}
          placeholder={t('addresses.areaPlaceholder')}
          options={areaOptions}
          error={errors.locality}
        />
        {form.locality === OTHER_AREA && (
          <Input
            label={t('addresses.areaText')}
            value={form.areaText}
            maxLength={100}
            error={errors.areaText}
            onChange={(e) => set('areaText', e.target.value)}
          />
        )}
        <Input
          label={t('addresses.landmark')}
          hint={t('addresses.landmarkHint')}
          value={form.landmark}
          maxLength={150}
          required
          error={errors.landmark}
          onChange={(e) => set('landmark', e.target.value)}
        />
        <Input
          label={t('addresses.pinCode')}
          value={form.pinCode}
          inputMode="numeric"
          maxLength={6}
          required
          error={errors.pinCode}
          onChange={(e) => set('pinCode', e.target.value.replace(/\D/g, ''))}
          autoComplete="postal-code"
        />
        <Input
          label={t('addresses.instructions')}
          hint={t('addresses.optional')}
          value={form.deliveryInstructions}
          maxLength={200}
          error={errors.deliveryInstructions}
          onChange={(e) => set('deliveryInstructions', e.target.value)}
        />
        <fieldset className="flex flex-col gap-3">
          <legend className="mb-2 text-sm font-semibold">{t('addresses.contactHeading')}</legend>
          <Input
            label={t('addresses.contactName')}
            hint={t('addresses.optional')}
            value={form.contactName}
            maxLength={100}
            onChange={(e) => set('contactName', e.target.value)}
          />
          <PhoneInput
            label={t('addresses.contactPhone')}
            hint={t('addresses.optional')}
            value={form.contactPhone}
            onValueChange={(v) => set('contactPhone', v)}
            error={errors.contactPhone}
          />
        </fieldset>
        {!address?.isDefault && (
          <Checkbox
            label={t('addresses.makeDefault')}
            checked={form.isDefault}
            onCheckedChange={(v) => set('isDefault', v)}
          />
        )}
        {formError && (
          <p role="alert" className="text-sm text-danger" data-testid="address-form-error">
            {formError}
          </p>
        )}
        <Button
          type="submit"
          size="lg"
          fullWidth
          loading={save.isPending}
          disabled={outside}
          data-testid="address-save"
        >
          {t('addresses.save')}
        </Button>
      </form>
    </Screen>
  );
}
