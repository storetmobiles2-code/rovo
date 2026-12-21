import { Link } from '@tanstack/react-router';
import { ChevronLeft } from 'lucide-react';
import { type FormEvent, type ReactNode, useState } from 'react';
import { isApiError, type RiderProfile } from '@rovo/api-client';
import { hasAnyRole, useMe } from '@rovo/auth';
import { useFormatters, useTranslation } from '@rovo/i18n';
import {
  Button,
  Card,
  Dialog,
  ErrorState,
  Field,
  Input,
  inputClass,
  SkeletonList,
  toast,
} from '@rovo/ui';
import { formatIndianMobile, newIdempotencyKey, rupeesToPaise } from '@rovo/utils';
import { ConfirmDialog, ReasonDialog } from '../restaurants/dialogs';
import { useStepUp } from '../step-up';
import { type RiderAction, useAdminRider, useRiderAction } from './api';
import { RiderDocumentsCard } from './documents';
import { failure } from './failure';
import { RiderStateBadge, RiderStatusBadge } from './status';

/** Roles the API lets act on delivery partners (backend `opsRoles`). */
const OPERATORS = ['ADMIN_SUPER', 'ADMIN_OPS'] as const;
const SUSPEND_CODES = [
  'SAFETY',
  'FRAUD',
  'CASH_NOT_DEPOSITED',
  'POLICY_VIOLATION',
  'DOCUMENTS_EXPIRED',
  'OTHER',
];

type Wrap = <T>(fn: () => Promise<T>) => Promise<T>;

export function RiderDetailScreen({ riderId }: { riderId: string }) {
  const { t } = useTranslation(['admin', 'common', 'errors']);
  const query = useAdminRider(riderId);
  return (
    <section
      data-testid="rider-detail-screen"
      aria-labelledby="screen-title"
      className="mx-auto flex w-full max-w-5xl flex-col gap-4"
    >
      <Link
        to="/riders"
        className="inline-flex min-h-11 items-center gap-1 self-start font-semibold text-link"
      >
        <ChevronLeft aria-hidden className="size-5" />
        {t('admin:riderDetail.back')}
      </Link>
      {query.data ? (
        <Detail rider={query.data} />
      ) : (
        <>
          <h1 id="screen-title" className="text-2xl font-semibold text-fg">
            {t('admin:screens.riderDetail.title')}
          </h1>
          {query.isPending ? (
            <SkeletonList rows={6} />
          ) : (
            <ErrorState error={query.error} onRetry={() => void query.refetch()} />
          )}
        </>
      )}
    </section>
  );
}

function Detail({ rider: r }: { rider: RiderProfile }) {
  const { t } = useTranslation(['admin', 'common']);
  const fmt = useFormatters();
  const canAct = hasAnyRole(useMe(), OPERATORS);
  const stepUp = useStepUp();
  const notSet = t('admin:riderDetail.notSet');
  const name = r.name || r.legalName || t('admin:ridersScreen.unnamed');
  const a = r.availability;
  return (
    <>
      <div className="flex flex-wrap items-center gap-3">
        <h1 id="screen-title" className="text-2xl font-semibold text-fg">
          {name}
        </h1>
        <RiderStatusBadge status={r.status} />
        {a && <RiderStateBadge state={a.state} />}
      </div>
      {r.statusReason && (
        <Card>
          <Fact label={t('admin:riderDetail.statusReason')}>{r.statusReason}</Fact>
        </Card>
      )}
      <div className="grid gap-4 lg:grid-cols-2">
        <Card as="section" aria-labelledby="profile-heading">
          <h2 id="profile-heading" className="mb-3 text-lg font-semibold text-fg">
            {t('admin:riderDetail.profile')}
          </h2>
          <dl className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <Fact label={t('admin:riderDetail.phone')}>
              {r.phone ? formatIndianMobile(r.phone) : notSet}
            </Fact>
            <Fact label={t('admin:riderDetail.legalName')}>{r.legalName ?? notSet}</Fact>
            <Fact label={t('admin:riderDetail.dateOfBirth')}>
              {r.dateOfBirth ? fmt.date(r.dateOfBirth) : notSet}
            </Fact>
            <Fact label={t('admin:riderDetail.vehicle')}>
              {[t(`admin:vehicleType.${r.vehicleType}`), r.vehicleRegNo]
                .filter(Boolean)
                .join(' · ')}
            </Fact>
            <Fact label={t('admin:riderDetail.residence')}>
              {[r.residentialDistrict, r.residentialState].filter(Boolean).join(', ') || notSet}
            </Fact>
            <Fact label={t('admin:riderDetail.gigId')}>
              {r.portalWorkerIdLast4
                ? t('admin:riderDetail.endingIn', { last4: r.portalWorkerIdLast4 })
                : notSet}
            </Fact>
            <Fact label={t('admin:riderDetail.emergency')}>
              {`${r.emergencyContact.name} · ${formatIndianMobile(r.emergencyContact.phone)}`}
            </Fact>
            <Fact label={t('admin:riderDetail.appliedAt')}>{fmt.date(r.createdAt)}</Fact>
            <Fact label={t('admin:riderDetail.approvedAt')}>
              {r.approvedAt ? fmt.date(r.approvedAt) : notSet}
            </Fact>
          </dl>
        </Card>
        <div className="flex flex-col gap-4">
          <Actions rider={r} name={name} canAct={canAct} wrap={stepUp.run} />
          {r.documents && (
            <RiderDocumentsCard
              riderId={r.id}
              name={name}
              documents={r.documents}
              canReview={canAct}
              wrap={stepUp.run}
            />
          )}
          {a && (
            <Card as="section" aria-labelledby="cash-heading" className="flex flex-col gap-3">
              <h2 id="cash-heading" className="text-lg font-semibold text-fg">
                {t('admin:riderDetail.cash')}
              </h2>
              <dl className="grid grid-cols-2 gap-3">
                <Fact label={t('admin:riderDetail.cashInHand')}>{fmt.money(a.cashInHand)}</Fact>
                <Fact label={t('admin:riderDetail.cashLimit')}>{fmt.money(r.cashLimit)}</Fact>
              </dl>
              {a.codBlocked && (
                <p className="font-medium text-danger">{t('admin:riderDetail.codBlocked')}</p>
              )}
              {canAct && <CashButton rider={r} name={name} />}
            </Card>
          )}
        </div>
      </div>
      {stepUp.dialog}
    </>
  );
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col">
      <dt className="text-sm text-fg-muted">{label}</dt>
      <dd className="break-words whitespace-pre-line text-fg">{children}</dd>
    </div>
  );
}

type Open = 'approve' | 'changes' | 'reject' | 'suspend' | 'reinstate' | null;

function Actions({
  rider: r,
  name,
  canAct,
  wrap,
}: {
  rider: RiderProfile;
  name: string;
  canAct: boolean;
  wrap: Wrap;
}) {
  const { t } = useTranslation(['admin', 'common', 'errors']);
  const [open, setOpen] = useState<Open>(null);
  const [key, setKey] = useState(newIdempotencyKey);
  const action = useRiderAction(r.id, wrap);
  const show = (o: Open) => {
    action.reset();
    setKey(newIdempotencyKey());
    setOpen(o);
  };
  const run = (a: RiderAction, done: string) =>
    action.mutate(
      { action: a, key },
      {
        onSuccess: () => {
          setOpen(null);
          toast({ title: done, tone: 'success' });
        },
      },
    );
  const available: Exclude<Open, null>[] =
    r.status === 'UNDER_REVIEW'
      ? ['approve', 'changes', 'reject']
      : r.status === 'APPLIED' || r.status === 'CHANGES_REQUESTED'
        ? ['reject']
        : r.status === 'ACTIVE'
          ? ['suspend']
          : r.status === 'SUSPENDED'
            ? ['reinstate']
            : [];
  const labels: Record<Exclude<Open, null>, string> = {
    approve: t('admin:riderActions.approve'),
    changes: t('admin:riderActions.changes'),
    reject: t('admin:riderActions.reject'),
    suspend: t('admin:riderActions.suspend'),
    reinstate: t('admin:riderActions.reinstate'),
  };
  const missing =
    isApiError(action.error) &&
    action.error.code === 'KYC_INCOMPLETE' &&
    Array.isArray(action.error.problem.missing)
      ? (action.error.problem.missing as string[])
      : [];
  const error = failure(action.error, t);

  return (
    <Card as="section" aria-labelledby="actions-heading" className="flex flex-col gap-3">
      <h2 id="actions-heading" className="text-lg font-semibold text-fg">
        {t('admin:riderActions.title')}
      </h2>
      {!canAct ? (
        <p className="text-fg-muted">{t('admin:riderActions.readOnly')}</p>
      ) : available.length === 0 ? (
        <p className="text-fg-muted">{t('admin:riderActions.noActions')}</p>
      ) : (
        <div className="flex flex-wrap gap-2">
          {available.map((o) => (
            <Button
              key={o}
              variant={
                o === 'approve' || o === 'reinstate'
                  ? 'primary'
                  : o === 'changes'
                    ? 'secondary'
                    : 'danger'
              }
              onClick={() => show(o)}
            >
              {labels[o]}
            </Button>
          ))}
        </div>
      )}
      {open === 'approve' && (
        <ConfirmDialog
          title={t('admin:riderActions.approveTitle', { name })}
          description={t('admin:riderActions.approveBody')}
          confirmLabel={labels.approve}
          pending={action.isPending}
          error={missing.length ? null : error}
          onConfirm={() => run({ kind: 'approve' }, t('admin:riderActions.approved', { name }))}
          onClose={() => setOpen(null)}
        >
          {missing.length > 0 && (
            <div role="alert" className="text-fg">
              <p className="font-semibold">{t('admin:riderActions.missing')}</p>
              <ul className="mt-1 list-disc ps-5">
                {missing.map((m) => (
                  <li key={m}>{t([`admin:riderActions.missingItems.${m}`, m])}</li>
                ))}
              </ul>
            </div>
          )}
        </ConfirmDialog>
      )}
      {open === 'changes' && (
        <ReasonDialog
          title={t('admin:riderActions.changesTitle', { name })}
          description={t('admin:riderActions.changesBody')}
          textLabel={t('admin:riderActions.changesReason')}
          textHint={t('admin:riderActions.changesHint')}
          minLength={5}
          confirmLabel={labels.changes}
          pending={action.isPending}
          error={error}
          onConfirm={(v) =>
            run({ kind: 'changes', reason: v.text }, t('admin:riderActions.changesSent', { name }))
          }
          onClose={() => setOpen(null)}
        />
      )}
      {open === 'reject' && (
        <ReasonDialog
          title={t('admin:riderActions.rejectTitle', { name })}
          textLabel={t('admin:riderActions.rejectReason')}
          textHint={t('admin:riderActions.reasonHint')}
          minLength={3}
          confirmLabel={labels.reject}
          danger
          pending={action.isPending}
          error={error}
          onConfirm={(v) =>
            run({ kind: 'reject', reason: v.text }, t('admin:riderActions.rejected'))
          }
          onClose={() => setOpen(null)}
        />
      )}
      {open === 'suspend' && (
        <ReasonDialog
          title={t('admin:riderActions.suspendTitle', { name })}
          description={t('admin:riderActions.suspendBody')}
          codes={SUSPEND_CODES.map((c) => ({
            value: c,
            label: t(`admin:riderSuspendReasons.${c}`),
          }))}
          textLabel={t('admin:riderActions.note')}
          textHint={t('admin:riderActions.noteHint')}
          minLength={0}
          confirmLabel={labels.suspend}
          danger
          pending={action.isPending}
          error={error}
          onConfirm={(v) =>
            run(
              { kind: 'suspend', reasonCode: v.reasonCode, note: v.text || null },
              t('admin:riderActions.suspended', { name }),
            )
          }
          onClose={() => setOpen(null)}
        />
      )}
      {open === 'reinstate' && (
        <ReasonDialog
          title={t('admin:riderActions.reinstateTitle', { name })}
          textLabel={t('admin:riderActions.reinstateReason')}
          textHint={t('admin:riderActions.reasonHint')}
          minLength={3}
          confirmLabel={labels.reinstate}
          pending={action.isPending}
          error={error}
          onConfirm={(v) =>
            run({ kind: 'reinstate', reason: v.text }, t('admin:riderActions.reinstated', { name }))
          }
          onClose={() => setOpen(null)}
        />
      )}
    </Card>
  );
}

/** Records cash a partner handed in (or corrects the balance) with a reason for the audit log. */
function CashButton({ rider: r, name }: { rider: RiderProfile; name: string }) {
  const { t } = useTranslation(['admin', 'common', 'errors']);
  const fmt = useFormatters();
  const [open, setOpen] = useState(false);
  const [key, setKey] = useState(newIdempotencyKey);
  const [direction, setDirection] = useState<'DECREASE' | 'INCREASE'>('DECREASE');
  const [amount, setAmount] = useState('');
  const [reason, setReason] = useState('');
  const [errors, setErrors] = useState<{ amount?: string; reason?: string }>({});
  const action = useRiderAction(r.id, (fn) => fn());
  const show = () => {
    action.reset();
    setKey(newIdempotencyKey());
    setDirection('DECREASE');
    setAmount('');
    setReason('');
    setErrors({});
    setOpen(true);
  };
  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    const paise = rupeesToPaise(amount);
    const trimmed = reason.trim();
    const next: { amount?: string; reason?: string } = {};
    if (paise === null || paise <= 0) next.amount = t('admin:cashDialog.amountInvalid');
    if (trimmed.length < 3) next.reason = t('admin:restaurantActions.fieldErrors.TOO_SHORT');
    setErrors(next);
    if (next.amount || next.reason || paise === null) return;
    action.mutate(
      { action: { kind: 'cash', direction, amountPaise: paise, reason: trimmed }, key },
      {
        onSuccess: (rider) => {
          setOpen(false);
          toast({
            title: t('admin:cashDialog.saved', {
              name,
              amount: rider.availability ? fmt.money(rider.availability.cashInHand) : '',
            }),
            tone: 'success',
          });
        },
      },
    );
  };
  const error = failure(action.error, t);
  return (
    <>
      <Button variant="secondary" className="self-start" onClick={show}>
        {t('admin:cashDialog.open')}
      </Button>
      {open && (
        <Dialog
          open
          onOpenChange={(o) => {
            if (!o) setOpen(false);
          }}
          title={t('admin:cashDialog.title', { name })}
          description={t('admin:cashDialog.body')}
        >
          <form noValidate onSubmit={onSubmit} className="flex flex-col gap-4">
            <fieldset className="flex flex-col gap-2">
              <legend className="mb-1 font-semibold text-fg">{t('admin:cashDialog.kind')}</legend>
              {(['DECREASE', 'INCREASE'] as const).map((d) => (
                <label key={d} className="flex min-h-11 items-center gap-2 text-fg">
                  <input
                    type="radio"
                    name="direction"
                    value={d}
                    checked={direction === d}
                    onChange={() => setDirection(d)}
                    className="size-5"
                  />
                  {t(`admin:cashDialog.${d}`)}
                </label>
              ))}
            </fieldset>
            <Input
              label={t('admin:cashDialog.amount')}
              inputMode="decimal"
              value={amount}
              error={errors.amount}
              onChange={(e) => setAmount(e.target.value)}
            />
            <Field label={t('admin:cashDialog.reason')} error={errors.reason}>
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
            {error && (
              <p role="alert" className="font-medium text-danger">
                {error}
              </p>
            )}
            <div className="flex flex-wrap justify-end gap-2">
              <Button type="button" variant="secondary" onClick={() => setOpen(false)}>
                {t('common:actions.cancel')}
              </Button>
              <Button type="submit" loading={action.isPending}>
                {t('admin:cashDialog.save')}
              </Button>
            </div>
          </form>
        </Dialog>
      )}
    </>
  );
}
