import type { ReactNode } from 'react';
import { type ApiError, type RestaurantStatus } from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';
import { Badge, type BadgeTone, ErrorState, PageHeader, SkeletonList } from '@rovo/ui';

export interface ScreenProps {
  title: ReactNode;
  testId: string;
  onBack?: () => void;
  actions?: ReactNode;
  children: ReactNode;
}

/** Page frame for real screens: header, then one `main` landmark capped at a readable width. */
export function Screen({ title, testId, onBack, actions, children }: ScreenProps) {
  return (
    <div className="flex min-h-dvh flex-col bg-bg" data-testid={testId}>
      <PageHeader title={title} onBack={onBack} actions={actions} />
      <main id="main" className="mx-auto flex w-full max-w-xl flex-1 flex-col gap-4 p-4">
        {children}
      </main>
    </div>
  );
}

/** Loading and error states for a query-backed screen body. */
export function QueryState({
  isPending,
  error,
  onRetry,
}: {
  isPending: boolean;
  error: ApiError | null;
  onRetry: () => void;
}) {
  if (isPending) return <SkeletonList rows={4} />;
  return <ErrorState error={error} onRetry={onRetry} />;
}

const STATUS_TONE: Record<RestaurantStatus, BadgeTone> = {
  DRAFT: 'neutral',
  SUBMITTED: 'info',
  CHANGES_REQUESTED: 'warning',
  ACTIVE: 'success',
  SUSPENDED: 'danger',
  REJECTED: 'danger',
  OFFBOARDED: 'neutral',
};

export function StatusBadge({ status }: { status: RestaurantStatus }) {
  const { t } = useTranslation('restaurant');
  return <Badge tone={STATUS_TONE[status]}>{t(`onboarding.status.${status}`)}</Badge>;
}
