import { Eye } from 'lucide-react';
import { useEffect, useState } from 'react';
import { type RiderDocument, type RiderDocuments } from '@rovo/api-client';
import { useFormatters, useTranslation } from '@rovo/i18n';
import { Badge, type BadgeTone, Button, Card, Dialog, toast } from '@rovo/ui';
import { ReasonDialog } from '../restaurants/dialogs';
import { useRiderDocDecision, useRiderDocImage } from './api';
import { failure } from './failure';

type Wrap = <T>(fn: () => Promise<T>) => Promise<T>;

const DOC_TONE: Record<RiderDocument['status'], BadgeTone> = {
  PENDING: 'info',
  APPROVED: 'success',
  REJECTED: 'danger',
  SUPERSEDED: 'neutral',
};

const NEED_TONE: Record<RiderDocuments['requirements'][number]['status'], BadgeTone> = {
  MISSING: 'warning',
  PENDING: 'info',
  APPROVED: 'success',
  REJECTED: 'danger',
};

/**
 * A partner's documents: what their vehicle needs, then each photo with view (step-up, audited),
 * approve and reject.
 */
export function RiderDocumentsCard({
  riderId,
  name,
  documents,
  canReview,
  wrap,
}: {
  riderId: string;
  name: string;
  documents: RiderDocuments;
  canReview: boolean;
  wrap: Wrap;
}) {
  const { t } = useTranslation(['admin', 'common', 'errors']);
  const fmt = useFormatters();
  const image = useRiderDocImage(wrap);
  const decision = useRiderDocDecision(riderId);
  const [viewing, setViewing] = useState<{ doc: RiderDocument; url: string } | null>(null);
  const [rejecting, setRejecting] = useState<RiderDocument | null>(null);
  const docName = (d: RiderDocument) => t(`admin:riderDocs.types.${d.docType}`);

  // Object URLs keep the image in memory until revoked; drop it as soon as the viewer closes.
  useEffect(() => () => (viewing ? URL.revokeObjectURL(viewing.url) : undefined), [viewing]);

  const view = (doc: RiderDocument) =>
    image.mutate(doc.id, {
      onSuccess: (blob) => setViewing({ doc, url: URL.createObjectURL(blob) }),
    });
  const decide = (doc: RiderDocument, approved: boolean, reason?: string) =>
    decision.mutate(
      { docId: doc.id, decision: approved ? 'APPROVED' : 'REJECTED', reason },
      {
        onSuccess: () => {
          setRejecting(null);
          toast({
            title: t(approved ? 'admin:kyc.approved' : 'admin:kyc.rejected', { doc: docName(doc) }),
            tone: 'success',
          });
        },
      },
    );
  const viewError = failure(image.error, t);
  const decisionError = failure(decision.error, t);

  return (
    <Card as="section" aria-labelledby="docs-heading" className="flex flex-col gap-3">
      <h2 id="docs-heading" className="text-lg font-semibold text-fg">
        {t('admin:riderDocs.title')}
      </h2>
      <ul aria-label={t('admin:riderDocs.needs')} className="flex flex-wrap gap-2">
        {documents.requirements.map((req) => (
          <li key={req.code}>
            <Badge tone={NEED_TONE[req.status]}>
              {t('admin:riderDocs.need', {
                doc: t(`admin:riderDocs.requirements.${req.code}`),
                status: t(`admin:riderDocs.needStatus.${req.status}`),
              })}
            </Badge>
          </li>
        ))}
      </ul>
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
      {documents.items.length === 0 ? (
        <p className="text-fg-muted">{t('admin:riderDocs.none')}</p>
      ) : (
        <ul className="flex flex-col divide-y divide-border-subtle">
          {documents.items.map((d) => (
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
            alt={t('admin:riderDocs.imageAlt', { doc: docName(viewing.doc), name })}
            className="max-h-[70dvh] w-full object-contain"
          />
        </Dialog>
      )}
      {rejecting && (
        <ReasonDialog
          title={t('admin:kyc.rejectTitle', { doc: docName(rejecting) })}
          textLabel={t('admin:riderDocs.rejectReason')}
          textHint={t('admin:riderDocs.rejectHint')}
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
