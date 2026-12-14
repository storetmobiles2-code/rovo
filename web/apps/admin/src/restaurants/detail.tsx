import { Link } from '@tanstack/react-router';
import { ChevronLeft, Eye } from 'lucide-react';
import { type ReactNode, useEffect, useState } from 'react';
import { type AdminRestaurant, isApiError, type KycDocument } from '@rovo/api-client';
import { hasAnyRole, useMe } from '@rovo/auth';
import { useFormatters, useTranslation } from '@rovo/i18n';
import {
  Badge,
  type BadgeTone,
  Button,
  Card,
  Dialog,
  ErrorState,
  SkeletonList,
  toast,
} from '@rovo/ui';
import { formatIndianMobile, newIdempotencyKey } from '@rovo/utils';
import { isStepUpCancelled, useStepUp } from '../step-up';
import {
  type RestaurantAction,
  useAdminRestaurant,
  useKycDecision,
  useKycImage,
  useRestaurantAction,
} from './api';
import { ConfirmDialog, ReasonDialog } from './dialogs';
import { StatusBadge } from './status';

/** Roles the API lets review restaurants and KYC documents (backend `reviewRoles`). */
const REVIEWERS = ['ADMIN_SUPER', 'ADMIN_OPS'] as const;
const REJECT_CODES = [
  'FSSAI_INVALID',
  'DOCUMENTS_UNCLEAR',
  'OUTSIDE_SERVICE_AREA',
  'DUPLICATE',
  'RESTRICTED_ITEMS',
  'OTHER',
];
const SUSPEND_CODES = [
  'FSSAI_EXPIRED',
  'FOOD_SAFETY',
  'FRAUD',
  'POLICY_VIOLATION',
  'QUALITY',
  'OTHER',
];

type Translate = (key: string[]) => string;

function failure(error: unknown, t: Translate): string | null {
  if (!error || isStepUpCancelled(error)) return null;
  if (isApiError(error)) {
    const field = error.fieldErrors[0];
    if (field)
      return t([`admin:restaurantActions.fieldErrors.${field.code}`, 'errors:VALIDATION_FAILED']);
    return t([`errors:${error.code}`, 'errors:generic']);
  }
  return t(['errors:generic']);
}

export function RestaurantDetailScreen({ restaurantId }: { restaurantId: string }) {
  const { t } = useTranslation(['admin', 'common', 'errors']);
  const query = useAdminRestaurant(restaurantId);
  return (
    <section
      data-testid="restaurant-detail-screen"
      aria-labelledby="screen-title"
      className="mx-auto flex w-full max-w-5xl flex-col gap-4"
    >
      <Link
        to="/restaurants"
        className="inline-flex min-h-11 items-center gap-1 self-start font-semibold text-link"
      >
        <ChevronLeft aria-hidden className="size-5" />
        {t('admin:restaurantDetail.back')}
      </Link>
      {query.data ? (
        <Detail restaurant={query.data} />
      ) : (
        <>
          <h1 id="screen-title" className="text-2xl font-semibold text-fg">
            {t('admin:screens.restaurantDetail.title')}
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

function Detail({ restaurant: r }: { restaurant: AdminRestaurant }) {
  const { t } = useTranslation(['admin', 'common', 'errors']);
  const fmt = useFormatters();
  const canReview = hasAnyRole(useMe(), REVIEWERS);
  const stepUp = useStepUp();
  const notSet = t('admin:restaurantDetail.notSet');
  const date = (v: string | null | undefined) => (v ? fmt.date(v) : notSet);
  return (
    <>
      <div className="flex flex-wrap items-center gap-3">
        <h1 id="screen-title" className="text-2xl font-semibold text-fg">
          {r.name}
        </h1>
        <StatusBadge status={r.status} />
      </div>
      {(r.reviewNote || r.statusReason) && (
        <Card className="flex flex-col gap-2">
          {r.reviewNote && (
            <Fact label={t('admin:restaurantDetail.reviewNote')}>{r.reviewNote}</Fact>
          )}
          {r.statusReason && (
            <Fact label={t('admin:restaurantDetail.statusReason')}>{r.statusReason}</Fact>
          )}
        </Card>
      )}
      <div className="grid gap-4 lg:grid-cols-2">
        <Card as="section" aria-labelledby="profile-heading">
          <h2 id="profile-heading" className="mb-3 text-lg font-semibold text-fg">
            {t('admin:restaurantDetail.profile')}
          </h2>
          <dl className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <Fact label={t('admin:restaurantDetail.owner')}>
              {r.owner
                ? [r.owner.name, r.owner.phone && formatIndianMobile(r.owner.phone)]
                    .filter(Boolean)
                    .join(' · ') || r.owner.userId
                : t('admin:restaurantDetail.noOwner')}
            </Fact>
            <Fact label={t('admin:restaurantDetail.legalName')}>{r.legalName ?? notSet}</Fact>
            <Fact label={t('admin:restaurantDetail.phone')}>{formatIndianMobile(r.phone)}</Fact>
            <Fact label={t('admin:restaurantDetail.address')}>{r.addressLine}</Fact>
            <Fact label={t('admin:restaurantDetail.pinCode')}>{r.pinCode}</Fact>
            <Fact label={t('admin:restaurantDetail.dietType')}>
              {t(`admin:restaurantDetail.diet.${r.dietType}`)}
            </Fact>
            <Fact label={t('admin:restaurantDetail.cuisines')}>
              {r.cuisineCodes.join(', ') || notSet}
            </Fact>
            <Fact label={t('admin:restaurantDetail.fssai')}>{r.fssaiLicenseNo ?? notSet}</Fact>
            <Fact label={t('admin:restaurantDetail.fssaiValidUntil')}>
              {date(r.fssaiValidUntil)}
            </Fact>
            <Fact label={t('admin:restaurantDetail.agreement')}>
              {r.agreementVersion ?? notSet}
            </Fact>
            <Fact label={t('admin:restaurantDetail.submittedAt')}>{date(r.submittedAt)}</Fact>
            <Fact label={t('admin:restaurantDetail.approvedAt')}>{date(r.approvedAt)}</Fact>
            <Fact label={t('admin:restaurantDetail.zone')}>
              {r.zoneId ? t('admin:restaurantDetail.hasZone') : t('admin:restaurantDetail.noZone')}
            </Fact>
            <Fact label={t('admin:restaurantDetail.radius')}>
              {t('admin:restaurantDetail.radiusValue', {
                km: fmt.number(r.maxDeliveryRadiusM / 1000),
              })}
            </Fact>
            <Fact label={t('admin:restaurantDetail.menuItems')}>{fmt.number(r.menuItems)}</Fact>
            <Fact label={t('admin:restaurantDetail.acceptingOrders')}>
              {r.acceptingOrders ? t('admin:restaurantDetail.yes') : t('admin:restaurantDetail.no')}
            </Fact>
          </dl>
        </Card>
        <div className="flex flex-col gap-4">
          <Actions restaurant={r} canReview={canReview} wrap={stepUp.run} />
          <KycDocuments restaurant={r} canReview={canReview} wrap={stepUp.run} />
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

// --- Decision -------------------------------------------------------------------------------

type Open = 'approve' | 'request-changes' | 'reject' | 'suspend' | 'reinstate' | null;
type Wrap = <T>(fn: () => Promise<T>) => Promise<T>;

function Actions({
  restaurant: r,
  canReview,
  wrap,
}: {
  restaurant: AdminRestaurant;
  canReview: boolean;
  wrap: Wrap;
}) {
  const { t } = useTranslation(['admin', 'common', 'errors']);
  const [open, setOpen] = useState<Open>(null);
  const [key, setKey] = useState(newIdempotencyKey);
  const action = useRestaurantAction(r.id, wrap);
  const show = (o: Open) => {
    action.reset();
    setKey(newIdempotencyKey());
    setOpen(o);
  };
  const run = (a: RestaurantAction, done: string) =>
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
    r.status === 'SUBMITTED'
      ? ['approve', 'request-changes', 'reject']
      : r.status === 'CHANGES_REQUESTED'
        ? ['reject']
        : r.status === 'ACTIVE'
          ? ['suspend']
          : r.status === 'SUSPENDED'
            ? ['reinstate']
            : [];
  const labels: Record<Exclude<Open, null>, string> = {
    approve: t('admin:restaurantActions.approve'),
    'request-changes': t('admin:restaurantActions.requestChanges'),
    reject: t('admin:restaurantActions.reject'),
    suspend: t('admin:restaurantActions.suspend'),
    reinstate: t('admin:restaurantActions.reinstate'),
  };
  const missing =
    isApiError(action.error) &&
    action.error.code === 'KYC_INCOMPLETE' &&
    Array.isArray(action.error.problem.missing)
      ? (action.error.problem.missing as string[])
      : [];
  const error = failure(action.error, t);
  const codes = (prefix: string, list: string[]) =>
    list.map((c) => ({ value: c, label: t(`admin:${prefix}.${c}`) }));

  return (
    <Card as="section" aria-labelledby="actions-heading" className="flex flex-col gap-3">
      <h2 id="actions-heading" className="text-lg font-semibold text-fg">
        {t('admin:restaurantActions.title')}
      </h2>
      {!canReview ? (
        <p className="text-fg-muted">{t('admin:restaurantActions.readOnly')}</p>
      ) : available.length === 0 ? (
        <p className="text-fg-muted">{t('admin:restaurantActions.noActions')}</p>
      ) : (
        <div className="flex flex-wrap gap-2">
          {available.map((a) => (
            <Button
              key={a}
              variant={
                a === 'approve' || a === 'reinstate'
                  ? 'primary'
                  : a === 'request-changes'
                    ? 'secondary'
                    : 'danger'
              }
              onClick={() => show(a)}
            >
              {labels[a]}
            </Button>
          ))}
        </div>
      )}
      {open === 'approve' && (
        <ConfirmDialog
          title={t('admin:restaurantActions.approveTitle', { name: r.name })}
          description={t('admin:restaurantActions.approveBody')}
          confirmLabel={labels.approve}
          pending={action.isPending}
          error={missing.length ? null : error}
          onConfirm={() =>
            run({ kind: 'approve' }, t('admin:restaurantActions.approved', { name: r.name }))
          }
          onClose={() => setOpen(null)}
        >
          {missing.length > 0 && (
            <div role="alert" className="text-fg">
              <p className="font-semibold">{t('admin:restaurantActions.missing')}</p>
              <ul className="mt-1 list-disc ps-5">
                {missing.map((m) => (
                  <li key={m}>{t([`admin:restaurantActions.missingItems.${m}`, m])}</li>
                ))}
              </ul>
            </div>
          )}
        </ConfirmDialog>
      )}
      {open === 'request-changes' && (
        <ReasonDialog
          title={t('admin:restaurantActions.requestChangesTitle', { name: r.name })}
          textLabel={t('admin:restaurantActions.requestChangesReason')}
          textHint={t('admin:restaurantActions.requestChangesHint')}
          minLength={3}
          confirmLabel={labels['request-changes']}
          pending={action.isPending}
          error={error}
          onConfirm={(v) =>
            run(
              { kind: 'request-changes', reason: v.text },
              t('admin:restaurantActions.changesRequested'),
            )
          }
          onClose={() => setOpen(null)}
        />
      )}
      {open === 'reject' && (
        <ReasonDialog
          title={t('admin:restaurantActions.rejectTitle', { name: r.name })}
          codes={codes('rejectReasons', REJECT_CODES)}
          textLabel={t('admin:restaurantActions.note')}
          textHint={t('admin:restaurantActions.noteHint')}
          minLength={0}
          confirmLabel={labels.reject}
          danger
          pending={action.isPending}
          error={error}
          onConfirm={(v) =>
            run(
              { kind: 'reject', reasonCode: v.reasonCode, note: v.text || null },
              t('admin:restaurantActions.rejected'),
            )
          }
          onClose={() => setOpen(null)}
        />
      )}
      {open === 'suspend' && (
        <ReasonDialog
          title={t('admin:restaurantActions.suspendTitle', { name: r.name })}
          description={t('admin:restaurantActions.suspendBody')}
          codes={codes('suspendReasons', SUSPEND_CODES)}
          textLabel={t('admin:restaurantActions.note')}
          textHint={t('admin:restaurantActions.noteHint')}
          minLength={0}
          confirmLabel={labels.suspend}
          danger
          pending={action.isPending}
          error={error}
          onConfirm={(v) =>
            run(
              { kind: 'suspend', reasonCode: v.reasonCode, note: v.text || null },
              t('admin:restaurantActions.suspended', { name: r.name }),
            )
          }
          onClose={() => setOpen(null)}
        />
      )}
      {open === 'reinstate' && (
        <ReasonDialog
          title={t('admin:restaurantActions.reinstateTitle', { name: r.name })}
          textLabel={t('admin:restaurantActions.reinstateReason')}
          minLength={3}
          confirmLabel={labels.reinstate}
          pending={action.isPending}
          error={error}
          onConfirm={(v) =>
            run(
              { kind: 'reinstate', reason: v.text },
              t('admin:restaurantActions.reinstated', { name: r.name }),
            )
          }
          onClose={() => setOpen(null)}
        />
      )}
    </Card>
  );
}

// --- KYC documents --------------------------------------------------------------------------

const DOC_TONE: Record<KycDocument['status'], BadgeTone> = {
  PENDING: 'info',
  APPROVED: 'success',
  REJECTED: 'danger',
  SUPERSEDED: 'neutral',
};

function KycDocuments({
  restaurant: r,
  canReview,
  wrap,
}: {
  restaurant: AdminRestaurant;
  canReview: boolean;
  wrap: Wrap;
}) {
  const { t } = useTranslation(['admin', 'common', 'errors']);
  const fmt = useFormatters();
  const docs = r.kycDocuments ?? [];
  const image = useKycImage(wrap);
  const decision = useKycDecision(r.id);
  const [viewing, setViewing] = useState<{ doc: KycDocument; url: string } | null>(null);
  const [rejecting, setRejecting] = useState<KycDocument | null>(null);
  const [key, setKey] = useState(newIdempotencyKey);
  const docName = (d: KycDocument) => t(`admin:kyc.types.${d.docType}`);

  // Object URLs keep the image in memory until revoked; drop it as soon as the viewer closes.
  useEffect(() => () => (viewing ? URL.revokeObjectURL(viewing.url) : undefined), [viewing]);

  const view = (doc: KycDocument) =>
    image.mutate(doc.id, {
      onSuccess: (blob) => setViewing({ doc, url: URL.createObjectURL(blob) }),
    });
  const decide = (doc: KycDocument, approved: boolean, reason?: string) => {
    decision.mutate(
      { docId: doc.id, decision: approved ? 'APPROVED' : 'REJECTED', reason, key },
      {
        onSuccess: () => {
          setRejecting(null);
          setKey(newIdempotencyKey());
          toast({
            title: t(approved ? 'admin:kyc.approved' : 'admin:kyc.rejected', { doc: docName(doc) }),
            tone: 'success',
          });
        },
      },
    );
  };
  const viewError = failure(image.error, t);
  const decisionError = failure(decision.error, t);

  return (
    <Card as="section" aria-labelledby="kyc-heading" className="flex flex-col gap-3">
      <h2 id="kyc-heading" className="text-lg font-semibold text-fg">
        {t('admin:kyc.title')}
      </h2>
      {viewError && (
        <p role="alert" className="font-medium text-danger">
          {viewError}
        </p>
      )}
      {decisionError && !rejecting && (
        <p role="alert" className="font-medium text-danger">
          {decisionError}
        </p>
      )}
      {docs.length === 0 ? (
        <p className="text-fg-muted">{t('admin:kyc.none')}</p>
      ) : (
        <ul className="flex flex-col divide-y divide-border-subtle">
          {docs.map((d) => (
            <li key={d.id} className="flex flex-col gap-2 py-3" aria-labelledby={`doc-${d.id}`}>
              <div className="flex flex-wrap items-center gap-2">
                <h3 id={`doc-${d.id}`} className="font-semibold text-fg">
                  {docName(d)}
                </h3>
                <Badge tone={DOC_TONE[d.status]}>{t(`admin:kyc.status.${d.status}`)}</Badge>
              </div>
              <p className="text-sm text-fg-muted">
                {[
                  t('admin:kyc.filed', { date: fmt.date(d.createdAt) }),
                  d.docNumberLast4 && t('admin:kyc.number', { last4: d.docNumberLast4 }),
                  d.validUntil && t('admin:kyc.validUntil', { date: fmt.date(d.validUntil) }),
                ]
                  .filter(Boolean)
                  .join(' · ')}
              </p>
              {d.rejectionReason && (
                <p className="text-sm text-danger">
                  {t('admin:kyc.reason', { reason: d.rejectionReason })}
                </p>
              )}
              <div className="flex flex-wrap gap-2">
                <Button
                  size="sm"
                  variant="secondary"
                  leadingIcon={<Eye aria-hidden />}
                  loading={image.isPending && image.variables === d.id}
                  disabled={image.isPending}
                  onClick={() => view(d)}
                >
                  {t('admin:kyc.view', { doc: docName(d) })}
                </Button>
                {canReview && d.status === 'PENDING' && (
                  <>
                    <Button
                      size="sm"
                      onClick={() => decide(d, true)}
                      loading={
                        decision.isPending && decision.variables?.docId === d.id && !rejecting
                      }
                    >
                      {t('admin:kyc.approve', { doc: docName(d) })}
                    </Button>
                    <Button
                      size="sm"
                      variant="danger"
                      onClick={() => {
                        decision.reset();
                        setRejecting(d);
                      }}
                    >
                      {t('admin:kyc.reject', { doc: docName(d) })}
                    </Button>
                  </>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}
      {viewing && (
        <Dialog
          open
          onOpenChange={(open) => {
            if (!open) setViewing(null);
          }}
          title={t('admin:kyc.viewTitle', { doc: docName(viewing.doc) })}
          description={t('admin:kyc.viewNote')}
          className="w-[min(96vw,56rem)]"
        >
          <img
            src={viewing.url}
            alt={t('admin:kyc.imageAlt', { doc: docName(viewing.doc), restaurant: r.name })}
            className="max-h-[70dvh] w-full object-contain"
          />
        </Dialog>
      )}
      {rejecting && (
        <ReasonDialog
          title={t('admin:kyc.rejectTitle', { doc: docName(rejecting) })}
          textLabel={t('admin:kyc.rejectReason')}
          textHint={t('admin:kyc.rejectHint')}
          minLength={5}
          confirmLabel={t('admin:kyc.reject', { doc: docName(rejecting) })}
          danger
          pending={decision.isPending}
          error={decisionError}
          onConfirm={(v) => decide(rejecting, false, v.text)}
          onClose={() => setRejecting(null)}
        />
      )}
    </Card>
  );
}
