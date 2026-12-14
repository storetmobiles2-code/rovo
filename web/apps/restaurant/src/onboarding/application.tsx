import { useQueryClient } from '@tanstack/react-query';
import { Link, useNavigate } from '@tanstack/react-router';
import { CircleCheck, CircleDashed } from 'lucide-react';
import { type KycDocument, type PartnerRestaurant, qk } from '@rovo/api-client';
import { useFormatters, useTranslation } from '@rovo/i18n';
import { Button, Card } from '@rovo/ui';
import { kolkataDateKey } from '@rovo/utils';
import { SignedIn } from '../guard';
import { QueryState, Screen, StatusBadge } from '../lib/screen';
import {
  detailsComplete,
  documentsComplete,
  isEditable,
  useApplication,
  useDocuments,
} from './api';

export function ApplicationScreen({ restaurantId }: { restaurantId: string }) {
  return (
    <SignedIn>
      <ApplicationBody restaurantId={restaurantId} />
    </SignedIn>
  );
}

function ApplicationBody({ restaurantId }: { restaurantId: string }) {
  const { t } = useTranslation('restaurant');
  const navigate = useNavigate();
  const query = useApplication(restaurantId);
  const docs = useDocuments(restaurantId);
  const back = () => void navigate({ to: '/onboarding' });
  if (!query.data) {
    return (
      <Screen title={t('onboarding.title')} testId="application-screen" onBack={back}>
        <QueryState
          isPending={query.isPending}
          error={query.error}
          onRetry={() => void query.refetch()}
        />
      </Screen>
    );
  }
  return (
    <Screen title={query.data.name} testId="application-screen" onBack={back}>
      <StatusPanel restaurant={query.data} />
      {isEditable(query.data.status) && <Steps restaurant={query.data} docs={docs.data ?? []} />}
    </Screen>
  );
}

function StatusPanel({ restaurant: r }: { restaurant: PartnerRestaurant }) {
  const { t } = useTranslation('restaurant');
  const fmt = useFormatters();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const live = r.status === 'ACTIVE' || r.status === 'SUSPENDED';
  return (
    <section className="flex flex-col gap-3">
      <div>
        <StatusBadge status={r.status} />
      </div>
      <p className="text-fg">{t(`onboarding.statusHelp.${r.status}`)}</p>
      {r.submittedAt && r.status === 'SUBMITTED' && (
        <p className="text-sm text-fg-muted">
          {t('onboarding.submittedOn', { date: fmt.date(r.submittedAt) })}
        </p>
      )}
      {r.reviewNote && (
        <Card
          as="section"
          aria-labelledby="review-note-heading"
          className="border-warning bg-warning-bg"
        >
          <h2 id="review-note-heading" className="font-semibold text-fg">
            {t('onboarding.reviewNote')}
          </h2>
          <p className="mt-1 whitespace-pre-line text-fg">{r.reviewNote}</p>
        </Card>
      )}
      {r.statusReason && (
        <Card as="section" aria-labelledby="status-reason-heading">
          <h2 id="status-reason-heading" className="font-semibold text-fg">
            {t('onboarding.statusReason')}
          </h2>
          <p className="mt-1 whitespace-pre-line text-fg">{r.statusReason}</p>
        </Card>
      )}
      {live && (
        <Button
          size="lg"
          onClick={() => {
            // Approval grants the owner role; reload the session so the outlet screens admit us.
            void queryClient
              .invalidateQueries({ queryKey: qk.me() })
              .then(() => navigate({ to: '/hours' }));
          }}
        >
          {t('onboarding.goToOutlet')}
        </Button>
      )}
    </section>
  );
}

function Steps({ restaurant, docs }: { restaurant: PartnerRestaurant; docs: KycDocument[] }) {
  const { t } = useTranslation('restaurant');
  const today = kolkataDateKey(Date.now());
  const details = detailsComplete(restaurant, today);
  const documents = documentsComplete(docs);
  const steps = [
    { key: 'details', done: details, to: '/onboarding/$restaurantId/details' as const },
    { key: 'documents', done: documents, to: '/onboarding/$restaurantId/documents' as const },
    { key: 'submit', done: false, to: '/onboarding/$restaurantId/submit' as const },
  ];
  const doneCount = steps.filter((s) => s.done).length;
  return (
    <section aria-labelledby="steps-heading" className="flex flex-col gap-3">
      <h2 id="steps-heading" className="text-lg font-semibold text-fg">
        {t('onboarding.steps.label')}
      </h2>
      <p className="text-sm text-fg-muted">
        {t('onboarding.steps.progress', { done: doneCount, total: steps.length })}
      </p>
      <ol className="flex flex-col gap-2">
        {steps.map((step, i) => (
          <li key={step.key}>
            <Link
              to={step.to}
              params={{ restaurantId: restaurant.id }}
              className="flex min-h-16 items-center gap-3 rounded-lg border border-border-subtle bg-surface p-4 text-fg shadow-card hover:bg-surface-muted"
            >
              {step.done ? (
                <CircleCheck aria-hidden className="size-6 text-success" />
              ) : (
                <CircleDashed aria-hidden className="size-6 text-fg-muted" />
              )}
              <span className="flex flex-1 flex-col">
                <span className="font-semibold">
                  {i + 1}. {t(`onboarding.steps.${step.key}`)}
                </span>
                <span className="text-sm text-fg-muted">
                  {step.done ? t('onboarding.steps.done') : t('onboarding.steps.todo')}
                </span>
              </span>
              <span className="text-sm font-semibold text-primary">
                {step.done ? t('onboarding.steps.edit') : t('onboarding.steps.view')}
              </span>
            </Link>
          </li>
        ))}
      </ol>
    </section>
  );
}
