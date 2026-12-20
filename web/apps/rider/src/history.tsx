import type { RiderHistoryItem } from '@rovo/api-client';
import { useFormatters, useTranslation } from '@rovo/i18n';
import {
  Badge,
  type BadgeTone,
  Button,
  Card,
  EmptyState,
  ErrorState,
  PageHeader,
  SkeletonList,
} from '@rovo/ui';
import { useHistory } from './api';
import { Protected } from './guard';

export function HistoryRoute() {
  return (
    <Protected>
      <HistoryScreen />
    </Protected>
  );
}

const TONE: Record<RiderHistoryItem['status'], BadgeTone> = {
  DELIVERED: 'success',
  FAILED: 'danger',
  CANCELLED: 'neutral',
};

function HistoryScreen() {
  const { t } = useTranslation('rider');
  const fmt = useFormatters();
  const history = useHistory();
  const pages = history.data;
  const summary = pages?.[0]?.summary;
  const items = pages?.flatMap((p) => p.items) ?? [];

  // Group by day so a long list reads like a logbook.
  const days: { day: string; items: RiderHistoryItem[] }[] = [];
  for (const it of items) {
    const day = fmt.date(it.finishedAt);
    const last = days.at(-1);
    if (last && last.day === day) last.items.push(it);
    else days.push({ day, items: [it] });
  }

  return (
    <div data-testid="history-screen" className="flex flex-col">
      <PageHeader title={t('screens.history.title')} />
      <main id="main" className="mx-auto flex w-full max-w-xl flex-col gap-4 p-4">
        {history.isPending ? (
          <SkeletonList rows={5} />
        ) : history.isError ? (
          <ErrorState error={history.error} onRetry={() => void history.refetch()} />
        ) : (
          <>
            {summary && (
              <dl className="grid grid-cols-3 gap-2">
                <Tile label={t('history.today')} value={fmt.number(summary.todayDeliveries)} />
                <Tile label={t('history.thisWeek')} value={fmt.number(summary.weekDeliveries)} />
                <Tile label={t('history.cashToday')} value={fmt.money(summary.todayCash)} />
              </dl>
            )}
            {items.length === 0 ? (
              <EmptyState title={t('history.emptyTitle')} description={t('history.emptyBody')} />
            ) : (
              days.map((d) => (
                <section key={d.day} aria-label={d.day} className="flex flex-col gap-2">
                  <h2 className="text-sm font-semibold text-fg-muted">{d.day}</h2>
                  <ul className="flex flex-col gap-2">
                    {d.items.map((it) => (
                      <li key={it.id}>
                        <Card className="flex flex-col gap-1">
                          <div className="flex items-center justify-between gap-2">
                            <span className="font-semibold text-fg">{it.restaurantName}</span>
                            <Badge tone={TONE[it.status]}>{t(`history.status.${it.status}`)}</Badge>
                          </div>
                          <p className="text-fg-muted">
                            {[
                              it.orderCode,
                              fmt.time(it.finishedAt),
                              t('history.km', {
                                km: fmt.number(Math.round(it.distanceM / 100) / 10),
                              }),
                              it.dropPinCode,
                            ]
                              .filter(Boolean)
                              .join(' · ')}
                          </p>
                          {it.codCollected && (
                            <p className="text-fg">
                              {t('history.cash', { amount: fmt.money(it.codCollected) })}
                            </p>
                          )}
                        </Card>
                      </li>
                    ))}
                  </ul>
                </section>
              ))
            )}
            {history.hasNextPage && (
              <Button
                variant="secondary"
                loading={history.isFetchingNextPage}
                onClick={() => void history.fetchNextPage()}
              >
                {t('history.more')}
              </Button>
            )}
          </>
        )}
      </main>
    </div>
  );
}

function Tile({ label, value }: { label: string; value: string }) {
  return (
    <Card className="flex flex-col gap-0.5 p-3">
      <dt className="text-sm text-fg-muted">{label}</dt>
      <dd className="text-xl font-semibold text-fg tabular-nums">{value}</dd>
    </Card>
  );
}
