import { type FormEvent, useEffect, useState } from 'react';
import type { RiderDelivery } from '@rovo/api-client';
import { useFormatters, useTranslation } from '@rovo/i18n';
import { Button, Card, Dialog, Field, inputClass, RadioGroup } from '@rovo/ui';
import { newIdempotencyKey } from '@rovo/utils';
import { useReportUndeliverable } from './api';
import { errorMessage } from './lib/errors';

const REASONS = [
  'CUSTOMER_UNREACHABLE',
  'CUSTOMER_REFUSED',
  'COD_PAYMENT_REFUSED',
  'WRONG_OR_INCOMPLETE_ADDRESS',
  'UNSAFE_LOCATION',
  'RIDER_OTHER',
] as const;
const NEEDS_NOTE: ReadonlySet<string> = new Set(['UNSAFE_LOCATION', 'RIDER_OTHER']);

/** Shown at the customer's door: the open request, the team's answer, or the way to report. */
export function CantDeliver({ delivery: d }: { delivery: RiderDelivery }) {
  const { t } = useTranslation('rider');
  const [open, setOpen] = useState(false);
  const { request, reply } = d.undeliverable;
  if (request) {
    return (
      <Card role="status" className="flex flex-col gap-1">
        <h2 className="text-lg font-semibold text-fg">{t('delivery.cant.waitingTitle')}</h2>
        <p className="text-fg">
          {t('delivery.cant.waitingBody', {
            reason: t(`delivery.cant.reasons.${request.reasonCode}`),
          })}
        </p>
      </Card>
    );
  }
  return (
    <>
      {reply && (
        <Card role="status" className="flex flex-col gap-1">
          <p className="font-semibold text-fg">{t('delivery.cant.reply', { text: reply })}</p>
          <p className="text-fg">{t('delivery.cant.replyBody')}</p>
        </Card>
      )}
      <Button variant="secondary" onClick={() => setOpen(true)}>
        {t('delivery.cant.open')}
      </Button>
      {open && <ReportDialog delivery={d} onClose={() => setOpen(false)} />}
    </>
  );
}

function useNow(everyMs: number): number {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), everyMs);
    return () => clearInterval(id);
  }, [everyMs]);
  return now;
}

function ReportDialog({ delivery: d, onClose }: { delivery: RiderDelivery; onClose: () => void }) {
  const { t } = useTranslation(['rider', 'errors']);
  const fmt = useFormatters();
  const now = useNow(5_000);
  const report = useReportUndeliverable(d.id);
  const [key] = useState(newIdempotencyKey);
  const [reason, setReason] = useState('');
  const [note, setNote] = useState('');
  const [errors, setErrors] = useState<{ reason?: string; note?: string }>({});
  const { callAttempts, callsRequired, waitUntil } = d.undeliverable;
  const waiting = !!waitUntil && now < new Date(waitUntil).getTime();
  // "Doesn't answer" counts only after real tries; the server checks the same two things.
  const blocked = reason === 'CUSTOMER_UNREACHABLE' && (callAttempts < callsRequired || waiting);
  const needsNote = NEEDS_NOTE.has(reason);

  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    const next: typeof errors = {};
    if (!reason) next.reason = t('rider:delivery.cant.pick');
    if (needsNote && !note.trim()) next.note = t('rider:delivery.cant.noteNeeded');
    setErrors(next);
    if (blocked || next.reason || next.note) return;
    report.mutate({ reasonCode: reason, note: note.trim() || null, key }, { onSuccess: onClose });
  };

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('rider:delivery.cant.title')}
      description={t('rider:delivery.cant.body')}
    >
      <form noValidate onSubmit={onSubmit} className="flex flex-col gap-4">
        <RadioGroup
          label={t('rider:delivery.cant.reason')}
          options={REASONS.map((r) => ({
            value: r,
            label: t(`rider:delivery.cant.reasons.${r}`),
          }))}
          value={reason}
          onValueChange={setReason}
        />
        {errors.reason && !reason && (
          <p role="alert" className="font-medium text-danger">
            {errors.reason}
          </p>
        )}
        {blocked && (
          <div
            role="status"
            className="flex flex-col gap-1 rounded-md bg-surface-muted p-3 text-fg"
          >
            {callAttempts < callsRequired && (
              <p>{t('rider:delivery.cant.calls', { done: callAttempts, need: callsRequired })}</p>
            )}
            {waiting && <p>{t('rider:delivery.cant.wait', { time: fmt.time(waitUntil) })}</p>}
          </div>
        )}
        <Field
          label={t(needsNote ? 'rider:delivery.cant.note' : 'rider:delivery.cant.noteOptional')}
          error={errors.note}
        >
          {(field) => (
            <textarea
              {...field}
              className={`${inputClass} min-h-20 py-2`}
              value={note}
              maxLength={500}
              onChange={(e) => setNote(e.target.value)}
            />
          )}
        </Field>
        {report.error && (
          <p role="alert" className="font-medium text-danger">
            {errorMessage(report.error, t)}
          </p>
        )}
        <Button type="submit" size="lg" loading={report.isPending} disabled={blocked}>
          {t('rider:delivery.cant.send')}
        </Button>
        <Button type="button" variant="secondary" onClick={onClose}>
          {t('rider:delivery.cant.back')}
        </Button>
      </form>
    </Dialog>
  );
}
