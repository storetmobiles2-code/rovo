import type { ReactNode } from 'react';
import { PageHeader } from '@rovo/ui';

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
