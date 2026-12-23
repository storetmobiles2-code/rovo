import { type FormEvent, useState } from 'react';
import type { AdminOrder, FaultParty } from '@rovo/api-client';
import { useFormatters, useTranslation } from '@rovo/i18n';
import { Badge, Button, Dialog, Field, inputClass, toast } from '@rovo/ui';
import { newIdempotencyKey } from '@rovo/utils';
import { ReasonDialog } from '../restaurants/dialogs';
import { failure } from '../riders/failure';
import {
  countsAgainstCustomer,
  FAULT_PARTIES,
  failureFault,
  restaurantPay,
  useDecideUndeliverable,
} from './actions';

type Request = NonNullable<AdminOrder['undeliverableRequest']>;

/** Support should answer a rider at the door within five minutes (doc 06). */
const LATE_MS = 5 * 60_000;

/** The delivery a decision is about, from the dispatch board or the order page. */
export interface UndeliverableTarget {
  deliveryId: string;
  orderCode: string;
  orderStatus: AdminOrder['status'];
  request: Request;
}

/** Why the rider cannot hand over, since when, and what they tried. */
export function UndeliverableFacts({ request: q }: { request: Request }) {
  const { t } = useTranslation('admin');
  const fmt = useFormatters();
  const late = Date.now() - new Date(q.requestedAt).getTime() > LATE_MS;
  return (
    <div className="flex flex-col gap-1 text-fg">
      <span className="font-semibold">
        {t(`admin:closeReasons.${q.reasonCode}`, { defaultValue: q.reasonCode })}
      </span>
      {q.note && <span>“{q.note}”</span>}
      <span className="text-sm text-fg-muted">
        {[
          t('admin:undeliverable.reported', { when: fmt.relative(q.requestedAt) }),
          t('admin:undeliverable.calls', { count: q.callAttempts }),
          q.atDropAt && t('admin:undeliverable.arrived', { time: fmt.time(q.atDropAt) }),
        ]
          .filter(Boolean)
          .join(' · ')}
      </span>
      {late && (
        <span>
          <Badge tone="danger">{t('admin:undeliverable.late')}</Badge>
        </span>
      )}
    </div>
  );
}

/** The two answers to a rider at the door: try again, or close the order. */
export function UndeliverableActions({
  target: d,
  size,
}: {
  target: UndeliverableTarget;
  size?: 'sm';
}) {
  const { t } = useTranslation('admin');
  const [open, setOpen] = useState<'retry' | 'close' | null>(null);
  return (
    <div className="flex flex-wrap gap-2">
      <Button
        size={size}
        variant="secondary"
        onClick={() => setOpen('retry')}
        aria-label={t('admin:undeliverable.retryFor', { code: d.orderCode })}
      >
        {t('admin:undeliverable.retry')}
      </Button>
      <Button
        size={size}
        variant="danger"
        onClick={() => setOpen('close')}
        aria-label={t('admin:undeliverable.closeFor', { code: d.orderCode })}
      >
        {t('admin:undeliverable.close')}
      </Button>
      {open === 'retry' && <RetryDialog target={d} onClose={() => setOpen(null)} />}
      {open === 'close' && <CloseDialog target={d} onClose={() => setOpen(null)} />}
    </div>
  );
}

function RetryDialog({ target: d, onClose }: { target: UndeliverableTarget; onClose: () => void }) {
  const { t } = useTranslation(['admin', 'errors']);
  const decide = useDecideUndeliverable(d.deliveryId);
  const [key] = useState(newIdempotencyKey);
  return (
    <ReasonDialog
      title={t('admin:undeliverable.retryTitle', { code: d.orderCode })}
      description={t('admin:undeliverable.retryBody')}
      textLabel={t('admin:undeliverable.retryMessage')}
      textHint={t('admin:undeliverable.retryHint')}
      minLength={3}
      confirmLabel={t('admin:undeliverable.retry')}
      pending={decide.isPending}
      error={failure(decide.error, t)}
      onConfirm={(v) =>
        decide.mutate(
          { decision: { kind: 'reject', note: v.text }, key },
          {
            onSuccess: () => {
              onClose();
              toast({
                title: t('admin:undeliverable.retried', { code: d.orderCode }),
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

function CloseDialog({ target: d, onClose }: { target: UndeliverableTarget; onClose: () => void }) {
  const { t } = useTranslation(['admin', 'common', 'errors']);
  const decide = useDecideUndeliverable(d.deliveryId);
  const [key] = useState(newIdempotencyKey);
  const [fault, setFault] = useState<FaultParty>(() => failureFault(d.request.reasonCode));
  const [note, setNote] = useState('');
  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    decide.mutate(
      { decision: { kind: 'confirm', faultParty: fault, note: note.trim() || null }, key },
      {
        onSuccess: () => {
          onClose();
          toast({ title: t('admin:undeliverable.closed', { code: d.orderCode }), tone: 'success' });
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
      title={t('admin:undeliverable.closeTitle', { code: d.orderCode })}
      description={t('admin:undeliverable.closeBody')}
    >
      <form noValidate onSubmit={onSubmit} className="flex flex-col gap-4">
        <UndeliverableFacts request={d.request} />
        <FaultFields
          fault={fault}
          onFault={setFault}
          note={note}
          onNote={setNote}
          pays={restaurantPay(d.orderStatus, fault, true)}
          strike={countsAgainstCustomer(d.orderStatus, fault)}
        />
        {decide.error && (
          <p role="alert" className="font-medium text-danger">
            {failure(decide.error, t)}
          </p>
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <Button type="button" variant="secondary" onClick={onClose}>
            {t('common:actions.cancel')}
          </Button>
          <Button type="submit" variant="danger" loading={decide.isPending}>
            {t('admin:undeliverable.close')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

/** Who is at fault, what follows from it, and a note for the record. */
export function FaultFields({
  fault,
  onFault,
  note,
  onNote,
  noteError,
  pays,
  strike,
}: {
  fault: FaultParty;
  onFault: (fault: FaultParty) => void;
  note: string;
  onNote: (note: string) => void;
  noteError?: string;
  pays: ReturnType<typeof restaurantPay>;
  strike: boolean;
}) {
  const { t } = useTranslation('admin');
  return (
    <>
      <Field label={t('admin:orderActions.fault')} hint={t('admin:orderActions.faultHint')}>
        {(field) => (
          <select
            {...field}
            className={inputClass}
            value={fault}
            onChange={(e) => onFault(e.target.value as FaultParty)}
          >
            {FAULT_PARTIES.map((f) => (
              <option key={f} value={f}>
                {t(`admin:faultParty.${f}`)}
              </option>
            ))}
          </select>
        )}
      </Field>
      <p role="status" className="rounded-md bg-surface-muted p-3 text-fg">
        {t(`admin:orderActions.pays.${pays}`)}
        {strike && ` ${t('admin:orderActions.strike')}`}
      </p>
      <Field
        label={t('admin:orderActions.note')}
        hint={t('admin:orderActions.noteHint')}
        error={noteError}
      >
        {(field) => (
          <textarea
            {...field}
            className={`${inputClass} min-h-20 py-2`}
            value={note}
            maxLength={500}
            onChange={(e) => onNote(e.target.value)}
          />
        )}
      </Field>
    </>
  );
}
