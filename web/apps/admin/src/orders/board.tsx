import { Link } from '@tanstack/react-router';
import { type FormEvent, useState } from 'react';
import type { AdminOrderView } from '@rovo/api-client';
import { useFormatters, useTranslation } from '@rovo/i18n';
import { Button, ErrorState, Input, SkeletonList } from '@rovo/ui';
import { DeliveryStatusBadge } from '../riders/status';
import { ORDER_VIEWS, useOrderBoard } from './api';
import { OrderStatusBadge } from './status';

/** The order board: live orders, today's orders and today's cancellations (doc 07 A-02). */
export function OrdersScreen() {
  const { t } = useTranslation(['admin', 'common']);
  const [view, setView] = useState<AdminOrderView>('LIVE');
  const [draft, setDraft] = useState('');
  const [q, setQ] = useState('');
  const onSearch = (e: FormEvent) => {
    e.preventDefault();
    setQ(draft.trim());
  };
  return (
    <section
      data-testid="orders-screen"
      aria-labelledby="screen-title"
      className="mx-auto flex w-full max-w-6xl flex-col gap-4"
    >
      <h1 id="screen-title" className="text-2xl font-semibold text-fg">
        {t('admin:screens.orders.title')}
      </h1>
      <div role="group" aria-label={t('admin:ordersScreen.views')} className="flex flex-wrap gap-2">
        {ORDER_VIEWS.map((v) => (
          <Button
            key={v}
            variant={v === view ? 'primary' : 'secondary'}
            aria-pressed={v === view}
            onClick={() => setView(v)}
          >
            {t(`admin:ordersScreen.view.${v}`)}
          </Button>
        ))}
      </div>
      <form onSubmit={onSearch} className="flex flex-wrap items-end gap-3" role="search">
        <Input
          label={t('admin:ordersScreen.search')}
          type="search"
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          containerClassName="w-full flex-1 sm:w-auto"
        />
        <Button type="submit" variant="secondary">
          {t('admin:ordersScreen.searchButton')}
        </Button>
      </form>
      <OrderTable view={view} q={q} />
    </section>
  );
}

function OrderTable({ view, q }: { view: AdminOrderView; q: string }) {
  const { t } = useTranslation(['admin', 'common']);
  const fmt = useFormatters();
  const query = useOrderBoard(view, q);
  if (query.isPending) return <SkeletonList rows={5} />;
  if (query.isError) return <ErrorState error={query.error} onRetry={() => void query.refetch()} />;
  const rows = query.data.items;
  if (rows.length === 0) {
    return (
      <p className="rounded-lg border border-border-subtle bg-surface p-6 text-fg-muted">
        {t(`admin:ordersScreen.empty.${view}`)}
      </p>
    );
  }
  const head = 'px-3 py-2 text-start font-semibold';
  return (
    <div className="overflow-x-auto rounded-lg border border-border-subtle bg-surface">
      <table className="w-full min-w-[52rem] text-start text-sm">
        <thead className="bg-surface-muted text-fg-muted">
          <tr>
            <th scope="col" className={head}>
              {t('admin:ordersScreen.columns.code')}
            </th>
            <th scope="col" className={head}>
              {t('admin:ordersScreen.columns.status')}
            </th>
            <th scope="col" className={head}>
              {t('admin:ordersScreen.columns.restaurant')}
            </th>
            <th scope="col" className={head}>
              {t('admin:ordersScreen.columns.customer')}
            </th>
            <th scope="col" className={head}>
              {t('admin:ordersScreen.columns.placed')}
            </th>
            <th scope="col" className={head}>
              {t('admin:ordersScreen.columns.partner')}
            </th>
            <th scope="col" className="px-3 py-2 text-end font-semibold">
              {t('admin:ordersScreen.columns.total')}
            </th>
          </tr>
        </thead>
        <tbody className="divide-y divide-border-subtle">
          {rows.map((o) => (
            <tr key={o.id}>
              <th scope="row" className="px-3 py-2 text-start font-semibold">
                <Link
                  to="/orders/$orderId"
                  params={{ orderId: o.id }}
                  className="inline-flex min-h-11 items-center text-link underline-offset-2 hover:underline"
                >
                  {o.code}
                </Link>
              </th>
              <td className="px-3 py-2">
                <OrderStatusBadge status={o.status} />
              </td>
              <td className="px-3 py-2 text-fg">{o.restaurantName}</td>
              <td className="px-3 py-2 text-fg">{o.customerFirstName}</td>
              <td className="px-3 py-2 whitespace-nowrap text-fg">
                {o.placedAt ? fmt.relative(o.placedAt) : ''}
              </td>
              <td className="px-3 py-2 text-fg">
                {o.riderName ? (
                  o.riderName
                ) : o.deliveryStatus ? (
                  <DeliveryStatusBadge status={o.deliveryStatus} />
                ) : (
                  ''
                )}
              </td>
              <td className="px-3 py-2 text-end text-fg tabular-nums">
                {fmt.money(o.total)}
                {o.paymentMethod === 'COD' ? ` · ${t('admin:ordersScreen.cod')}` : ''}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
