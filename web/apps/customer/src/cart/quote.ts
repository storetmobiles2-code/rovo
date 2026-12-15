import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { type ApiError, qk, type Quote, type QuoteRequest, unwrap } from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';
import type { DeliveryLocation } from '../location/store';

export type PayMethod = QuoteRequest['paymentMethod'];
import type { Cart } from './store';

/** Where the cart goes: a saved address (an orderable quote) or a pin (a guest preview). */
export type QuoteTarget = { addressId: string } | Pick<DeliveryLocation, 'lat' | 'lng'>;

/**
 * The quote body for a device cart. A signed-in customer's cart is priced for their saved
 * address, which gives an orderable quote; otherwise it is priced for the browsing pin, which the
 * server returns as a preview (quoteId null). The cart shows the online bill; checkout asks for a
 * cash-on-delivery quote, which is the one the order is placed from.
 */
export function quoteRequest(cart: Cart, to: QuoteTarget, method: PayMethod = 'ONLINE'): QuoteRequest {
  const where =
    'addressId' in to ? { addressId: to.addressId } : { location: { lat: to.lat, lng: to.lng } };
  return {
    restaurantId: cart.restaurantId,
    lines: cart.lines.map((l) => ({
      menuItemId: l.itemId,
      variantId: l.variantId,
      addonIds: l.addonIds,
      quantity: l.qty,
    })),
    ...where,
    paymentMethod: method,
  };
}

/** The query key a cart's quote is cached under (checkout swaps in a fresh quote on QUOTE_CHANGED). */
export function quoteKey(cart: Cart | null, to: QuoteTarget | null, method: PayMethod = 'ONLINE') {
  return qk.quote(cart && to ? JSON.stringify(quoteRequest(cart, to, method)) : '');
}

export function useQuote(cart: Cart | null, to: QuoteTarget | null, method: PayMethod = 'ONLINE') {
  const { api } = useApiClient();
  const body = cart && to ? quoteRequest(cart, to, method) : null;
  return useQuery<Quote, ApiError>({
    queryKey: qk.quote(body ? JSON.stringify(body) : ''),
    enabled: Boolean(body),
    queryFn: () => unwrap(api.POST('/cart/quote', { body: body! })),
    placeholderData: keepPreviousData,
    // A quote is good for 10 minutes; refresh well inside that while the cart is open.
    staleTime: 60_000,
    refetchInterval: 5 * 60_000,
    retry: false,
  });
}
