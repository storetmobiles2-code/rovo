import { Camera } from 'lucide-react';
import { useId, useRef, useState } from 'react';
import {
  type RiderDocType,
  type RiderDocument,
  type RiderDocumentRequirement,
  type RiderDocuments,
} from '@rovo/api-client';
import { useFormatters, useTranslation } from '@rovo/i18n';
import { Badge, type BadgeTone, Button, Card, Field, inputClass, toast } from '@rovo/ui';
import { errorMessage } from './lib/errors';
import { uploadFailureKey, useDocumentUpload } from './upload';

const TONE: Record<RiderDocumentRequirement['status'], BadgeTone> = {
  MISSING: 'neutral',
  PENDING: 'info',
  APPROVED: 'success',
  REJECTED: 'danger',
};

/**
 * The applicant's required documents, one card each. While the application is editable each
 * card takes a photo; otherwise it shows where each document stands.
 */
export function DocumentList({ docs, editable }: { docs: RiderDocuments; editable: boolean }) {
  const { t } = useTranslation('rider');
  const upload = useDocumentUpload();
  const [active, setActive] = useState<string | null>(null);
  const [failed, setFailed] = useState<{ code: string; message: string } | null>(null);

  const start = (code: string, docType: RiderDocType, file: File) => {
    setActive(code);
    setFailed(null);
    upload.mutate(
      { docType, file },
      {
        onSuccess: () =>
          toast({
            title: t('onboarding.docs.uploaded', { doc: t(`onboarding.docs.types.${docType}`) }),
            tone: 'success',
          }),
        onError: (error) => {
          const key = uploadFailureKey(error);
          setFailed({
            code,
            message: key
              ? t([`onboarding.docs.errors.${key}`, 'onboarding.docs.errors.UPLOAD_FAILED'])
              : errorMessage(error, t),
          });
        },
        onSettled: () => setActive(null),
      },
    );
  };

  const statusText =
    upload.phase === 'preparing'
      ? t('onboarding.docs.preparing')
      : upload.phase === 'uploading' || upload.phase === 'saving'
        ? t('onboarding.docs.uploading', { percent: Math.round(upload.progress * 100) })
        : '';

  return (
    <section aria-labelledby="docs-heading" className="flex flex-col gap-3">
      <div>
        <h2 id="docs-heading" className="text-lg font-semibold text-fg">
          {t('onboarding.docs.title')}
        </h2>
        {editable && <p className="text-fg-muted">{t('onboarding.docs.intro')}</p>}
      </div>
      <ul className="flex flex-col gap-3">
        {docs.requirements.map((req) => (
          <li key={req.code}>
            <RequirementCard
              requirement={req}
              docs={docs.items.filter((d) => req.docTypes.includes(d.docType))}
              editable={editable}
              disabled={upload.isPending}
              uploading={active === req.code ? statusText : ''}
              progress={
                active === req.code && upload.phase !== 'preparing' ? upload.progress : null
              }
              error={failed?.code === req.code ? failed.message : null}
              onFile={(docType, file) => start(req.code, docType, file)}
            />
          </li>
        ))}
      </ul>
    </section>
  );
}

interface CardProps {
  requirement: RiderDocumentRequirement;
  docs: RiderDocument[];
  editable: boolean;
  disabled: boolean;
  uploading: string;
  progress: number | null;
  error: string | null;
  onFile: (docType: RiderDocType, file: File) => void;
}

function RequirementCard({
  requirement: req,
  docs,
  editable,
  disabled,
  uploading,
  progress,
  error,
  onFile,
}: CardProps) {
  const { t } = useTranslation('rider');
  const fmt = useFormatters();
  const id = useId();
  const input = useRef<HTMLInputElement>(null);
  const [docType, setDocType] = useState<RiderDocType>(
    docs[0]?.docType ?? req.docTypes[0] ?? 'SELFIE',
  );
  const name = t(`onboarding.docs.requirements.${req.code}`);
  const latest = docs[0];
  const selfie = req.code === 'SELFIE';
  return (
    <Card as="article" aria-labelledby={`${id}-name`} className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 id={`${id}-name`} className="text-base font-semibold text-fg">
          {name}
        </h3>
        <Badge tone={TONE[req.status]}>{t(`onboarding.docs.status.${req.status}`)}</Badge>
      </div>
      <p className="text-sm text-fg-muted">{t(`onboarding.docs.hints.${req.code}`)}</p>
      {latest && (
        <p className="text-sm text-fg-muted">
          {t('onboarding.docs.filed', {
            doc: t(`onboarding.docs.types.${latest.docType}`),
            date: fmt.date(latest.createdAt),
          })}
        </p>
      )}
      {latest?.status === 'REJECTED' && latest.rejectionReason && (
        <p className="text-sm text-danger">
          {t('onboarding.docs.rejectedReason', { reason: latest.rejectionReason })}
        </p>
      )}
      {editable && req.docTypes.length > 1 && (
        <Field label={t('onboarding.docs.which')}>
          {(field) => (
            <select
              {...field}
              className={inputClass}
              value={docType}
              onChange={(e) => setDocType(e.target.value as RiderDocType)}
            >
              {req.docTypes.map((d) => (
                <option key={d} value={d}>
                  {t(`onboarding.docs.types.${d}`)}
                </option>
              ))}
            </select>
          )}
        </Field>
      )}
      {editable && req.status !== 'APPROVED' && (
        <>
          <input
            ref={input}
            type="file"
            accept="image/*"
            capture={selfie ? 'user' : 'environment'}
            className="sr-only"
            tabIndex={-1}
            aria-hidden
            data-testid={`file-${req.code}`}
            onChange={(e) => {
              const file = e.target.files?.[0];
              e.target.value = '';
              if (file) onFile(docType, file);
            }}
          />
          <Button
            variant="secondary"
            leadingIcon={<Camera aria-hidden />}
            onClick={() => input.current?.click()}
            disabled={disabled}
            loading={!!uploading}
            aria-describedby={`${id}-name`}
          >
            {latest ? t('onboarding.docs.replace') : t('onboarding.docs.choose')}
          </Button>
        </>
      )}
      <div aria-live="polite" className="flex flex-col gap-1">
        {uploading && <p className="text-sm text-fg">{uploading}</p>}
        {progress !== null && uploading && (
          <progress
            className="h-2 w-full accent-primary"
            value={Math.round(progress * 100)}
            max={100}
            aria-label={uploading}
          />
        )}
      </div>
      {error && (
        <p role="alert" className="text-sm font-medium text-danger">
          {error}
        </p>
      )}
    </Card>
  );
}
