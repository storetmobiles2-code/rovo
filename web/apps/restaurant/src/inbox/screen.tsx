import { BellRing } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import type { PartnerOrder, PartnerOrderView, PartnerRestaurant } from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';
import {
  Badge,
  Button,
  Card,
  Checkbox,
  Countdown,
  Dialog,
  EmptyState,
  Money,
  RadioGroup,
} from '@rovo/ui';
import { formatMoney, formatTime } from '@rovo/utils';
import { Protected } from '../guard';
import { AccountLink } from '../lib/account-link';
import { errorMessage } from '../lib/errors';
import { QueryState, Screen } from '../lib/screen';
import { WithOutlet } from '../outlet/current';
import { useAckOrder, useOrderAction, usePartnerOrders } from './api';

/** Inbox tabs. OUT (with the rider) arrives with delivery; until then READY is the last stop. */
const VIEWS = ['NEW', 'PREPARING', 'READY', 'HISTORY'] as const satisfies readonly PartnerOrderView[];
type View = (typeof VIEWS)[number];

/** Prep times offered on accept (minutes); the outlet's usual time is added when it differs. */
const PREP_CHOICES = [10, 15, 20, 30, 45];
const PREP_MIN = 5;
const PREP_MAX = 90;

const REJECT_REASONS = [
  'ITEMS_OUT_OF_STOCK',
  'TOO_BUSY',
  'CLOSING_SOON',
  'KITCHEN_ISSUE',
  'RESTAURANT_OTHER',
] as const;
const PAUSE_CHOICES = [15, 30, 60];
/** Reasons a customer picks when cancelling in the app; the outlet just hears that they did. */
const CUSTOMER_CANCELS: ReadonlySet<string> = new Set([
  'CUSTOMER_CHANGED_MIND',
  'CUSTOMER_ORDERED_BY_MISTAKE',
  'CUSTOMER_WRONG_ADDRESS',
  'CUSTOMER_TAKING_TOO_LONG',
  'CUSTOMER_OTHER',
]);

/** Live order inbox (doc 18 §3): new orders to accept, then preparing, ready and history. */
export function InboxScreen() {
  const { t } = useTranslation('restaurant');
  return (
    <Protected>
      <Screen title={t('screens.inbox.title')} testId="inbox-screen" actions={<AccountLink />}>
        <WithOutlet>{(outlet) => <Inbox outlet={outlet} />}</WithOutlet>
      </Screen>
    </Protected>
  );
}

function Inbox({ outlet }: { outlet: PartnerRestaurant }) {
  const { t } = useTranslation('restaurant');
  const [view, setView] = useState<View>('NEW');
  // New orders are always polled, so the tab can show a count and the screen can acknowledge them.
  const fresh = usePartnerOrders(outlet.id, 'NEW');
  const current = usePartnerOrders(outlet.id, view, view !== 'NEW');
  const cancelled = useJustCancelled(outlet.id);
  const list = view === 'NEW' ? fresh : current;
  const newCount = fresh.data?.items.length ?? 0;
  useAcknowledge(outlet.id, fresh.data?.items);

  return (
    <>
      {!outlet.acceptingOrders && (
        <Card role="status" className="border-warning bg-warning-bg" data-testid="inbox-paused">
          <p className="text-sm">{t('inbox.paused')}</p>
        </Card>
      )}
      {cancelled.orders.map((o) => (
        <Card
          key={o.id}
          role="alert"
          className="flex flex-col gap-2 border-danger"
          data-testid={`inbox-cancelled-${o.code}`}
        >
          <p className="font-semibold">{t('inbox.justCancelled', { code: o.code })}</p>
          <Button
            size="sm"
            variant="secondary"
            className="self-start"
            onClick={() => cancelled.dismiss(o.id)}
          >
            {t('inbox.gotIt')}
          </Button>
        </Card>
      ))}
      <div role="group" aria-label={t('inbox.views')} className="flex gap-2 overflow-x-auto">
        {VIEWS.map((v) => (
          <Button
            key={v}
            size="sm"
            variant={v === view ? 'primary' : 'secondary'}
            aria-pressed={v === view}
            onClick={() => setView(v)}
            data-testid={`inbox-tab-${v}`}
          >
            {t(`inbox.view.${v}`)}
            {v === 'NEW' && newCount > 0 ? ` (${newCount})` : ''}
          </Button>
        ))}
      </div>
      {!list.data ? (
        <QueryState
          isPending={list.isPending}
          error={list.error}
          onRetry={() => void list.refetch()}
        />
      ) : list.data.items.length === 0 ? (
        <EmptyState
          icon={<BellRing aria-hidden />}
          title={t(`inbox.empty.${view}`)}
          description={view === 'NEW' ? t('inbox.emptyNewBody') : undefined}
        />
      ) : (
        <ul className="flex flex-col gap-3" data-testid={`inbox-list-${view}`}>
          {list.data.items.map((o) => (
            <li key={o.id}>
              <OrderCard order={o} outlet={outlet} />
            </li>
          ))}
        </ul>
      )}
    </>
  );
}

/**
 * Orders that were cancelled while this screen was open, until someone taps them away: an order
 * that just disappears from the list would otherwise keep being cooked.
 */
function useJustCancelled(restaurantId: string) {
  const history = usePartnerOrders(restaurantId, 'HISTORY').data?.items;
  const [known, setKnown] = useState<ReadonlySet<string> | null>(null);
  // Whatever had already ended when the screen opened is old news.
  if (!known && history) setKnown(new Set(history.map((o) => o.id)));
  const orders = !known
    ? []
    : (history ?? []).filter(
        (o) =>
          o.status === 'CANCELLED' &&
          o.cancelReasonCode !== 'RESTAURANT_UNRESPONSIVE' &&
          !known.has(o.id),
      );
  return { orders, dismiss: (id: string) => setKnown(new Set([...(known ?? []), id])) };
}

/** Acknowledges each new order once, the first time this screen shows it. */
function useAcknowledge(restaurantId: string, orders: PartnerOrder[] | undefined) {
  const ack = useAckOrder(restaurantId);
  const seen = useRef(new Set<string>());
  useEffect(() => {
    for (const o of orders ?? []) {
      if (o.status !== 'PLACED' || seen.current.has(o.id)) continue;
      seen.current.add(o.id);
      ack.mutate(o.id);
    }
  }, [orders, ack]);
}

function OrderCard({ order, outlet }: { order: PartnerOrder; outlet: PartnerRestaurant }) {
  const { t, i18n } = useTranslation('restaurant');
  const lang = i18n.language ?? 'en';
  const action = useOrderAction(outlet.id, order);
  const status = order.status;
  const ended = status === 'CANCELLED' || status === 'UNDELIVERABLE';

  return (
    <Card className="flex flex-col gap-3" data-testid={`inbox-order-${order.code}`}>
      <div className="flex items-start justify-between gap-2">
        <div className="flex flex-col">
          <span className="font-semibold">{order.code}</span>
          <span className="text-sm text-fg-muted">
            {t('inbox.customer', { name: order.customerFirstName })} ·{' '}
            {formatTime(order.placedAt, lang)}
          </span>
        </div>
        {status === 'PLACED' && order.acceptBy ? (
          <span className="flex flex-col items-end">
            <span className="text-xs text-fg-muted">{t('inbox.acceptWithin')}</span>
            <Countdown deadline={order.acceptBy} />
          </span>
        ) : (
          <Badge tone={statusTone(status)}>{t(`inbox.status.${status}`)}</Badge>
        )}
      </div>

      <ul className="flex flex-col gap-1">
        {order.items.map((l) => (
          <li key={l.lineNo} className="flex flex-col">
            <span className="font-semibold">
              {l.quantity} × {l.name}
              {l.variantName ? ` (${l.variantName})` : ''}
            </span>
            {(l.addons?.length ?? 0) > 0 && (
              <span className="text-sm text-fg-muted">
                {l.addons!.map((a) => a.name).join(', ')}
              </span>
            )}
          </li>
        ))}
      </ul>
      {order.customerNote && (
        <p className="rounded-md bg-surface-muted p-2 text-sm" data-testid="inbox-note">
          {t('inbox.note', { note: order.customerNote })}
        </p>
      )}

      <div className="flex flex-wrap items-center justify-between gap-2 text-sm">
        {order.total && (
          <span>
            {t('inbox.total')} <Money value={order.total} className="font-semibold" />
            {order.paymentMethod === 'COD' && (
              <Badge tone="warning" className="ms-2">
                {t('inbox.cod')}
              </Badge>
            )}
          </span>
        )}
        {order.earnings?.net && !ended && (
          <span className="text-fg-muted">
            {t('inbox.youGet')} <Money value={order.earnings.net} />
          </span>
        )}
      </div>

      {ended && <Closed order={order} />}
      {(status === 'ACCEPTED' || status === 'PREPARING') && order.readyBy && (
        <p className="text-sm" data-testid="inbox-ready-by">
          {t('inbox.readyBy', { time: formatTime(order.readyBy, lang) })}
        </p>
      )}
      {status === 'READY_FOR_PICKUP' && (
        <p className="text-sm text-fg-muted">{t('inbox.waitingRider')}</p>
      )}

      {action.error && (
        <p role="alert" className="text-sm text-danger">
          {errorMessage(action.error, t)}
        </p>
      )}

      {status === 'PLACED' && <NewOrderActions order={order} outlet={outlet} action={action} />}
      {(status === 'ACCEPTED' || status === 'PREPARING') && (
        <Button
          fullWidth
          loading={action.isPending}
          onClick={() => action.mutate({ kind: 'ready' })}
          data-testid="inbox-ready"
        >
          {t('inbox.markReady')}
        </Button>
      )}
    </Card>
  );
}

/** What happened to an order that ended early, and whether the outlet is paid for it. */
function Closed({ order }: { order: PartnerOrder }) {
  const { t, i18n } = useTranslation('restaurant');
  const reason = order.cancelReasonCode ?? '';
  const net = order.earnings?.net;
  const why =
    order.status !== 'CANCELLED'
      ? ''
      : CUSTOMER_CANCELS.has(reason)
        ? t('inbox.closedReasons.customer')
        : t(`inbox.closedReasons.${reason}`, { defaultValue: '' });
  return (
    <p className="rounded-md bg-surface-muted p-2 text-sm" data-testid="inbox-closed">
      {[
        t(`inbox.closed.${order.status}`),
        why,
        net && net.amountPaise > 0
          ? t('inbox.closed.paid', { amount: formatMoney(net, i18n.language ?? 'en') })
          : t('inbox.closed.unpaid'),
      ]
        .filter(Boolean)
        .join(' ')}
    </p>
  );
}

type Action = ReturnType<typeof useOrderAction>;

function NewOrderActions({
  order,
  outlet,
  action,
}: {
  order: PartnerOrder;
  outlet: PartnerRestaurant;
  action: Action;
}) {
  const { t } = useTranslation('restaurant');
  const usual = Math.min(PREP_MAX, Math.max(PREP_MIN, outlet.avgPrepTimeMin || 20));
  const choices = [...new Set([...PREP_CHOICES, usual])].sort((a, b) => a - b);
  const [prep, setPrep] = useState(String(usual));
  const [rejecting, setRejecting] = useState(false);

  return (
    <div className="flex flex-col gap-3">
      <RadioGroup
        label={t('inbox.prepTime')}
        orientation="horizontal"
        value={prep}
        onValueChange={setPrep}
        options={choices.map((m) => ({ value: String(m), label: t('inbox.minutes', { count: m }) }))}
      />
      <div className="flex gap-2">
        <Button
          variant="secondary"
          className="flex-1"
          disabled={action.isPending}
          onClick={() => setRejecting(true)}
          data-testid="inbox-reject-open"
        >
          {t('inbox.reject')}
        </Button>
        <Button
          className="flex-[2]"
          loading={action.isPending && action.variables?.kind === 'accept'}
          disabled={action.isPending}
          onClick={() => action.mutate({ kind: 'accept', prepTimeMinutes: Number(prep) })}
          data-testid="inbox-accept"
        >
          {t('inbox.accept')}
        </Button>
      </div>
      <RejectDialog
        open={rejecting}
        onOpenChange={setRejecting}
        order={order}
        action={action}
      />
    </div>
  );
}

function RejectDialog({
  open,
  onOpenChange,
  order,
  action,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  order: PartnerOrder;
  action: Action;
}) {
  const { t } = useTranslation('restaurant');
  const [reason, setReason] = useState<string>();
  const [outOfStock, setOutOfStock] = useState<string[]>([]);
  const [pause, setPause] = useState<string>();
  const items = [...new Map(order.items.map((l) => [l.menuItemId, l.name])).entries()];
  const needsItems = reason === 'ITEMS_OUT_OF_STOCK';
  const ready = Boolean(reason) && (!needsItems || outOfStock.length > 0);

  function confirm() {
    if (!reason || !ready) return;
    action.mutate(
      {
        kind: 'reject',
        body: {
          reasonCode: reason,
          outOfStockItemIds: needsItems ? outOfStock : undefined,
          pauseMinutes: reason === 'TOO_BUSY' && pause ? Number(pause) : undefined,
        },
      },
      { onSuccess: () => onOpenChange(false) },
    );
  }

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t('inbox.rejectTitle', { code: order.code })}
      description={t('inbox.rejectBody')}
      footer={
        <Button
          variant="danger"
          fullWidth
          disabled={!ready}
          loading={action.isPending}
          onClick={confirm}
          data-testid="inbox-reject-confirm"
        >
          {t('inbox.rejectConfirm')}
        </Button>
      }
    >
      <div className="flex flex-col gap-4">
        <RadioGroup
          label={t('inbox.rejectReason')}
          value={reason}
          onValueChange={setReason}
          options={REJECT_REASONS.map((r) => ({ value: r, label: t(`inbox.rejectReasons.${r}`) }))}
        />
        {needsItems && (
          <fieldset className="flex flex-col gap-2">
            <legend className="mb-1 text-sm font-semibold">{t('inbox.whichItems')}</legend>
            {items.map(([id, name]) => (
              <Checkbox
                key={id}
                label={name}
                checked={outOfStock.includes(id)}
                onCheckedChange={(on) =>
                  setOutOfStock((cur) => (on ? [...cur, id] : cur.filter((x) => x !== id)))
                }
              />
            ))}
            <p className="text-sm text-fg-muted">{t('inbox.outOfStockHint')}</p>
          </fieldset>
        )}
        {reason === 'TOO_BUSY' && (
          <RadioGroup
            label={t('inbox.pauseFor')}
            orientation="horizontal"
            value={pause}
            onValueChange={setPause}
            options={PAUSE_CHOICES.map((m) => ({
              value: String(m),
              label: t('inbox.minutes', { count: m }),
            }))}
          />
        )}
        {action.error && (
          <p role="alert" className="text-sm text-danger">
            {errorMessage(action.error, t)}
          </p>
        )}
      </div>
    </Dialog>
  );
}

function statusTone(status: PartnerOrder['status']) {
  switch (status) {
    case 'DELIVERED':
    case 'READY_FOR_PICKUP':
      return 'success' as const;
    case 'REJECTED':
    case 'CANCELLED':
    case 'UNDELIVERABLE':
      return 'danger' as const;
    default:
      return 'info' as const;
  }
}
