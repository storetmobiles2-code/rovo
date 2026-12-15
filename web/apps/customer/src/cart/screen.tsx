import { Link, useNavigate } from '@tanstack/react-router';
import { MapPin, Minus, Plus, ShoppingBag, Trash2 } from 'lucide-react';
import { useEffect } from 'react';
import { isApiError, type Quote, type QuoteIssue } from '@rovo/api-client';
import { useSession } from '@rovo/auth';
import { useTranslation } from '@rovo/i18n';
import {
  BillBreakdown,
  Button,
  Card,
  EmptyState,
  IconButton,
  Money,
  Skeleton,
  VegMarker,
} from '@rovo/ui';
import { addressLine, deliveryAddress, useAddresses } from '../addresses/api';
import { useAddressLabel } from '../addresses/label';
import { usePickedAddressId } from '../addresses/store';
import { formatClock } from '../lib/format';
import { localName } from '../lib/names';
import { Screen } from '../lib/screen';
import { useDeliveryLocation } from '../location/store';
import { vegToFood } from '../restaurant/diet';
import { type QuoteTarget, useQuote } from './quote';
import {
  type Cart,
  type CartLine,
  cartStore,
  clearCart,
  MAX_QTY,
  setLineQty,
  useCart,
} from './store';

/** Line problems the quote reports by line number (shown on the line, not billed). */
const LINE_ISSUES = new Set(['ITEM_UNAVAILABLE', 'ADDON_SELECTION_INVALID']);
/** Issue codes this screen has words for; anything else falls back to a generic line. */
const KNOWN_ISSUES = new Set([
  'MIN_ORDER_NOT_MET',
  'SMALL_CART_FEE_APPLIES',
  'COUPON_NOT_APPLICABLE',
]);

const paramPaise = (issue: QuoteIssue, name: string): number => {
  const v = issue.params?.[name];
  return typeof v === 'number' && Number.isInteger(v) ? v : 0;
};

/** Device cart priced by the server quote (E17-S04). */
export function CartScreen() {
  const { t } = useTranslation('customer');
  const navigate = useNavigate();
  const cart = useCart();

  if (!cart) {
    return (
      <Screen title={t('screens.cart.title')} testId="cart-screen">
        <EmptyState
          icon={<ShoppingBag aria-hidden />}
          title={t('cart.emptyTitle')}
          description={t('cart.emptyBody')}
          action={<Button onClick={() => void navigate({ to: '/' })}>{t('cart.browse')}</Button>}
        />
      </Screen>
    );
  }
  return <CartBody cart={cart} />;
}

function CartBody({ cart }: { cart: Cart }) {
  const { t, i18n } = useTranslation('customer');
  const lang = i18n.language ?? 'en';
  const navigate = useNavigate();
  const loc = useDeliveryLocation();
  const session = useSession();
  const signedIn = session.status === 'authenticated';
  const addresses = useAddresses();
  const picked = usePickedAddressId();
  const labelOf = useAddressLabel();
  const address = signedIn ? deliveryAddress(addresses.data, picked) : undefined;
  // A signed-in cart is priced for the saved address, so wait for the list rather than price it
  // twice; a guest's, or one with no saved address yet, is a preview for the browsing pin.
  const waiting = session.status === 'loading' || (signedIn && addresses.isPending);
  const target: QuoteTarget | null = waiting ? null : address ? { addressId: address.id } : loc;
  const hasLocation = Boolean(address || loc);
  const needsAddress = signedIn && !addresses.isPending && !address;
  const quote = useQuote(cart, target);
  const q = quote.data;
  // Only trust a quote for the cart as it is now (a placeholder can be for the previous cart).
  const fresh = q && !quote.isPlaceholderData ? q : undefined;
  const blocked =
    quote.error && isApiError(quote.error) && quote.error.status === 422 ? quote.error : null;
  const issues = fresh?.issues ?? [];
  const blockingIssue = issues.some((i) => i.blocking);
  const changed = fresh ? priceChanges(cart, fresh) : [];
  const menuChanged = Boolean(
    fresh?.menuVersion && cart.menuVersion && fresh.menuVersion !== cart.menuVersion,
  );
  const canContinue = Boolean(fresh) && !blocked && !blockingIssue && !quote.isFetching;
  const restaurantName = localName(cart.restaurantName, cart.restaurantNameI18n, lang);

  // A quote that names the restaurant's current menu version becomes the cart's baseline once
  // the customer has seen any change.
  useEffect(() => {
    if (
      fresh &&
      changed.length === 0 &&
      !menuChanged &&
      fresh.menuVersion &&
      cart.menuVersion === 0
    ) {
      cartStore.set((c) => (c ? { ...c, menuVersion: fresh.menuVersion ?? 0 } : c));
    }
  }, [fresh, changed.length, menuChanged, cart.menuVersion]);

  function acceptChanges() {
    if (!fresh) return;
    cartStore.set((c) =>
      c
        ? {
            ...c,
            menuVersion: fresh.menuVersion ?? c.menuVersion,
            lines: c.lines.map((l, i) => {
              const ql = fresh.lines[i];
              return ql && ql.menuItemId === l.itemId
                ? { ...l, unitPaise: ql.unitPrice.amountPaise }
                : l;
            }),
          }
        : c,
    );
  }

  function checkout() {
    if (needsAddress)
      void navigate({ to: '/account/addresses/new', search: { redirect: '/cart' } });
    else if (signedIn) void navigate({ to: '/checkout' });
    else void navigate({ to: '/login', search: { redirect: '/cart' } });
  }

  return (
    <Screen title={t('screens.cart.title')} testId="cart-screen">
      <Link
        to="/$city/r/$restaurantId"
        params={{ city: cart.city, restaurantId: cart.restaurantId }}
        className="text-lg font-semibold underline-offset-2 hover:underline"
        data-testid="cart-restaurant"
      >
        {restaurantName}
      </Link>

      {(changed.length > 0 || menuChanged) && (
        <Card
          role="status"
          className="flex flex-col gap-2 border-warning bg-warning-bg"
          data-testid="cart-changed"
        >
          <p className="font-semibold">{t('cart.changedTitle')}</p>
          <p className="text-sm">{t('cart.changedBody')}</p>
          <Button variant="secondary" size="sm" className="self-start" onClick={acceptChanges}>
            {t('cart.changedOk')}
          </Button>
        </Card>
      )}

      <ul
        className="flex flex-col divide-y divide-border-subtle rounded-lg border border-border-subtle bg-surface"
        data-testid="cart-lines"
      >
        {cart.lines.map((line, i) => (
          <CartLineRow
            key={line.key}
            line={line}
            quoteLine={fresh?.lines[i]?.menuItemId === line.itemId ? fresh.lines[i] : undefined}
            issue={issues.find((x) => x.lineNo === i + 1 && LINE_ISSUES.has(x.code))}
          />
        ))}
      </ul>

      {address ? (
        <Card className="flex items-start gap-3" data-testid="cart-address">
          <MapPin aria-hidden className="mt-0.5 size-5 shrink-0 text-fg-muted" />
          <div className="flex min-w-0 flex-1 flex-col">
            <span className="font-semibold">
              {t('cart.deliverTo', { label: labelOf(address) })}
            </span>
            <span className="text-sm text-fg-muted">{addressLine(address)}</span>
          </div>
          <Button
            variant="ghost"
            size="sm"
            onClick={() =>
              void navigate({ to: '/account/addresses', search: { redirect: '/cart' } })
            }
            aria-label={t('cart.changeAddress')}
          >
            {t('cart.change')}
          </Button>
        </Card>
      ) : (
        needsAddress && (
          <Card
            className="flex flex-col gap-2 border-info bg-info-bg"
            data-testid="cart-add-address"
          >
            <p className="text-sm">{t('cart.addAddressBody')}</p>
          </Card>
        )
      )}

      {!hasLocation ? (
        <Card className="flex flex-col gap-3" data-testid="cart-needs-location">
          <p>{t('cart.needLocation')}</p>
          <Button onClick={() => void navigate({ to: '/location', search: { redirect: '/cart' } })}>
            {t('home.setLocation')}
          </Button>
        </Card>
      ) : blocked ? (
        <Card role="alert" className="flex flex-col gap-1 border-danger" data-testid="cart-blocked">
          <p className="font-semibold">{t([`errors:${blocked.code}`, 'errors:generic'])}</p>
          {blocked.code === 'RESTAURANT_CLOSED' && typeof blocked.problem.opensAt === 'string' && (
            <p className="text-sm">
              {t('cart.opensAt', { time: formatClock(blocked.problem.opensAt, lang) })}
            </p>
          )}
          <p className="text-sm text-fg-muted">{t('cart.keptForLater')}</p>
        </Card>
      ) : quote.isError ? (
        <Card role="alert" className="flex flex-col gap-2">
          <p>{t([`errors:${quote.error.code}`, 'errors:generic'])}</p>
          <Button
            variant="secondary"
            size="sm"
            className="self-start"
            onClick={() => void quote.refetch()}
          >
            {t('actions.retry', { ns: 'common' })}
          </Button>
        </Card>
      ) : !q ? (
        <Skeleton height={160} />
      ) : (
        <>
          <Issues issues={issues} />
          <Card aria-busy={quote.isFetching || undefined}>
            <BillBreakdown lines={q.bill.lines} payable={q.bill.payable} savings={q.bill.savings} />
            <p className="mt-3 text-sm text-fg-muted">
              {t('discovery.eta', { min: q.eta.minMinutes, max: q.eta.maxMinutes })}
            </p>
          </Card>
        </>
      )}

      <div className="flex flex-col gap-2">
        <Button
          size="lg"
          fullWidth
          disabled={!canContinue && !needsAddress}
          onClick={checkout}
          data-testid="cart-continue"
        >
          {needsAddress
            ? t('cart.addAddress')
            : signedIn
              ? t('cart.continue')
              : t('cart.loginToContinue')}
        </Button>
        <Button
          variant="ghost"
          onClick={clearCart}
          leadingIcon={<Trash2 aria-hidden className="size-5" />}
        >
          {t('cart.clear')}
        </Button>
      </div>
    </Screen>
  );
}

function CartLineRow({
  line,
  quoteLine,
  issue,
}: {
  line: CartLine;
  quoteLine?: Quote['lines'][number];
  issue?: QuoteIssue;
}) {
  const { t, i18n } = useTranslation('customer');
  const lang = i18n.language ?? 'en';
  const name = localName(line.name, line.nameI18n, lang);
  const unavailable = Boolean(issue) || quoteLine?.available === false;
  const priceMoved = quoteLine && quoteLine.unitPrice.amountPaise !== line.unitPaise;
  const total = quoteLine ? quoteLine.lineTotal.amountPaise : line.unitPaise * line.qty;
  const extras = [line.variantName, ...line.addonNames].filter(Boolean).join(', ');
  return (
    <li className="flex flex-col gap-2 p-4" data-testid={`cart-line-${line.itemId}`}>
      <div className="flex items-start gap-3">
        <VegMarker type={vegToFood(line.vegType)} className="mt-1" />
        <div className="flex min-w-0 flex-1 flex-col">
          <span className={`font-semibold ${unavailable ? 'text-fg-muted line-through' : ''}`}>
            {name}
          </span>
          {extras && <span className="text-sm text-fg-muted">{extras}</span>}
          {priceMoved && !unavailable && (
            <span className="text-sm text-warning" data-testid="cart-line-price-changed">
              {t('cart.priceWas')} <Money value={line.unitPaise} /> →{' '}
              <Money value={quoteLine.unitPrice} />
            </span>
          )}
        </div>
        <Money value={total} className="font-semibold" />
      </div>
      {unavailable ? (
        <div className="flex items-center justify-between gap-2">
          <span className="text-sm font-semibold text-danger" data-testid="cart-line-unavailable">
            {issue?.code === 'ADDON_SELECTION_INVALID'
              ? t('cart.optionsChanged')
              : t('cart.unavailable')}
          </span>
          <Button variant="secondary" size="sm" onClick={() => setLineQty(line.key, 0)}>
            {t('cart.remove')}
          </Button>
        </div>
      ) : (
        <div
          className="flex items-center gap-1 self-end"
          role="group"
          aria-label={t('menu.quantityOf', { name })}
        >
          <IconButton
            label={line.qty === 1 ? t('cart.remove') : t('menu.decrease')}
            onClick={() => setLineQty(line.key, line.qty - 1)}
          >
            {line.qty === 1 ? <Trash2 /> : <Minus />}
          </IconButton>
          <span className="w-6 text-center font-semibold tabular-nums" aria-live="polite">
            {line.qty}
          </span>
          <IconButton
            label={t('menu.increase')}
            onClick={() => setLineQty(line.key, line.qty + 1)}
            disabled={line.qty >= MAX_QTY}
          >
            <Plus />
          </IconButton>
        </div>
      )}
    </li>
  );
}

function Issues({ issues }: { issues: QuoteIssue[] }) {
  const { t } = useTranslation('customer');
  const shown = issues.filter((i) => !LINE_ISSUES.has(i.code) && !i.code.startsWith('COD_'));
  if (shown.length === 0) return null;
  return (
    <ul className="flex flex-col gap-2" data-testid="cart-issues">
      {shown.map((issue, i) => (
        <li key={`${issue.code}-${i}`}>
          <Card className={issue.blocking ? 'border-danger' : 'border-info bg-info-bg'}>
            {issue.code === 'SMALL_CART_FEE_APPLIES' ? (
              <p className="text-sm" data-testid="small-cart-nudge">
                {t('cart.issue.SMALL_CART_FEE_APPLIES.before')}{' '}
                <Money value={paramPaise(issue, 'addMorePaise')} />{' '}
                {t('cart.issue.SMALL_CART_FEE_APPLIES.middle')}{' '}
                <Money value={paramPaise(issue, 'feePaise')} />{' '}
                {t('cart.issue.SMALL_CART_FEE_APPLIES.after')}
              </p>
            ) : (
              <p className="text-sm">
                {KNOWN_ISSUES.has(issue.code)
                  ? t(`cart.issue.${issue.code}`)
                  : t('cart.issue.generic')}
              </p>
            )}
          </Card>
        </li>
      ))}
    </ul>
  );
}

/** Lines whose quoted unit price differs from the menu price the cart showed. */
function priceChanges(cart: Cart, q: Quote): string[] {
  return cart.lines
    .filter((l, i) => {
      const ql = q.lines[i];
      return (
        ql && ql.menuItemId === l.itemId && ql.available && ql.unitPrice.amountPaise !== l.unitPaise
      );
    })
    .map((l) => l.key);
}
