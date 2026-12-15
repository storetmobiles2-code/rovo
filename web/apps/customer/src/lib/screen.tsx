import type { ReactNode } from 'react';
import type { ApiError } from '@rovo/api-client';
import { ErrorState, PageHeader, SkeletonList } from '@rovo/ui';

export interface ScreenProps {
  title: ReactNode;
  testId: string;
  onBack?: () => void;
  actions?: ReactNode;
  /** Sticky content under the scrolling body (the cart bar). */
  footer?: ReactNode;
  children: ReactNode;
}

/** Page frame for customer screens: header, one `main` landmark, optional sticky footer. */
export function Screen({ title, testId, onBack, actions, footer, children }: ScreenProps) {
  return (
    <div className="flex min-h-full flex-col" data-testid={testId}>
      <PageHeader title={title} onBack={onBack} actions={actions} />
      <main id="main" className="flex w-full flex-1 flex-col gap-4 p-4">
        {children}
      </main>
      {footer}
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
