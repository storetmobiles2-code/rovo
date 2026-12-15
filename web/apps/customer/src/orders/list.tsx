import { Link, useNavigate } from '@tanstack/react-router';
import { ReceiptText } from 'lucide-react';
import type { OrderSummary } from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';
import { Badge, Button, EmptyState, Money } from '@rovo/ui';
import { formatDateTime } from '@rovo/utils';
import { Protected } from '../guard';
import { localName } from '../lib/names';
import { QueryState, Screen } from '../lib/screen';
import { useOrders } from './api';
import { statusTone } from './status';

/** The customer's orders (E18-S05): ones still on their way first, then past ones. */
export function OrdersScreen() {
  return (
    <Protected>
      <OrdersBody />
    </Protected>
  );
}

function OrdersBody() {
  const { t } = useTranslation('customer');
  const navigate = useNavigate();
  const active = useOrders('ACTIVE');
  const past = useOrders('PAST');
  const activeItems = active.data?.pages.flatMap((p) => p.items) ?? [];
  const pastItems = past.data?.pages.flatMap((p) => p.items) ?? [];
  const loading = active.isPending || past.isPending;
  const error = active.error ?? past.error;

  if (loading || (error && !active.data && !past.data)) {
    return (
      <Screen title={t('screens.orders.title')} testId="orders-screen">
        <QueryState
          isPending={loading}
          error={error}
          onRetry={() => {
            void active.refetch();
            void past.refetch();
          }}
        />
      </Screen>
    );
  }

  if (activeItems.length === 0 && pastItems.length === 0) {
    return (
      <Screen title={t('screens.orders.title')} testId="orders-screen">
        <EmptyState
          icon={<ReceiptText aria-hidden />}
          title={t('orders.emptyTitle')}
          description={t('orders.emptyBody')}
          action={<Button onClick={() => void navigate({ to: '/' })}>{t('cart.browse')}</Button>}
        />
      </Screen>
    );
  }

  return (
    <Screen title={t('screens.orders.title')} testId="orders-screen">
      {activeItems.length > 0 && (
        <section aria-labelledby="orders-active" className="flex flex-col gap-2">
          <h2 id="orders-active" className="font-semibold">
            {t('orders.active')}
          </h2>
          <OrderList items={activeItems} testId="orders-active-list" />
        </section>
      )}
      {pastItems.length > 0 && (
        <section aria-labelledby="orders-past" className="flex flex-col gap-2">
          <h2 id="orders-past" className="font-semibold">
            {t('orders.past')}
          </h2>
          <OrderList items={pastItems} testId="orders-past-list" />
          {past.hasNextPage && (
            <Button
              variant="secondary"
              className="self-center"
              loading={past.isFetchingNextPage}
              onClick={() => void past.fetchNextPage()}
            >
              {t('orders.more')}
            </Button>
          )}
        </section>
      )}
    </Screen>
  );
}

function OrderList({ items, testId }: { items: OrderSummary[]; testId: string }) {
  const { t, i18n } = useTranslation('customer');
  const lang = i18n.language ?? 'en';
  return (
    <ul
      className="flex flex-col divide-y divide-border-subtle rounded-lg border border-border-subtle bg-surface"
      data-testid={testId}
    >
      {items.map((o) => (
        <li key={o.id}>
          <Link
            to="/orders/$orderId"
            params={{ orderId: o.id }}
            className="flex items-start justify-between gap-3 p-4 hover:bg-surface-muted"
            data-testid={`order-row-${o.code}`}
          >
            <span className="flex min-w-0 flex-col">
              <span className="font-semibold">
                {localName(o.restaurant.name ?? '', o.restaurant.nameI18n, lang)}
              </span>
              <span className="text-sm text-fg-muted">
                {t('orders.code', { code: o.code })} · {formatDateTime(o.createdAt, lang)}
              </span>
            </span>
            <span className="flex flex-col items-end gap-1">
              <Money value={o.total} className="font-semibold" />
              <Badge tone={statusTone(o.status)}>{t(`orders.status.${o.status}`)}</Badge>
            </span>
          </Link>
        </li>
      ))}
    </ul>
  );
}
