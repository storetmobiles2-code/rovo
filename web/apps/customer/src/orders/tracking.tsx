import { Link, useNavigate, useParams } from '@tanstack/react-router';
import { Banknote, CircleHelp, MapPin } from 'lucide-react';
import { useState } from 'react';
import type { Order } from '@rovo/api-client';
import { useIdempotencyKey } from '@rovo/api-client/react';
import { useTranslation } from '@rovo/i18n';
import {
  Badge,
  BillBreakdown,
  Button,
  Card,
  Dialog,
  Money,
  RadioGroup,
  StatusTimeline,
} from '@rovo/ui';
import { formatMoney, formatTime } from '@rovo/utils';
import { addressLine } from '../addresses/api';
import { Protected } from '../guard';
import { localName } from '../lib/names';
import { QueryState, Screen } from '../lib/screen';
import { isLive, useCancelOrder, useOrder } from './api';
import { MILESTONES, milestoneIndex, statusTone } from './status';

/** Order tracking (E18-S03): where the order is, the bill, and cancel while it is allowed. */
export function OrderScreen() {
  return (
    <Protected>
      <OrderBody />
    </Protected>
  );
}

function OrderBody() {
  const { t } = useTranslation('customer');
  const navigate = useNavigate();
  const { orderId } = useParams({ from: '/orders/$orderId' });
  const order = useOrder(orderId);
  const back = () => void navigate({ to: '/orders' });

  return (
    <Screen title={t('screens.orderTracking.title')} testId="order-tracking-screen" onBack={back}>
      {order.data ? (
        <OrderView order={order.data} />
      ) : (
        <QueryState
          isPending={order.isPending}
          error={order.error}
          onRetry={() => void order.refetch()}
        />
      )}
    </Screen>
  );
}

function OrderView({ order }: { order: Order }) {
  const { t, i18n } = useTranslation('customer');
  const lang = i18n.language ?? 'en';
  const status = order.status;
  const step = milestoneIndex(status);
  const at = (s: string) => {
    const hit = order.timeline.find((e) => e.status === s);
    return hit ? formatTime(hit.at, lang) : undefined;
  };
  const address = order.deliveryAddress as Record<string, string | null | undefined> | undefined;
  // An order that ended early says why, when the reason is one the customer should hear.
  const because =
    status === 'CANCELLED' && order.cancelReasonCode === 'RESTAURANT_UNRESPONSIVE'
      ? 'orders.headline.CANCELLED_UNRESPONSIVE'
      : status === 'CANCELLED'
        ? `orders.cancelledBecause.${order.cancelReasonCode}`
        : status === 'UNDELIVERABLE'
          ? `orders.undeliveredBecause.${order.cancelReasonCode}`
          : null;

  return (
    <>
      <Card className="flex flex-col gap-2" data-testid="order-headline">
        <div className="flex items-center justify-between gap-2">
          <span className="text-sm text-fg-muted">
            {t('orders.code', { code: order.code })}
          </span>
          <Badge tone={statusTone(status)} data-testid="order-status">
            {t(`orders.status.${status}`)}
          </Badge>
        </div>
        <p className="text-lg font-semibold">
          {t([
            ...(because ? [because] : []),
            `orders.headline.${status}`,
            'orders.headline.generic',
          ])}
        </p>
        {isLive(status) && order.etaAt && step >= 1 && (
          <p className="text-sm" data-testid="order-eta">
            {t('orders.etaBy', { time: formatTime(order.etaAt, lang) })}
          </p>
        )}
        <p className="text-sm text-fg-muted">
          {localName(order.restaurant.name ?? '', order.restaurant.nameI18n, lang)}
        </p>
      </Card>

      {step >= 0 && (
        <Card>
          <StatusTimeline
            currentIndex={status === 'DELIVERED' ? MILESTONES.length : step}
            steps={MILESTONES.map((s) => ({
              id: s,
              label: t(`orders.step.${s}`),
              at: at(s),
            }))}
          />
        </Card>
      )}

      {order.paymentMethod === 'COD' && order.paymentStatus === 'COD_DUE' && (
        <Card className="flex items-start gap-3" data-testid="order-cod">
          <Banknote aria-hidden className="mt-0.5 size-5 shrink-0 text-fg-muted" />
          <p className="text-sm">
            {t('orders.codDue', { total: formatMoney(order.total, lang) })}
          </p>
        </Card>
      )}

      {order.cancellable.allowed && <CancelOrder order={order} />}

      <Card data-testid="order-bill">
        <ul className="mb-3 flex flex-col gap-1 text-sm">
          {order.items.map((l) => (
            <li key={l.lineNo} className="flex justify-between gap-2">
              <span>
                {localName(l.name, l.nameI18n, lang)}
                {l.variantName ? ` (${l.variantName})` : ''} × {l.quantity}
              </span>
              <Money value={l.lineTotal} />
            </li>
          ))}
        </ul>
        <BillBreakdown
          lines={order.bill.lines}
          payable={order.bill.payable}
          savings={order.bill.savings}
        />
      </Card>

      {address && (
        <Card className="flex items-start gap-3" data-testid="order-address">
          <MapPin aria-hidden className="mt-0.5 size-5 shrink-0 text-fg-muted" />
          <div className="flex flex-col text-sm">
            <span>
              {addressLine({
                houseNo: address.houseNo ?? '',
                buildingStreet: address.buildingStreet ?? null,
                landmark: address.landmark ?? '',
                pinCode: address.pinCode ?? '',
              })}
            </span>
            {order.deliveryInstructions && (
              <span className="text-fg-muted">{order.deliveryInstructions}</span>
            )}
          </div>
        </Card>
      )}
      {order.customerNote && (
        <p className="text-sm text-fg-muted" data-testid="order-note">
          {t('orders.yourNote', { note: order.customerNote })}
        </p>
      )}
      <Button asChild variant="secondary">
        <Link to="/orders/$orderId/help" params={{ orderId: order.id }} data-testid="order-help">
          <CircleHelp aria-hidden className="size-5" />
          {t('orders.help')}
        </Link>
      </Button>
    </>
  );
}

function CancelOrder({ order }: { order: Order }) {
  const { t, i18n } = useTranslation('customer');
  const lang = i18n.language ?? 'en';
  const [open, setOpen] = useState(false);
  const [reason, setReason] = useState<string>();
  const cancel = useCancelOrder(order.id);
  const intent = useIdempotencyKey();
  const reasons = order.cancellable.reasonCodes ?? [];
  const freeUntil = order.cancellable.freeUntil;

  function confirm() {
    if (!reason) return;
    cancel.mutate(
      { key: intent.key, reasonCode: reason },
      {
        onSuccess: () => {
          intent.reset();
          setOpen(false);
        },
        onError: () => intent.reset(),
      },
    );
  }

  return (
    <Card className="flex flex-col gap-2" data-testid="order-cancel">
      {freeUntil && order.status !== 'PLACED' && (
        <p className="text-sm text-fg-muted">
          {t('orders.cancelUntil', { time: formatTime(freeUntil, lang) })}
        </p>
      )}
      <Dialog
        open={open}
        onOpenChange={(o) => {
          setOpen(o);
          if (!o) cancel.reset();
        }}
        title={t('orders.cancelTitle')}
        description={t('orders.cancelBody')}
        trigger={
          <Button variant="secondary" className="self-start" data-testid="order-cancel-open">
            {t('orders.cancel')}
          </Button>
        }
        footer={
          <Button
            variant="danger"
            fullWidth
            disabled={!reason}
            loading={cancel.isPending}
            onClick={confirm}
            data-testid="order-cancel-confirm"
          >
            {t('orders.cancelConfirm')}
          </Button>
        }
      >
        <RadioGroup
          label={t('orders.cancelReason')}
          value={reason}
          onValueChange={setReason}
          options={reasons.map((r) => ({
            value: r,
            label: t([`orders.cancelReasons.${r}`, 'orders.cancelReasons.CUSTOMER_OTHER']),
          }))}
        />
        {cancel.error && (
          <p role="alert" className="mt-2 text-sm text-danger">
            {t([`errors:${cancel.error.code}`, 'errors:generic'])}
          </p>
        )}
      </Dialog>
    </Card>
  );
}
