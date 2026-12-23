import { type FormEvent, useState } from 'react';
import type { AdminOrder, FaultParty } from '@rovo/api-client';
import { hasAnyRole, useMe } from '@rovo/auth';
import { useTranslation } from '@rovo/i18n';
import { Button, Card, Dialog, Field, Input, inputClass, toast } from '@rovo/ui';
import { newIdempotencyKey } from '@rovo/utils';
import { ReasonDialog } from '../restaurants/dialogs';
import { failure } from '../riders/failure';
import { useStepUp } from '../step-up';
import {
  CANCEL_REASONS,
  countsAgainstCustomer,
  type OrderAction,
  restaurantPay,
  useAllowCod,
  useOrderAction,
} from './actions';
import { FaultFields, UndeliverableActions, UndeliverableFacts } from './undeliverable';

const OPS = ['ADMIN_SUPER', 'ADMIN_OPS'] as const;
const DECIDERS = ['ADMIN_SUPER', 'ADMIN_OPS', 'ADMIN_SUPPORT'] as const;
const BEFORE_PICKUP = new Set(['PLACED', 'ACCEPTED', 'PREPARING', 'READY_FOR_PICKUP']);
const COOKING = new Set(['ACCEPTED', 'PREPARING']);

/** What ops and support can do to an order that has gone wrong (doc 07 §5.2, doc 13 §6). */
export function Interventions({ order: o }: { order: AdminOrder }) {
  const { t } = useTranslation('admin');
  const me = useMe();
  const isOps = hasAnyRole(me, OPS);
  const decides = hasAnyRole(me, DECIDERS);
  const [open, setOpen] = useState<OrderAction['kind'] | 'cod' | null>(null);
  const close = () => setOpen(null);
  // Support cancels before pickup only; once the food has left it takes ops.
  const canCancel = (decides && BEFORE_PICKUP.has(o.status)) || (isOps && o.status === 'PICKED_UP');
  const canAccept = isOps && o.status === 'PLACED';
  const canReady = isOps && COOKING.has(o.status);
  return (
    <>
      {o.undeliverableRequest && o.deliveryId && (
        <Card as="section" aria-labelledby="undeliverable-heading" className="flex flex-col gap-3">
          <h2 id="undeliverable-heading" className="text-lg font-semibold text-danger">
            {t('admin:undeliverable.title')}
          </h2>
          <p className="text-fg">
            {t('admin:undeliverable.who', { name: o.riderName ?? t('admin:orderDetail.partner') })}
          </p>
          <UndeliverableFacts request={o.undeliverableRequest} />
          {decides && (
            <UndeliverableActions
              target={{
                deliveryId: o.deliveryId,
                orderCode: o.code,
                orderStatus: o.status,
                request: o.undeliverableRequest,
              }}
            />
          )}
        </Card>
      )}
      {o.customerCodOff && (
        <Card className="flex flex-wrap items-center justify-between gap-3">
          <p className="flex-1 text-fg">{t('admin:orderActions.codOff')}</p>
          {decides && (
            <Button variant="secondary" onClick={() => setOpen('cod')}>
              {t('admin:orderActions.codAllow')}
            </Button>
          )}
        </Card>
      )}
      {(canCancel || canAccept || canReady) && (
        <div
          role="group"
          aria-label={t('admin:orderActions.title')}
          className="flex flex-wrap gap-2"
        >
          {canAccept && (
            <Button variant="secondary" onClick={() => setOpen('accept')}>
              {t('admin:orderActions.accept')}
            </Button>
          )}
          {canReady && (
            <Button variant="secondary" onClick={() => setOpen('ready')}>
              {t('admin:orderActions.ready')}
            </Button>
          )}
          {canCancel && (
            <Button variant="danger" onClick={() => setOpen('cancel')}>
              {t('admin:orderActions.cancel')}
            </Button>
          )}
        </div>
      )}
      {open === 'cancel' && <CancelDialog order={o} onClose={close} />}
      {open === 'accept' && <AcceptDialog order={o} onClose={close} />}
      {open === 'ready' && <ReadyDialog order={o} onClose={close} />}
      {open === 'cod' && <CodDialog order={o} onClose={close} />}
    </>
  );
}

interface DialogProps {
  order: AdminOrder;
  onClose: () => void;
}

function CancelDialog({ order: o, onClose }: DialogProps) {
  const { t } = useTranslation(['admin', 'errors']);
  const stepUp = useStepUp();
  const cancel = useOrderAction(o.id, stepUp.run);
  const [key] = useState(newIdempotencyKey);
  const [reasonCode, setReasonCode] = useState('');
  const [fault, setFault] = useState<FaultParty>('NONE');
  const [note, setNote] = useState('');
  const [errors, setErrors] = useState<{ reason?: string; note?: string }>({});
  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    const required = t('admin:restaurantActions.fieldErrors.REQUIRED');
    const next: typeof errors = {};
    if (!reasonCode) next.reason = required;
    else if (CANCEL_REASONS[reasonCode]?.note && !note.trim()) next.note = required;
    setErrors(next);
    if (next.reason || next.note) return;
    cancel.mutate(
      {
        action: { kind: 'cancel', reasonCode, faultParty: fault, note: note.trim() || null },
        key,
      },
      {
        onSuccess: () => {
          onClose();
          toast({ title: t('admin:orderActions.cancelled', { code: o.code }), tone: 'success' });
        },
      },
    );
  };
  const error = failure(cancel.error, t);
  return (
    <>
      <Dialog
        open
        onOpenChange={(open) => {
          if (!open) onClose();
        }}
        title={t('admin:orderActions.cancelTitle', { code: o.code })}
        description={t(
          o.status === 'PICKED_UP'
            ? 'admin:orderActions.cancelBodyPickedUp'
            : 'admin:orderActions.cancelBody',
        )}
      >
        <form noValidate onSubmit={onSubmit} className="flex flex-col gap-4">
          <Field label={t('admin:restaurantActions.reasonCode')} error={errors.reason}>
            {(field) => (
              <select
                {...field}
                className={inputClass}
                value={reasonCode}
                onChange={(e) => {
                  setReasonCode(e.target.value);
                  setFault(CANCEL_REASONS[e.target.value]?.fault ?? 'NONE');
                }}
              >
                <option value="">{t('admin:restaurantActions.reasonPlaceholder')}</option>
                {Object.keys(CANCEL_REASONS).map((c) => (
                  <option key={c} value={c}>
                    {t(`admin:closeReasons.${c}`)}
                  </option>
                ))}
              </select>
            )}
          </Field>
          {reasonCode && (
            <FaultFields
              fault={fault}
              onFault={setFault}
              note={note}
              onNote={setNote}
              noteError={errors.note}
              pays={restaurantPay(o.status, fault)}
              strike={countsAgainstCustomer(o.status, fault)}
            />
          )}
          {error && (
            <p role="alert" className="font-medium text-danger">
              {error}
            </p>
          )}
          <div className="flex flex-wrap justify-end gap-2">
            <Button type="button" variant="secondary" onClick={onClose}>
              {t('admin:orderActions.keep')}
            </Button>
            <Button type="submit" variant="danger" loading={cancel.isPending}>
              {t('admin:orderActions.cancel')}
            </Button>
          </div>
        </form>
      </Dialog>
      {stepUp.dialog}
    </>
  );
}

const direct = <T,>(fn: () => Promise<T>) => fn();

function AcceptDialog({ order: o, onClose }: DialogProps) {
  const { t } = useTranslation(['admin', 'common', 'errors']);
  const accept = useOrderAction(o.id, direct);
  const [key] = useState(newIdempotencyKey);
  const [prep, setPrep] = useState('20');
  const [reason, setReason] = useState('');
  const [errors, setErrors] = useState<{ prep?: string; reason?: string }>({});
  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    const minutes = Number(prep);
    const next: typeof errors = {};
    if (!Number.isInteger(minutes) || minutes < 5 || minutes > 90)
      next.prep = t('admin:orderActions.prepError');
    if (reason.trim().length < 3) next.reason = t('admin:restaurantActions.fieldErrors.TOO_SHORT');
    setErrors(next);
    if (next.prep || next.reason) return;
    accept.mutate(
      { action: { kind: 'accept', prepTimeMinutes: minutes, reason: reason.trim() }, key },
      {
        onSuccess: () => {
          onClose();
          toast({ title: t('admin:orderActions.accepted', { code: o.code }), tone: 'success' });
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
      title={t('admin:orderActions.acceptTitle', { code: o.code })}
      description={t('admin:orderActions.acceptBody')}
    >
      <form noValidate onSubmit={onSubmit} className="flex flex-col gap-4">
        <Input
          label={t('admin:orderActions.prep')}
          type="number"
          inputMode="numeric"
          min={5}
          max={90}
          value={prep}
          onChange={(e) => setPrep(e.target.value)}
          error={errors.prep}
        />
        <Field
          label={t('admin:orderActions.reason')}
          hint={t('admin:orderActions.reasonHint')}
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
        {accept.error != null && (
          <p role="alert" className="font-medium text-danger">
            {failure(accept.error, t)}
          </p>
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <Button type="button" variant="secondary" onClick={onClose}>
            {t('common:actions.cancel')}
          </Button>
          <Button type="submit" loading={accept.isPending}>
            {t('admin:orderActions.accept')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

function ReadyDialog({ order: o, onClose }: DialogProps) {
  const { t } = useTranslation(['admin', 'errors']);
  const ready = useOrderAction(o.id, direct);
  const [key] = useState(newIdempotencyKey);
  return (
    <ReasonDialog
      title={t('admin:orderActions.readyTitle', { code: o.code })}
      description={t('admin:orderActions.readyBody')}
      textLabel={t('admin:orderActions.reason')}
      textHint={t('admin:orderActions.reasonHint')}
      minLength={3}
      confirmLabel={t('admin:orderActions.ready')}
      pending={ready.isPending}
      error={failure(ready.error, t)}
      onConfirm={(v) =>
        ready.mutate(
          { action: { kind: 'ready', reason: v.text }, key },
          {
            onSuccess: () => {
              onClose();
              toast({
                title: t('admin:orderActions.readyDone', { code: o.code }),
                tone: 'success',
              });
            },
          },
        )
      }
      onClose={onClose}
    />
  );
}

function CodDialog({ order: o, onClose }: DialogProps) {
  const { t } = useTranslation(['admin', 'errors']);
  const allow = useAllowCod(o.customerId);
  const [key] = useState(newIdempotencyKey);
  return (
    <ReasonDialog
      title={t('admin:orderActions.codTitle')}
      description={t('admin:orderActions.codBody')}
      textLabel={t('admin:orderActions.reason')}
      textHint={t('admin:orderActions.reasonHint')}
      minLength={3}
      confirmLabel={t('admin:orderActions.codAllow')}
      pending={allow.isPending}
      error={failure(allow.error, t)}
      onConfirm={(v) =>
        allow.mutate(
          { reason: v.text, key },
          {
            onSuccess: () => {
              onClose();
              toast({ title: t('admin:orderActions.codAllowed'), tone: 'success' });
            },
          },
        )
      }
      onClose={onClose}
    />
  );
}
