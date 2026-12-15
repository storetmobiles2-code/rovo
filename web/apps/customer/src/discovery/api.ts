import { keepPreviousData, useInfiniteQuery, useQuery } from '@tanstack/react-query';
import {
  type ApiError,
  type Cuisine,
  qk,
  type RestaurantList,
  type SearchResults,
  unwrap,
} from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';
import { pinKey } from '../lib/pin';

export type SortOrder = 'relevance' | 'rating' | 'eta' | 'costLow' | 'costHigh';

export interface DiscoverFilters {
  veg: boolean;
  cuisine: string | null;
  sort: SortOrder;
}

type Pin = { lat: number; lng: number };

export function useRestaurants(pin: Pin | null, f: DiscoverFilters) {
  const { api } = useApiClient();
  return useInfiniteQuery<RestaurantList, ApiError>({
    queryKey: qk.restaurants.list(pin ? pinKey(pin) : '', {
      veg: f.veg,
      cuisine: f.cuisine ?? undefined,
      sort: f.sort,
    }),
    enabled: Boolean(pin),
    initialPageParam: undefined,
    queryFn: ({ pageParam }) =>
      unwrap(
        api.GET('/public/restaurants', {
          params: {
            query: {
              lat: pin!.lat,
              lng: pin!.lng,
              veg: f.veg || undefined,
              cuisine: f.cuisine ?? undefined,
              sort: f.sort === 'relevance' ? undefined : f.sort,
              cursor: pageParam as string | undefined,
            },
          },
        }),
      ),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    placeholderData: keepPreviousData,
  });
}

export function useCuisines(cityId: string | null) {
  const { api } = useApiClient();
  return useQuery<Cuisine[], ApiError>({
    queryKey: qk.geo.cuisines(cityId ?? ''),
    queryFn: () =>
      unwrap(api.GET('/public/cuisines', { params: { query: { cityId: cityId ?? undefined } } })),
    staleTime: 5 * 60_000,
  });
}

export function useSearch(pin: Pin | null, q: string) {
  const { api } = useApiClient();
  const term = q.trim();
  return useQuery<SearchResults, ApiError>({
    queryKey: qk.restaurants.search(pin ? pinKey(pin) : '', term),
    enabled: Boolean(pin) && term.length >= 2,
    queryFn: () =>
      unwrap(
        api.GET('/public/search', { params: { query: { q: term, lat: pin!.lat, lng: pin!.lng } } }),
      ),
    placeholderData: keepPreviousData,
  });
}
