import { Link } from '@tanstack/react-router';
import { ChevronLeft } from 'lucide-react';
import type { ReactNode } from 'react';
import type { AdminOrder, Money } from '@rovo/api-client';
import { useFormatters, useTranslation } from '@rovo/i18n';
import { Badge, type BadgeTone, Card, ErrorState, SkeletonList } from '@rovo/ui';
import { DeliveryStatusBadge } from '../riders/status';
import { useAdminOrder } from './api';
import { Interventions } from './interventions';
import { OrderStatusBadge } from './status';

/** One order: what was ordered, where it stands, who has it and the WhatsApp alerts (A-03). */
export function OrderDetailScreen({ orderId }: { orderId: string }) {
  const { t } = useTranslation(['admin', 'common']);
  const query = useAdminOrder(orderId);
  return (
    <section
      data-testid="order-detail-screen"
      aria-labelledby="screen-title"
      className="mx-auto flex w-full max-w-5xl flex-col gap-4"
    >
      <Link
        to="/orders"
        className="inline-flex min-h-11 items-center gap-1 self-start font-semibold text-link"
      >
        <ChevronLeft aria-hidden className="size-5" />
        {t('admin:orderDetail.back')}
      </Link>
      {query.data ? (
        <Detail order={query.data} />
      ) : (
        <>
          <h1 id="screen-title" className="text-2xl font-semibold text-fg">
            {t('admin:screens.orderDetail.title')}
          </h1>
          {query.isPending ? (
            <SkeletonList rows={6} />
          ) : (
            <ErrorState error={query.error} onRetry={() => void query.refetch()} />
          )}
        </>
      )}
    </section>
  );
}

const MESSAGE_TONE: Record<AdminOrder['messages'][number]['status'], BadgeTone> = {
  QUEUED: 'info',
  SENT: 'success',
  FAILED: 'danger',
};

function Detail({ order: o }: { order: AdminOrder }) {
  const { t } = useTranslation(['admin', 'common']);
  const fmt = useFormatters();
  const bill: [string, Money][] = [
    ['itemTotal', o.amounts.itemTotal],
    ['packaging', o.amounts.packaging],
    ['deliveryFee', o.amounts.deliveryFee],
    ['platformFee', o.amounts.platformFee],
    ['discount', o.amounts.discount],
    ['tax', o.amounts.tax],
  ];
  return (
    <>
      <div className="flex flex-wrap items-center gap-3">
        <h1 id="screen-title" className="text-2xl font-semibold text-fg">
          {o.code}
        </h1>
        <OrderStatusBadge status={o.status} />
        {o.deliveryStatus && <DeliveryStatusBadge status={o.deliveryStatus} />}
      </div>
      {o.cancelReasonCode && (
        <Card role="status">
          <dl className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <Fact label={t('admin:orderDetail.cancelReason')}>
              {t(`admin:closeReasons.${o.cancelReasonCode}`, { defaultValue: o.cancelReasonCode })}
            </Fact>
            {o.cancelledByRole && (
              <Fact label={t('admin:orderDetail.closedBy')}>
                {t(`admin:orderDetail.actor.${o.cancelledByRole}`, {
                  defaultValue: o.cancelledByRole,
                })}
              </Fact>
            )}
            {o.faultParty && (
              <Fact label={t('admin:orderDetail.fault')}>
                {t(`admin:faultParty.${o.faultParty}`)}
              </Fact>
            )}
            {o.restaurantOwed && (
              <Fact label={t('admin:orderDetail.restaurantGets')}>
                {fmt.money(o.restaurantOwed)}
              </Fact>
            )}
            {o.cancelNote && <Fact label={t('admin:orderDetail.cancelNote')}>{o.cancelNote}</Fact>}
          </dl>
        </Card>
      )}
      <Interventions order={o} />
      <div className="grid gap-4 lg:grid-cols-2">
        <Card as="section" aria-labelledby="parties-heading">
          <h2 id="parties-heading" className="mb-3 text-lg font-semibold text-fg">
            {t('admin:orderDetail.parties')}
          </h2>
          <dl className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <Fact label={t('admin:orderDetail.restaurant')}>{o.restaurantName}</Fact>
            <Fact label={t('admin:orderDetail.customer')}>{o.customerFirstName}</Fact>
            <Fact label={t('admin:orderDetail.partner')}>
              {o.riderName ?? t('admin:orderDetail.noPartner')}
            </Fact>
            <Fact label={t('admin:orderDetail.payment')}>
              {t(`admin:orderDetail.paymentMethod.${o.paymentMethod}`)}
            </Fact>
            <Fact label={t('admin:orderDetail.placed')}>
              {o.placedAt ? fmt.dateTime(o.placedAt) : ''}
            </Fact>
            {o.deliveredAt && (
              <Fact label={t('admin:orderDetail.delivered')}>{fmt.dateTime(o.deliveredAt)}</Fact>
            )}
          </dl>
          {o.customerNote && (
            <p className="mt-3 text-fg">
              <span className="font-semibold">{t('admin:orderDetail.note')} </span>
              {o.customerNote}
            </p>
          )}
        </Card>
        <Card as="section" aria-labelledby="bill-heading">
          <h2 id="bill-heading" className="mb-3 text-lg font-semibold text-fg">
            {t('admin:orderDetail.bill')}
          </h2>
          <ul className="flex flex-col gap-1">
            {o.items.map((it, i) => (
              <li key={i} className="flex justify-between gap-3 text-fg">
                <span>
                  {it.quantity} × {[it.name, it.variantName].filter(Boolean).join(', ')}
                </span>
                <span className="tabular-nums">{fmt.money(it.lineTotal)}</span>
              </li>
            ))}
          </ul>
          <dl className="mt-3 flex flex-col gap-1 border-t border-border-subtle pt-3">
            {bill
              .filter(([, m]) => m.amountPaise !== 0)
              .map(([k, m]) => (
                <div key={k} className="flex justify-between gap-3 text-fg-muted">
                  <dt>{t(`admin:orderDetail.amounts.${k}`)}</dt>
                  <dd className="tabular-nums">
                    {k === 'discount' ? '−' : ''}
                    {fmt.money(m)}
                  </dd>
                </div>
              ))}
            <div className="flex justify-between gap-3 font-semibold text-fg">
              <dt>{t('admin:orderDetail.amounts.total')}</dt>
              <dd className="tabular-nums">{fmt.money(o.amounts.total)}</dd>
            </div>
          </dl>
        </Card>
        <Card as="section" aria-labelledby="history-heading">
          <h2 id="history-heading" className="mb-3 text-lg font-semibold text-fg">
            {t('admin:orderDetail.history')}
          </h2>
          <ol className="flex flex-col gap-2">
            {o.history.map((h, i) => (
              <li key={i} className="flex flex-wrap justify-between gap-2 text-fg">
                <span>
                  {t(`admin:orderStatus.${h.toStatus}`, { defaultValue: h.toStatus })}
                  <span className="text-fg-muted">
                    {' · '}
                    {t(`admin:orderDetail.actor.${h.actorType}`, { defaultValue: h.actorType })}
                    {h.reasonCode &&
                      ` · ${t(`admin:closeReasons.${h.reasonCode}`, { defaultValue: h.reasonCode })}`}
                  </span>
                  {h.note && <span className="block text-sm text-fg-muted">{h.note}</span>}
                </span>
                <span className="text-fg-muted">{fmt.time(h.at)}</span>
              </li>
            ))}
          </ol>
        </Card>
        <Card as="section" aria-labelledby="messages-heading">
          <h2 id="messages-heading" className="mb-3 text-lg font-semibold text-fg">
            {t('admin:orderDetail.messages')}
          </h2>
          {o.messages.length === 0 ? (
            <p className="text-fg-muted">{t('admin:orderDetail.noMessages')}</p>
          ) : (
            <ul className="flex flex-col gap-2">
              {o.messages.map((m, i) => (
                <li key={i} className="flex flex-col gap-0.5 text-fg">
                  <span className="flex flex-wrap items-center gap-2">
                    {t(`admin:orderDetail.template.${m.template}`, { defaultValue: m.template })}
                    <span className="text-fg-muted">
                      {t(`admin:orderDetail.recipient.${m.recipientType}`)}
                    </span>
                    <Badge tone={MESSAGE_TONE[m.status]}>
                      {t(`admin:orderDetail.messageStatus.${m.status}`)}
                    </Badge>
                  </span>
                  {m.lastError && m.status === 'FAILED' && (
                    <span className="text-sm text-danger">{m.lastError}</span>
                  )}
                </li>
              ))}
            </ul>
          )}
        </Card>
      </div>
    </>
  );
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col">
      <dt className="text-sm text-fg-muted">{label}</dt>
      <dd className="text-fg">{children}</dd>
    </div>
  );
}
