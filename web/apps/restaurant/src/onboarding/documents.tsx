import { Link, useNavigate } from '@tanstack/react-router';
import { Camera } from 'lucide-react';
import { useId, useRef, useState } from 'react';
import { type KycDocType, type KycDocument, type PartnerRestaurant } from '@rovo/api-client';
import { useFormatters, useTranslation } from '@rovo/i18n';
import { Badge, type BadgeTone, Button, Card, Input, toast } from '@rovo/ui';
import { SignedIn } from '../guard';
import { errorMessage } from '../lib/errors';
import { QueryState, Screen } from '../lib/screen';
import {
  documentsComplete,
  isEditable,
  OPTIONAL_DOCS,
  REQUIRED_DOCS,
  useApplication,
  useDocuments,
} from './api';
import { uploadFailureKey, useKycUpload } from './upload';

const DOC_TONE: Record<KycDocument['status'], BadgeTone> = {
  PENDING: 'info',
  APPROVED: 'success',
  REJECTED: 'danger',
  SUPERSEDED: 'neutral',
};

export function DocumentsScreen({ restaurantId }: { restaurantId: string }) {
  return (
    <SignedIn>
      <DocumentsBody restaurantId={restaurantId} />
    </SignedIn>
  );
}

function DocumentsBody({ restaurantId }: { restaurantId: string }) {
  const { t } = useTranslation('restaurant');
  const navigate = useNavigate();
  const app = useApplication(restaurantId);
  const docs = useDocuments(restaurantId);
  const back = () => void navigate({ to: '/onboarding/$restaurantId', params: { restaurantId } });
  return (
    <Screen title={t('onboarding.docs.title')} testId="application-documents-screen" onBack={back}>
      {!app.data || !docs.data ? (
        <QueryState
          isPending={app.isPending || docs.isPending}
          error={app.error ?? docs.error}
          onRetry={() => {
            void app.refetch();
            void docs.refetch();
          }}
        />
      ) : (
        <DocumentList restaurant={app.data} docs={docs.data} />
      )}
    </Screen>
  );
}

function DocumentList({
  restaurant,
  docs,
}: {
  restaurant: PartnerRestaurant;
  docs: KycDocument[];
}) {
  const { t } = useTranslation('restaurant');
  const editable = isEditable(restaurant.status);
  const upload = useKycUpload(restaurant.id);
  const [active, setActive] = useState<KycDocType | null>(null);
  const [failed, setFailed] = useState<{ type: KycDocType; message: string } | null>(null);
  const [panNumber, setPanNumber] = useState('');

  const start = (docType: KycDocType, file: File) => {
    setActive(docType);
    setFailed(null);
    const docNumber = docType === 'PAN_CARD' ? panNumber.trim().toUpperCase() : '';
    upload.mutate(
      { docType, file, ...(docNumber.length >= 4 ? { docNumber } : {}) },
      {
        onSuccess: () =>
          toast({
            title: t('onboarding.docs.uploaded', { doc: t(`onboarding.docs.types.${docType}`) }),
            tone: 'success',
          }),
        onError: (error) => {
          const key = uploadFailureKey(error);
          setFailed({
            type: docType,
            message: key
              ? t([`onboarding.docs.errors.${key}`, 'onboarding.docs.errors.UPLOAD_FAILED'])
              : errorMessage(error, t),
          });
        },
        onSettled: () => setActive(null),
      },
    );
  };

  const busy = upload.isPending;
  const statusText =
    upload.phase === 'preparing'
      ? t('onboarding.docs.preparing')
      : upload.phase === 'uploading' || upload.phase === 'saving'
        ? t('onboarding.docs.uploading', { percent: Math.round(upload.progress * 100) })
        : '';

  return (
    <>
      <p className="text-fg">
        {editable
          ? t('onboarding.docs.intro')
          : t('onboarding.notEditable', { status: t(`onboarding.status.${restaurant.status}`) })}
      </p>
      <ul className="flex flex-col gap-3">
        {[...REQUIRED_DOCS, ...OPTIONAL_DOCS].map((type) => (
          <li key={type}>
            <DocumentCard
              type={type}
              required={(REQUIRED_DOCS as readonly string[]).includes(type)}
              docs={docs.filter((d) => d.docType === type && d.status !== 'SUPERSEDED')}
              editable={editable}
              disabled={busy}
              uploading={active === type ? statusText : ''}
              progress={active === type && upload.phase !== 'preparing' ? upload.progress : null}
              error={failed?.type === type ? failed.message : null}
              onFile={(file) => start(type, file)}
              panNumber={
                type === 'PAN_CARD' ? { value: panNumber, onChange: setPanNumber } : undefined
              }
            />
          </li>
        ))}
      </ul>
      {editable && documentsComplete(docs) && (
        <Button asChild size="lg">
          <Link to="/onboarding/$restaurantId/submit" params={{ restaurantId: restaurant.id }}>
            {t('onboarding.steps.submit')}
          </Link>
        </Button>
      )}
    </>
  );
}

interface DocumentCardProps {
  type: KycDocType;
  required: boolean;
  docs: KycDocument[];
  editable: boolean;
  disabled: boolean;
  uploading: string;
  progress: number | null;
  error: string | null;
  onFile: (file: File) => void;
  panNumber?: { value: string; onChange: (v: string) => void };
}

function DocumentCard({
  type,
  required,
  docs,
  editable,
  disabled,
  uploading,
  progress,
  error,
  onFile,
  panNumber,
}: DocumentCardProps) {
  const { t } = useTranslation('restaurant');
  const fmt = useFormatters();
  const id = useId();
  const input = useRef<HTMLInputElement>(null);
  const name = t(`onboarding.docs.types.${type}`);
  const actionLabel =
    docs.length === 0
      ? t('onboarding.docs.choose')
      : type === 'OUTLET_PHOTO'
        ? t('onboarding.docs.addAnother')
        : t('onboarding.docs.replace');
  return (
    <Card as="section" aria-labelledby={`${id}-name`} className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id={`${id}-name`} className="text-base font-semibold text-fg">
          {name}
        </h2>
        <Badge tone={required ? 'brand' : 'neutral'}>
          {required ? t('onboarding.docs.required') : t('onboarding.docs.optional')}
        </Badge>
      </div>
      {docs.length === 0 ? (
        <p className="text-sm text-fg-muted">{t('onboarding.docs.notUploaded')}</p>
      ) : (
        <ul className="flex flex-col gap-2">
          {docs.map((d) => (
            <li key={d.id} className="flex flex-col gap-1">
              <span className="flex flex-wrap items-center gap-2">
                <Badge tone={DOC_TONE[d.status]}>{t(`onboarding.docs.status.${d.status}`)}</Badge>
                <span className="text-sm text-fg-muted">{fmt.date(d.createdAt)}</span>
              </span>
              {d.status === 'REJECTED' && d.rejectionReason && (
                <span className="text-sm text-danger">
                  {t('onboarding.docs.rejectedReason', { reason: d.rejectionReason })}
                </span>
              )}
            </li>
          ))}
        </ul>
      )}
      {editable && panNumber && (
        <Input
          label={t('onboarding.docs.panNumber')}
          hint={t('onboarding.docs.panNumberHint')}
          value={panNumber.value}
          onChange={(e) =>
            panNumber.onChange(e.target.value.replace(/[^a-zA-Z0-9]/g, '').slice(0, 10))
          }
          autoCapitalize="characters"
          autoComplete="off"
        />
      )}
      {editable && (
        <>
          <input
            ref={input}
            type="file"
            accept="image/*"
            capture="environment"
            className="sr-only"
            tabIndex={-1}
            aria-hidden
            data-testid={`file-${type}`}
            onChange={(e) => {
              const file = e.target.files?.[0];
              e.target.value = '';
              if (file) onFile(file);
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
            {actionLabel}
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
