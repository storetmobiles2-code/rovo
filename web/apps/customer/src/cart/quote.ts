import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { type ApiError, qk, type Quote, type QuoteRequest, unwrap } from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';
import type { DeliveryLocation } from '../location/store';
import type { Cart } from './store';

/**
 * The quote body for a device cart. Until saved addresses arrive the cart is priced for the
 * saved pin, which the server returns as a preview (quoteId null). The bill is shown for online
 * payment; COD limits are checked again at checkout.
 */
export function quoteRequest(cart: Cart, loc: Pick<DeliveryLocation, 'lat' | 'lng'>): QuoteRequest {
  return {
    restaurantId: cart.restaurantId,
    lines: cart.lines.map((l) => ({
      menuItemId: l.itemId,
      variantId: l.variantId,
      addonIds: l.addonIds,
      quantity: l.qty,
    })),
    location: { lat: loc.lat, lng: loc.lng },
    paymentMethod: 'ONLINE',
  };
}

export function useQuote(cart: Cart | null, loc: DeliveryLocation | null) {
  const { api } = useApiClient();
  const body = cart && loc ? quoteRequest(cart, loc) : null;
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
