import { useFormatters, useTranslation } from '@rovo/i18n';
import { Card, ErrorState, PageHeader, SkeletonList } from '@rovo/ui';
import { useCash } from './api';
import { Protected } from './guard';

export function CashRoute() {
  return (
    <Protected>
      <CashScreen />
    </Protected>
  );
}

function CashScreen() {
  const { t } = useTranslation('rider');
  const fmt = useFormatters();
  const cash = useCash();
  return (
    <div data-testid="cash-screen" className="flex flex-col">
      <PageHeader title={t('screens.cash.title')} />
      <main id="main" className="mx-auto flex w-full max-w-xl flex-col gap-4 p-4">
        {cash.isPending ? (
          <SkeletonList rows={3} />
        ) : cash.isError ? (
          <ErrorState error={cash.error} onRetry={() => void cash.refetch()} />
        ) : (
          <>
            <Card className="flex flex-col gap-1">
              <p className="text-fg-muted">{t('cash.inHand')}</p>
              <p className="text-3xl font-semibold text-fg tabular-nums">
                {fmt.money(cash.data.cashInHand)}
              </p>
              <p className="text-fg-muted">
                {t('cash.limit', { amount: fmt.money(cash.data.cashLimit) })}
              </p>
            </Card>
            {cash.data.codBlocked && (
              <p role="status" className="font-semibold text-danger">
                {t('cash.blocked')}
              </p>
            )}
            <p className="text-fg">{t('cash.howTo')}</p>
          </>
        )}
      </main>
    </div>
  );
}
