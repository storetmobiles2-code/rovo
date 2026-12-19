import { useQuery } from '@tanstack/react-query';
import {
  type AdminOrder,
  type AdminOrderRow,
  type AdminOrderView,
  type ApiError,
  type DailyCashReport,
  qk,
  unwrap,
} from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';

export const ORDER_VIEWS: readonly AdminOrderView[] = ['LIVE', 'TODAY', 'ISSUES'];

/** The order board for one view; the live view refreshes itself. */
export function useOrderBoard(view: AdminOrderView, q: string) {
  const { api } = useApiClient();
  return useQuery<{ items: AdminOrderRow[] }, ApiError>({
    queryKey: qk.admin.list('orders', { view, q }),
    queryFn: () =>
      unwrap(api.GET('/admin/orders', { params: { query: { view, q: q || undefined } } })),
    refetchInterval: view === 'LIVE' ? 15_000 : false,
  });
}

export function useAdminOrder(id: string) {
  const { api } = useApiClient();
  return useQuery<AdminOrder, ApiError>({
    queryKey: qk.admin.detail('orders', id),
    queryFn: () =>
      unwrap(api.GET('/admin/orders/{orderId}', { params: { path: { orderId: id } } })),
    refetchInterval: 30_000,
  });
}

/** One city's cash day (GET /admin/reports/daily-cash). */
export function useDailyCash(cityId: string | undefined, date: string) {
  const { api } = useApiClient();
  return useQuery<DailyCashReport, ApiError>({
    queryKey: qk.admin.list('daily-cash', { cityId, date }),
    queryFn: () =>
      unwrap(
        api.GET('/admin/reports/daily-cash', {
          params: { query: { cityId: cityId!, date: date || undefined } },
        }),
      ),
    enabled: !!cityId,
  });
}
