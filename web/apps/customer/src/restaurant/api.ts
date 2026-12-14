import { useQuery } from '@tanstack/react-query';
import {
  type ApiError,
  type PublicMenu,
  qk,
  type RestaurantDetail,
  unwrap,
} from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';
import { pinKey } from '../lib/pin';

export function useRestaurant(id: string, pin: { lat: number; lng: number } | null) {
  const { api } = useApiClient();
  return useQuery<RestaurantDetail, ApiError>({
    queryKey: [...qk.restaurants.detail(id), pin ? pinKey(pin) : 'no-pin'],
    queryFn: () =>
      unwrap(
        api.GET('/public/restaurants/{restaurantId}', {
          params: { path: { restaurantId: id }, query: pin ? { lat: pin.lat, lng: pin.lng } : {} },
        }),
      ),
  });
}

export function useMenu(id: string) {
  const { api } = useApiClient();
  return useQuery<PublicMenu, ApiError>({
    queryKey: qk.restaurants.menu(id),
    queryFn: () =>
      unwrap(
        api.GET('/public/restaurants/{restaurantId}/menu', {
          params: { path: { restaurantId: id } },
        }),
      ),
    staleTime: 30_000,
  });
}
