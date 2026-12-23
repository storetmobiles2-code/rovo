import { type FormEvent, useMemo, useState } from 'react';
import { type AdminDelivery, isApiError, type RiderProfile } from '@rovo/api-client';
import { hasAnyRole, useMe } from '@rovo/auth';
import { useFormatters, useTranslation } from '@rovo/i18n';
import {
  Badge,
  Button,
  Checkbox,
  Dialog,
  ErrorState,
  Field,
  inputClass,
  SkeletonList,
  toast,
} from '@rovo/ui';
import { formatIndianMobile, newIdempotencyKey } from '@rovo/utils';
import { UndeliverableActions, UndeliverableFacts } from '../orders/undeliverable';
import { ReasonDialog } from '../restaurants/dialogs';
import {
  useAssignDelivery,
  useDeliveryList,
  useRiderList,
  useUnassignDelivery,
} from '../riders/api';
import { failure } from '../riders/failure';
import { DeliveryStatusBadge } from '../riders/status';

const OPERATORS = ['ADMIN_SUPER', 'ADMIN_OPS'] as const;
const ASSIGNABLE = new Set(['UNASSIGNED', 'OFFERED']);
const UNASSIGNABLE = new Set(['ASSIGNED', 'AT_RESTAURANT']);

/** Straight-line distance in metres, good enough to rank partners near a restaurant. */
function distanceM(a: { lat: number; lng: number }, b: { lat: number; lng: number }): number {
  const rad = Math.PI / 180;
  const dLat = (b.lat - a.lat) * rad;
  const dLng = (b.lng - a.lng) * rad;
  const h =
    Math.sin(dLat / 2) ** 2 +
    Math.cos(a.lat * rad) * Math.cos(b.lat * rad) * Math.sin(dLng / 2) ** 2;
  return 2 * 6_371_000 * Math.asin(Math.sqrt(h));
}

/** Open deliveries and the manual assign panel (doc 07 A-04, launch plan step 3). */
export function DispatchScreen() {
  const { t } = useTranslation(['admin', 'common']);
  return (
    <section
      data-testid="dispatch-screen"
      aria-labelledby="screen-title"
      className="mx-auto flex w-full max-w-6xl flex-col gap-4"
    >
      <h1 id="screen-title" className="text-2xl font-semibold text-fg">
        {t('admin:screens.dispatch.title')}
      </h1>
      <p className="text-fg-muted">{t('admin:dispatch.intro')}</p>
      <Board />
    </section>
  );
}

function Board() {
  const { t } = useTranslation(['admin', 'common', 'errors']);
  const fmt = useFormatters();
  const canAct = hasAnyRole(useMe(), OPERATORS);
  const query = useDeliveryList();
  const [assigning, setAssigning] = useState<AdminDelivery | null>(null);
  const [unassigning, setUnassigning] = useState<AdminDelivery | null>(null);
  if (query.isPending) return <SkeletonList rows={5} />;
  if (query.isError) return <ErrorState error={query.error} onRetry={() => void query.refetch()} />;
  const rows = query.data.items;
  if (rows.length === 0) {
    return (
      <p className="rounded-lg border border-border-subtle bg-surface p-6 text-fg-muted">
        {t('admin:dispatch.empty')}
      </p>
    );
  }
  const head = 'px-3 py-2 text-start font-semibold';
  return (
    <>
      <div className="overflow-x-auto rounded-lg border border-border-subtle bg-surface">
        <table className="w-full min-w-[52rem] text-start text-sm">
          <thead className="bg-surface-muted text-fg-muted">
            <tr>
              <th scope="col" className={head}>
                {t('admin:dispatch.columns.order')}
              </th>
              <th scope="col" className={head}>
                {t('admin:dispatch.columns.restaurant')}
              </th>
              <th scope="col" className={head}>
                {t('admin:dispatch.columns.status')}
              </th>
              <th scope="col" className={head}>
                {t('admin:dispatch.columns.waiting')}
              </th>
              <th scope="col" className={head}>
                {t('admin:dispatch.columns.cod')}
              </th>
              <th scope="col" className={head}>
                {t('admin:dispatch.columns.partner')}
              </th>
              <th scope="col" className="px-3 py-2 text-end font-semibold">
                <span className="sr-only">{t('admin:dispatch.columns.actions')}</span>
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-border-subtle">
            {rows.map((d) => (
              <tr key={d.id} className={d.undeliverableRequest ? 'bg-surface-muted' : undefined}>
                <th scope="row" className="px-3 py-2 text-start font-semibold whitespace-nowrap">
                  {d.orderCode}
                </th>
                <td className="px-3 py-2 text-fg">{d.restaurantName}</td>
                <td className="px-3 py-2">
                  {d.undeliverableRequest ? (
                    <div className="flex flex-col items-start gap-1">
                      <Badge tone="danger">{t('admin:undeliverable.badge')}</Badge>
                      <UndeliverableFacts request={d.undeliverableRequest} />
                    </div>
                  ) : (
                    <DeliveryStatusBadge status={d.status} />
                  )}
                </td>
                <td className="px-3 py-2 whitespace-nowrap text-fg">
                  {fmt.relative(d.acceptedAt ?? d.createdAt)}
                </td>
                <td className="px-3 py-2 whitespace-nowrap text-fg tabular-nums">
                  {d.cod.required ? fmt.money(d.cod.amount) : t('admin:dispatch.prepaid')}
                </td>
                <td className="px-3 py-2 text-fg">
                  {d.rider
                    ? [d.rider.name, d.rider.phone && formatIndianMobile(d.rider.phone)]
                        .filter(Boolean)
                        .join(' · ')
                    : t('admin:dispatch.noPartner')}
                </td>
                <td className="px-3 py-2 text-end">
                  {canAct && d.undeliverableRequest && (
                    <UndeliverableActions
                      size="sm"
                      target={{
                        deliveryId: d.id,
                        orderCode: d.orderCode,
                        orderStatus: d.orderStatus,
                        request: d.undeliverableRequest,
                      }}
                    />
                  )}
                  {canAct && ASSIGNABLE.has(d.status) && (
                    <Button
                      size="sm"
                      onClick={() => setAssigning(d)}
                      aria-label={t('admin:dispatch.assignFor', { code: d.orderCode })}
                    >
                      {t('admin:dispatch.assign')}
                    </Button>
                  )}
                  {canAct && UNASSIGNABLE.has(d.status) && (
                    <Button
                      size="sm"
                      variant="secondary"
                      onClick={() => setUnassigning(d)}
                      aria-label={t('admin:dispatch.unassignFor', { code: d.orderCode })}
                    >
                      {t('admin:dispatch.unassign')}
                    </Button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {assigning && <AssignDialog delivery={assigning} onClose={() => setAssigning(null)} />}
      {unassigning && (
        <UnassignDialog delivery={unassigning} onClose={() => setUnassigning(null)} />
      )}
    </>
  );
}

function AssignDialog({ delivery: d, onClose }: { delivery: AdminDelivery; onClose: () => void }) {
  const { t } = useTranslation(['admin', 'common', 'errors']);
  const fmt = useFormatters();
  const riders = useRiderList({ status: 'ACTIVE', state: 'AVAILABLE' });
  const assign = useAssignDelivery();
  const [riderId, setRiderId] = useState('');
  const [reason, setReason] = useState('');
  const [override, setOverride] = useState(false);
  const [errors, setErrors] = useState<{ rider?: string; reason?: string }>({});
  const ranked = useMemo(() => {
    const list: { rider: RiderProfile; m: number | null }[] = (riders.data?.items ?? []).map(
      (r) => ({
        rider: r,
        m: r.availability?.lastLocation
          ? distanceM(d.pickupLocation, r.availability.lastLocation)
          : null,
      }),
    );
    return list.sort((a, b) => (a.m ?? Infinity) - (b.m ?? Infinity));
  }, [riders.data, d.pickupLocation]);
  const overLimit = isApiError(assign.error) && assign.error.code === 'RIDER_CASH_LIMIT_REACHED';

  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    const trimmed = reason.trim();
    const next: { rider?: string; reason?: string } = {};
    if (!riderId) next.rider = t('admin:dispatch.pickPartner');
    if (trimmed.length < 3) next.reason = t('admin:restaurantActions.fieldErrors.TOO_SHORT');
    setErrors(next);
    if (next.rider || next.reason) return;
    assign.mutate(
      { deliveryId: d.id, riderId, reason: trimmed, override, key: newIdempotencyKey() },
      {
        onSuccess: (res) => {
          onClose();
          toast({
            title: t('admin:dispatch.assigned', { code: d.orderCode, name: res.rider?.name ?? '' }),
            tone: 'success',
          });
        },
      },
    );
  };

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('admin:dispatch.assignTitle', { code: d.orderCode })}
      description={t('admin:dispatch.assignBody', { restaurant: d.restaurantName })}
    >
      <form noValidate onSubmit={onSubmit} className="flex flex-col gap-4">
        <fieldset className="flex flex-col gap-2">
          <legend className="mb-1 font-semibold text-fg">{t('admin:dispatch.partners')}</legend>
          {riders.isPending ? (
            <SkeletonList rows={3} />
          ) : riders.isError ? (
            <ErrorState error={riders.error} onRetry={() => void riders.refetch()} />
          ) : ranked.length === 0 ? (
            <p className="text-fg-muted">{t('admin:dispatch.noneOnline')}</p>
          ) : (
            <ul className="flex max-h-72 flex-col gap-1 overflow-y-auto">
              {ranked.map(({ rider: r, m }) => (
                <li key={r.id}>
                  <div className="flex min-h-11 items-center gap-3 rounded-md px-2 py-1 text-fg hover:bg-surface-muted">
                    <input
                      id={`assign-rider-${r.id}`}
                      type="radio"
                      name="rider"
                      value={r.id}
                      checked={riderId === r.id}
                      onChange={() => {
                        setRiderId(r.id);
                        setOverride(false);
                        assign.reset();
                      }}
                      className="size-5"
                    />
                    <label
                      htmlFor={`assign-rider-${r.id}`}
                      className="flex flex-1 cursor-pointer flex-col"
                    >
                      <span className="font-semibold">{r.name || r.legalName || r.id}</span>
                      <span className="text-sm text-fg-muted">
                        {[
                          t(`admin:vehicleType.${r.vehicleType}`),
                          m === null
                            ? t('admin:dispatch.noLocation')
                            : t('admin:dispatch.km', { km: fmt.number(Math.round(m / 100) / 10) }),
                          t('admin:dispatch.cashHeld', {
                            amount: r.availability ? fmt.money(r.availability.cashInHand) : '',
                          }),
                        ].join(' · ')}
                      </span>
                    </label>
                  </div>
                </li>
              ))}
            </ul>
          )}
          {errors.rider && (
            <p role="alert" className="text-sm font-medium text-danger">
              {errors.rider}
            </p>
          )}
        </fieldset>
        <Field
          label={t('admin:dispatch.reason')}
          hint={t('admin:dispatch.reasonHint')}
          error={errors.reason}
        >
          {(field) => (
            <textarea
              {...field}
              className={`${inputClass} min-h-20 py-2`}
              value={reason}
              maxLength={500}
              onChange={(e) => setReason(e.target.value)}
            />
          )}
        </Field>
        {overLimit && (
          <Checkbox
            label={t('admin:dispatch.override')}
            description={t('admin:dispatch.overrideHint')}
            checked={override}
            onCheckedChange={setOverride}
          />
        )}
        {assign.error && (
          <p role="alert" className="font-medium text-danger">
            {failure(assign.error, t)}
          </p>
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <Button type="button" variant="secondary" onClick={onClose}>
            {t('common:actions.cancel')}
          </Button>
          <Button type="submit" loading={assign.isPending}>
            {t('admin:dispatch.assign')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

function UnassignDialog({
  delivery: d,
  onClose,
}: {
  delivery: AdminDelivery;
  onClose: () => void;
}) {
  const { t } = useTranslation(['admin', 'common', 'errors']);
  const unassign = useUnassignDelivery();
  const [key] = useState(newIdempotencyKey);
  const [offline, setOffline] = useState(false);
  return (
    <ReasonDialog
      title={t('admin:dispatch.unassignTitle', { code: d.orderCode })}
      description={t('admin:dispatch.unassignBody', { name: d.rider?.name ?? '' })}
      textLabel={t('admin:dispatch.reason')}
      textHint={t('admin:dispatch.reasonHint')}
      minLength={3}
      confirmLabel={t('admin:dispatch.unassign')}
      danger
      pending={unassign.isPending}
      error={failure(unassign.error, t)}
      onConfirm={(v) =>
        unassign.mutate(
          { deliveryId: d.id, reason: v.text, riderOffline: offline, key },
          {
            onSuccess: () => {
              onClose();
              toast({
                title: t('admin:dispatch.unassigned', { code: d.orderCode }),
                tone: 'success',
              });
            },
          },
        )
      }
      onClose={onClose}
    >
      <Checkbox
        label={t('admin:dispatch.unassignOffline')}
        description={t('admin:dispatch.unassignOfflineHint')}
        checked={offline}
        onCheckedChange={setOffline}
      />
    </ReasonDialog>
  );
}
