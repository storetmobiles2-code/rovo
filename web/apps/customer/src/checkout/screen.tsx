import { useQueryClient } from '@tanstack/react-query';
import { useNavigate } from '@tanstack/react-router';
import { Banknote, MapPin, ShoppingBag } from 'lucide-react';
import { useState } from 'react';
import { type ApiError, isApiError, type Quote, type QuoteIssue } from '@rovo/api-client';
import { useIdempotencyKey } from '@rovo/api-client/react';
import { useTranslation } from '@rovo/i18n';
import {
  BillBreakdown,
  Button,
  Card,
  EmptyState,
  Field,
  inputClass,
  Money,
  Skeleton,
} from '@rovo/ui';
import { formatMoney } from '@rovo/utils';
import { addressLine, deliveryAddress, useAddresses } from '../addresses/api';
import { useAddressLabel } from '../addresses/label';
import { usePickedAddressId } from '../addresses/store';
import { quoteKey, useQuote } from '../cart/quote';
import { type Cart, clearCart, useCart } from '../cart/store';
import { Protected } from '../guard';
import { localName } from '../lib/names';
import { Screen } from '../lib/screen';
import { usePlaceOrder } from '../orders/api';

/** Longest note the server takes (doc 13 O-02). */
export const NOTE_MAX = 200;

/** Cash-on-delivery problems the quote reports when the bill can't be paid that way. */
const COD_ISSUES = new Set(['COD_NOT_AVAILABLE', 'COD_DISABLED_FOR_CUSTOMER', 'COD_LIMIT_EXCEEDED']);

/** Checkout (E18-S01): address, cash on delivery, notes, the final bill and Place order. */
export function CheckoutScreen() {
  return (
    <Protected>
      <CheckoutGate />
    </Protected>
  );
}

function CheckoutGate() {
  const { t } = useTranslation('customer');
  const navigate = useNavigate();
  const cart = useCart();
  if (!cart) {
    return (
      <Screen
        title={t('screens.checkout.title')}
        testId="checkout-screen"
        onBack={() => void navigate({ to: '/cart' })}
      >
        <EmptyState
          icon={<ShoppingBag aria-hidden />}
          title={t('cart.emptyTitle')}
          description={t('cart.emptyBody')}
          action={<Button onClick={() => void navigate({ to: '/' })}>{t('cart.browse')}</Button>}
        />
      </Screen>
    );
  }
  return <CheckoutBody cart={cart} />;
}

type Notice = { kind: 'changed' } | { kind: 'error'; code: string };

function CheckoutBody({ cart }: { cart: Cart }) {
  const { t, i18n } = useTranslation('customer');
  const lang = i18n.language ?? 'en';
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const addresses = useAddresses();
  const picked = usePickedAddressId();
  const labelOf = useAddressLabel();
  const address = deliveryAddress(addresses.data, picked);
  const target = address ? { addressId: address.id } : null;
  const quote = useQuote(cart, target, 'COD');
  const place = usePlaceOrder();
  const intent = useIdempotencyKey();
  const [note, setNote] = useState('');
  const [instructions, setInstructions] = useState<string | undefined>();
  const [notice, setNotice] = useState<Notice | null>(null);

  const q = quote.data;
  const fresh = q && !quote.isPlaceholderData ? q : undefined;
  const issues = fresh?.issues ?? [];
  const codIssue = issues.find((i) => COD_ISSUES.has(i.code));
  const otherBlocking = issues.some((i) => i.blocking && !COD_ISSUES.has(i.code));
  const canPlace =
    Boolean(fresh?.quoteId && fresh.isOrderable) &&
    !codIssue &&
    !otherBlocking &&
    !quote.isFetching &&
    !place.isPending;
  const restaurantName = localName(cart.restaurantName, cart.restaurantNameI18n, lang);
  const instructionsValue = instructions ?? address?.deliveryInstructions ?? '';
  const backToCart = () => void navigate({ to: '/cart' });

  function onPlaceError(err: ApiError) {
    intent.reset();
    if (err.code === 'QUOTE_CHANGED') {
      const next = err.problem.quote as Quote | undefined;
      if (next) queryClient.setQueryData(quoteKey(cart, target, 'COD'), next);
      else void quote.refetch();
      setNotice({ kind: 'changed' });
      return;
    }
    if (err.code === 'QUOTE_EXPIRED' || err.code === 'QUOTE_ALREADY_USED') void quote.refetch();
    setNotice({ kind: 'error', code: err.code });
  }

  function placeOrder() {
    if (!fresh?.quoteId || !canPlace) return;
    setNotice(null);
    place.mutate(
      {
        key: intent.key,
        body: {
          quoteId: fresh.quoteId,
          customerNote: note.trim() || null,
          deliveryInstructions: instructionsValue.trim() || null,
        },
      },
      {
        onSuccess: (res) => {
          intent.reset();
          void navigate({
            to: '/orders/$orderId',
            params: { orderId: res.order.id },
            replace: true,
          }).then(clearCart);
        },
        onError: onPlaceError,
      },
    );
  }

  if (addresses.isPending) {
    return (
      <Screen title={t('screens.checkout.title')} testId="checkout-screen" onBack={backToCart}>
        <Skeleton height={240} />
      </Screen>
    );
  }

  return (
    <Screen title={t('screens.checkout.title')} testId="checkout-screen" onBack={backToCart}>
      <p className="text-lg font-semibold" data-testid="checkout-restaurant">
        {restaurantName}
      </p>

      {address ? (
        <Card className="flex items-start gap-3" data-testid="checkout-address">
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
              void navigate({ to: '/account/addresses', search: { redirect: '/checkout' } })
            }
            aria-label={t('cart.changeAddress')}
          >
            {t('cart.change')}
          </Button>
        </Card>
      ) : (
        <Card className="flex flex-col gap-3" data-testid="checkout-no-address">
          <p>{t('cart.addAddressBody')}</p>
          <Button
            onClick={() =>
              void navigate({ to: '/account/addresses/new', search: { redirect: '/checkout' } })
            }
          >
            {t('cart.addAddress')}
          </Button>
        </Card>
      )}

      <Card className="flex items-start gap-3" data-testid="checkout-payment">
        <Banknote aria-hidden className="mt-0.5 size-5 shrink-0 text-fg-muted" />
        <div className="flex flex-col">
          <span className="font-semibold">{t('checkout.cod')}</span>
          <span className="text-sm text-fg-muted">{t('checkout.codBody')}</span>
        </div>
      </Card>

      {notice && <NoticeCard notice={notice} />}

      {quote.isError ? (
        quote.error && isApiError(quote.error) && quote.error.status === 422 ? (
          <Card role="alert" className="flex flex-col gap-2 border-danger" data-testid="checkout-blocked">
            <p className="font-semibold">{t([`errors:${quote.error.code}`, 'errors:generic'])}</p>
            <Button variant="secondary" size="sm" className="self-start" onClick={backToCart}>
              {t('checkout.backToCart')}
            </Button>
          </Card>
        ) : (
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
        )
      ) : !q ? (
        address && <Skeleton height={200} />
      ) : (
        <>
          {codIssue && <CodIssue issue={codIssue} />}
          {otherBlocking && (
            <Card role="alert" className="flex flex-col gap-2 border-danger" data-testid="checkout-needs-cart">
              <p className="text-sm">{t('checkout.fixCart')}</p>
              <Button variant="secondary" size="sm" className="self-start" onClick={backToCart}>
                {t('checkout.backToCart')}
              </Button>
            </Card>
          )}
          <Card aria-busy={quote.isFetching || undefined} data-testid="checkout-bill">
            <ul className="mb-3 flex flex-col gap-1 text-sm">
              {q.lines
                .filter((l) => l.available)
                .map((l) => (
                  <li key={l.lineNo} className="flex justify-between gap-2">
                    <span>
                      {localName(l.name, l.nameI18n, lang)}
                      {l.variantName ? ` (${l.variantName})` : ''} × {l.quantity}
                    </span>
                    <Money value={l.lineTotal} />
                  </li>
                ))}
            </ul>
            <BillBreakdown lines={q.bill.lines} payable={q.bill.payable} savings={q.bill.savings} />
            <p className="mt-3 text-sm text-fg-muted">
              {t('discovery.eta', { min: q.eta.minMinutes, max: q.eta.maxMinutes })}
            </p>
          </Card>
        </>
      )}

      <Field label={t('checkout.noteLabel')} hint={t('checkout.noteHint')}>
        {(field) => (
          <textarea
            {...field}
            className={`${inputClass} min-h-20 py-2`}
            maxLength={NOTE_MAX}
            value={note}
            onChange={(e) => setNote(e.target.value)}
            data-testid="checkout-note"
          />
        )}
      </Field>
      <Field label={t('checkout.instructionsLabel')} hint={t('checkout.instructionsHint')}>
        {(field) => (
          <textarea
            {...field}
            className={`${inputClass} min-h-20 py-2`}
            maxLength={NOTE_MAX}
            value={instructionsValue}
            onChange={(e) => setInstructions(e.target.value)}
            data-testid="checkout-instructions"
          />
        )}
      </Field>

      <Button
        size="lg"
        fullWidth
        disabled={!canPlace}
        loading={place.isPending}
        onClick={placeOrder}
        data-testid="checkout-place"
      >
        {q && canPlace
          ? t('checkout.placeWithTotal', { total: formatMoney(q.bill.payable, lang) })
          : t('checkout.place')}
      </Button>
    </Screen>
  );
}

function NoticeCard({ notice }: { notice: Notice }) {
  const { t } = useTranslation('customer');
  if (notice.kind === 'changed') {
    return (
      <Card role="alert" className="flex flex-col gap-1 border-warning bg-warning-bg" data-testid="checkout-changed">
        <p className="font-semibold">{t('checkout.changedTitle')}</p>
        <p className="text-sm">{t('checkout.changedBody')}</p>
      </Card>
    );
  }
  return (
    <Card role="alert" className="border-danger" data-testid="checkout-error">
      <p>{t([`errors:${notice.code}`, 'errors:generic'])}</p>
    </Card>
  );
}

function CodIssue({ issue }: { issue: QuoteIssue }) {
  const { t, i18n } = useTranslation('customer');
  const limit = issue.params?.limitPaise;
  return (
    <Card role="alert" className="border-danger" data-testid="checkout-cod-issue">
      <p className="text-sm">
        {issue.code === 'COD_LIMIT_EXCEEDED' && typeof limit === 'number'
          ? t('checkout.issue.COD_LIMIT_EXCEEDED', {
              limit: formatMoney(limit, i18n.language ?? 'en'),
            })
          : t(`checkout.issue.${issue.code}`)}
      </p>
    </Card>
  );
}
