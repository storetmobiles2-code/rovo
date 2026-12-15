import { type FormEvent, useMemo, useState } from 'react';
import {
  type AdminCity,
  type AdminZone,
  isApiError,
  type OutletChange,
  type ZonePause,
} from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';
import { Button, Dialog, Field, Input, inputClass, toast } from '@rovo/ui';
import { newIdempotencyKey } from '@rovo/utils';
import { useSaveZone, ZONE_PAUSE_REASONS } from './api';
import { outlinePath, parseOutline } from './geometry';
import { failure } from './util';

const dialogClass = 'max-h-[92vh] w-[min(94vw,44rem)] overflow-y-auto';

/** A drawing of the pasted outline, north up, so a swapped lat/lng or a stray point shows. */
export function OutlinePreview({ text }: { text: string }) {
  const { t } = useTranslation('admin');
  const path = useMemo(() => {
    const parsed = parseOutline(text);
    return parsed ? outlinePath(parsed.polygons) : null;
  }, [text]);
  return (
    <figure className="flex flex-col gap-1">
      <div className="flex aspect-square w-40 items-center justify-center rounded-md border border-border-subtle bg-surface-muted">
        {path ? (
          <svg
            viewBox="0 0 100 100"
            role="img"
            aria-label={t('geography.previewLabel')}
            className="size-full"
          >
            <path
              d={path}
              fillRule="evenodd"
              className="fill-primary/20 stroke-primary"
              strokeWidth={1}
              vectorEffect="non-scaling-stroke"
            />
          </svg>
        ) : (
          <span className="p-2 text-center text-sm text-fg-muted">
            {t(text.trim() ? 'geography.previewInvalid' : 'geography.previewEmpty')}
          </span>
        )}
      </div>
      <figcaption className="text-sm text-fg-muted">{t('geography.previewCaption')}</figcaption>
    </figure>
  );
}

function outletsOf(error: unknown, key: 'outletChanges' | 'outletsOutside'): OutletChange[] {
  return isApiError(error) && Array.isArray(error.problem[key])
    ? (error.problem[key] as OutletChange[])
    : [];
}

/** Create or replace a zone: name, priority and its pasted GeoJSON outline (doc 16 §8.4). */
export function ZoneDialog({
  city,
  zone,
  codeOf,
  onClose,
}: {
  city: AdminCity;
  zone?: AdminZone;
  codeOf: (id: string | null) => string;
  onClose: () => void;
}) {
  const { t } = useTranslation(['admin', 'common', 'errors']);
  const save = useSaveZone();
  const [key] = useState(newIdempotencyKey);
  const initialGeometry = useMemo(
    () => (zone ? JSON.stringify(zone.geometry, null, 2) : ''),
    [zone],
  );
  const [code, setCode] = useState(zone?.code ?? '');
  const [name, setName] = useState(zone?.name ?? '');
  const [nameTe, setNameTe] = useState(zone?.nameI18n.te ?? '');
  const [priority, setPriority] = useState(String(zone?.priority ?? 0));
  const [geometry, setGeometry] = useState(initialGeometry);
  const [errors, setErrors] = useState<Record<string, string>>({});

  const moving = outletsOf(save.error, 'outletChanges');
  const outside = outletsOf(save.error, 'outletsOutside');

  const submit = (confirmOutletImpact: boolean) => {
    const next: Record<string, string> = {};
    const required = t('admin:geography.fieldErrors.REQUIRED');
    if (!zone && !/^[A-Z0-9-]{2,20}$/.test(code)) next.code = t('admin:geography.codeHint');
    if (!name.trim()) next.name = required;
    const p = Number(priority);
    if (!Number.isInteger(p) || p < 0 || p > 100) next.priority = t('admin:geography.priorityHint');
    const changed = geometry.trim() !== initialGeometry.trim();
    const parsed = changed || !zone ? parseOutline(geometry) : null;
    if ((changed || !zone) && !parsed)
      next.geometry = geometry.trim() ? t('admin:geography.previewInvalid') : required;
    setErrors(next);
    if (Object.keys(next).length) return;
    const nameI18n = { en: name.trim(), ...(nameTe.trim() ? { te: nameTe.trim() } : {}) };
    const done = (z: AdminZone) => {
      onClose();
      toast({
        title: t(zone ? 'admin:geography.zoneSaved' : 'admin:geography.zoneCreated', {
          name: z.name,
        }),
        tone: 'success',
      });
    };
    if (!zone) {
      save.mutate(
        {
          kind: 'create',
          key,
          body: {
            cityId: city.id,
            code,
            name: name.trim(),
            nameI18n,
            priority: p,
            geometry: parsed!.value as Record<string, unknown>,
          },
        },
        { onSuccess: done },
      );
      return;
    }
    save.mutate(
      {
        kind: 'update',
        zone,
        body: {
          name: name.trim(),
          nameI18n,
          priority: p,
          ...(parsed ? { geometry: parsed.value as Record<string, unknown> } : {}),
          ...(confirmOutletImpact ? { confirmOutletImpact: true } : {}),
        },
      },
      { onSuccess: done },
    );
  };
  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    submit(false);
  };
  const shownError =
    moving.length || outside.length
      ? null
      : save.error &&
        [
          failure(save.error, t),
          isApiError(save.error) && save.error.code === 'ZONE_GEOMETRY_INVALID'
            ? save.error.detail
            : null,
        ]
          .filter(Boolean)
          .join(' ');

  return (
    <Dialog
      open
      onOpenChange={(o) => {
        if (!o) onClose();
      }}
      title={
        zone
          ? t('admin:geography.editZoneTitle', { name: zone.name })
          : t('admin:geography.newZone')
      }
      description={t('admin:geography.zoneDialogHint', { city: city.name })}
      className={dialogClass}
    >
      <form noValidate onSubmit={onSubmit} className="flex flex-col gap-4">
        <div className="grid gap-4 sm:grid-cols-2">
          <Input
            label={t('admin:geography.fields.code')}
            hint={zone ? t('admin:geography.codeFixed') : t('admin:geography.codeHint')}
            value={code}
            disabled={!!zone}
            maxLength={20}
            onChange={(e) => setCode(e.target.value.toUpperCase())}
            error={errors.code}
          />
          <Input
            label={t('admin:geography.fields.priority')}
            hint={t('admin:geography.priorityHint')}
            inputMode="numeric"
            value={priority}
            onChange={(e) => setPriority(e.target.value)}
            error={errors.priority}
          />
          <Input
            label={t('admin:geography.fields.name')}
            value={name}
            maxLength={120}
            onChange={(e) => setName(e.target.value)}
            error={errors.name}
          />
          <Input
            label={t('admin:geography.nameTe')}
            lang="te"
            value={nameTe}
            maxLength={120}
            onChange={(e) => setNameTe(e.target.value)}
          />
        </div>
        <div className="flex flex-col gap-4 sm:flex-row">
          <Field
            label={t('admin:geography.fields.geometry')}
            hint={t('admin:geography.geometryHint')}
            error={errors.geometry}
            className="flex-1"
          >
            {(field) => (
              <textarea
                {...field}
                spellCheck={false}
                className={`${inputClass} min-h-40 py-2 font-mono text-xs`}
                value={geometry}
                onChange={(e) => setGeometry(e.target.value)}
              />
            )}
          </Field>
          <OutlinePreview text={geometry} />
        </div>
        {outside.length > 0 && (
          <div role="alert" className="flex flex-col gap-1 text-danger">
            <p className="font-medium">
              {t('admin:geography.outletsOutside', { count: outside.length })}
            </p>
            <ul className="list-disc ps-5">
              {outside.map((o) => (
                <li key={o.restaurantId}>{o.name}</li>
              ))}
            </ul>
          </div>
        )}
        {moving.length > 0 && (
          <div
            role="alert"
            className="flex flex-col gap-1 rounded-md border border-border p-3 text-fg"
          >
            <p className="font-medium">
              {t('admin:geography.outletsWillMove', { count: moving.length })}
            </p>
            <ul className="list-disc ps-5">
              {moving.map((o) => (
                <li key={o.restaurantId}>
                  {t('admin:geography.outletMove', {
                    name: o.name,
                    from: codeOf(o.fromZoneId),
                    to: codeOf(o.toZoneId),
                  })}
                </li>
              ))}
            </ul>
          </div>
        )}
        {shownError && (
          <p role="alert" className="font-medium text-danger">
            {shownError}
          </p>
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <Button type="button" variant="secondary" onClick={onClose}>
            {t('common:actions.cancel')}
          </Button>
          {moving.length > 0 ? (
            <Button type="button" loading={save.isPending} onClick={() => submit(true)}>
              {t('admin:geography.saveAndMove')}
            </Button>
          ) : (
            <Button type="submit" loading={save.isPending}>
              {t('admin:geography.save')}
            </Button>
          )}
        </div>
      </form>
    </Dialog>
  );
}

const PAUSE_HOURS = [1, 2, 3, 6, 12, 24, 48, 72, 168] as const;

/** Pause deliveries in a zone for up to 7 days, with the message customers see. */
export function PauseDialog({
  zone,
  pending,
  error,
  onConfirm,
  onClose,
}: {
  zone: AdminZone;
  pending: boolean;
  error: string | null;
  onConfirm: (body: ZonePause) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation(['admin', 'common']);
  const [reasonCode, setReasonCode] = useState<ZonePause['reasonCode'] | ''>('');
  const [hours, setHours] = useState<number>(2);
  const [en, setEn] = useState('');
  const [te, setTe] = useState('');
  const [errors, setErrors] = useState<Record<string, string>>({});
  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    const required = t('admin:geography.fieldErrors.REQUIRED');
    const next: Record<string, string> = {};
    if (!reasonCode) next.reasonCode = required;
    if (!en.trim()) next.en = required;
    setErrors(next);
    if (!reasonCode || Object.keys(next).length) return;
    onConfirm({
      reasonCode,
      pausedUntil: new Date(Date.now() + hours * 3_600_000).toISOString(),
      messageI18n: { en: en.trim(), ...(te.trim() ? { te: te.trim() } : {}) },
    });
  };
  return (
    <Dialog
      open
      onOpenChange={(o) => {
        if (!o) onClose();
      }}
      title={t('admin:geography.pauseTitle', { name: zone.name })}
      description={t('admin:geography.pauseHint')}
    >
      <form noValidate onSubmit={onSubmit} className="flex flex-col gap-4">
        <Field label={t('admin:geography.fields.reasonCode')} error={errors.reasonCode}>
          {(field) => (
            <select
              {...field}
              className={inputClass}
              value={reasonCode}
              onChange={(e) => setReasonCode(e.target.value as ZonePause['reasonCode'])}
            >
              <option value="">{t('admin:geography.chooseReason')}</option>
              {ZONE_PAUSE_REASONS.map((r) => (
                <option key={r} value={r}>
                  {t(`admin:geography.pauseReasons.${r}`)}
                </option>
              ))}
            </select>
          )}
        </Field>
        <Field label={t('admin:geography.pauseFor')}>
          {(field) => (
            <select
              {...field}
              className={inputClass}
              value={hours}
              onChange={(e) => setHours(Number(e.target.value))}
            >
              {PAUSE_HOURS.map((h) => (
                <option key={h} value={h}>
                  {t('admin:geography.hours', { count: h })}
                </option>
              ))}
            </select>
          )}
        </Field>
        <Input
          label={t('admin:geography.messageEn')}
          hint={t('admin:geography.messageHint')}
          value={en}
          maxLength={120}
          onChange={(e) => setEn(e.target.value)}
          error={errors.en}
        />
        <Input
          label={t('admin:geography.messageTe')}
          lang="te"
          value={te}
          maxLength={120}
          onChange={(e) => setTe(e.target.value)}
        />
        {error && (
          <p role="alert" className="font-medium text-danger">
            {error}
          </p>
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <Button type="button" variant="secondary" onClick={onClose}>
            {t('common:actions.cancel')}
          </Button>
          <Button type="submit" loading={pending}>
            {t('admin:geography.commands.pause')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
