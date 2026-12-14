import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  type ApiError,
  ifMatch,
  type MenuCategory,
  type MenuItem,
  type MenuItemInput,
  type MenuItemPatch,
  type PartnerMenu,
  qk,
  unwrap,
} from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';

export function useMenu(restaurantId: string) {
  const { api } = useApiClient();
  return useQuery<PartnerMenu, ApiError>({
    queryKey: qk.partner.menu(restaurantId),
    queryFn: () =>
      unwrap(
        api.GET('/partner/restaurants/{restaurantId}/menu', { params: { path: { restaurantId } } }),
      ),
  });
}

/** Finds an item and the category it sits in. */
export function findItem(
  menu: PartnerMenu | undefined,
  itemId: string,
): { item: MenuItem; category: MenuCategory } | undefined {
  for (const category of menu?.categories ?? []) {
    const item = category.items.find((i) => i.id === itemId);
    if (item) return { item, category };
  }
  return undefined;
}

function useRefresh(restaurantId: string) {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: qk.partner.menu(restaurantId) });
}

export function useCreateCategory(restaurantId: string) {
  const { api } = useApiClient();
  const refresh = useRefresh(restaurantId);
  return useMutation<MenuCategory, ApiError, string>({
    mutationFn: (name) =>
      unwrap(
        api.POST('/partner/restaurants/{restaurantId}/menu-categories', {
          params: { path: { restaurantId } },
          body: { name },
        }),
      ),
    onSuccess: () => refresh(),
  });
}

export function useSaveItem(restaurantId: string, existing?: MenuItem) {
  const { api } = useApiClient();
  const refresh = useRefresh(restaurantId);
  return useMutation<MenuItem, ApiError, MenuItemInput>({
    mutationFn: (body) =>
      existing
        ? unwrap(
            api.PATCH('/partner/restaurants/{restaurantId}/menu-items/{id}', {
              params: {
                path: { restaurantId, id: existing.id },
                header: { 'If-Match': ifMatch(existing.version ?? 0) },
              },
              body: body satisfies MenuItemPatch,
            }),
          )
        : unwrap(
            api.POST('/partner/restaurants/{restaurantId}/menu-items', {
              params: { path: { restaurantId } },
              body,
            }),
          ),
    onSuccess: () => refresh(),
  });
}

export function useDeleteItem(restaurantId: string) {
  const { api } = useApiClient();
  const refresh = useRefresh(restaurantId);
  return useMutation<unknown, ApiError, string>({
    mutationFn: (id) =>
      unwrap(
        api.DELETE('/partner/restaurants/{restaurantId}/menu-items/{id}', {
          params: { path: { restaurantId, id } },
        }),
      ),
    onSuccess: () => refresh(),
  });
}

export function useSetAvailability(restaurantId: string) {
  const { api } = useApiClient();
  const refresh = useRefresh(restaurantId);
  const queryClient = useQueryClient();
  return useMutation<unknown, ApiError, { id: string; isAvailable: boolean }>({
    mutationFn: ({ id, isAvailable }) =>
      unwrap(
        api.POST('/partner/restaurants/{restaurantId}/menu-items/{id}/availability', {
          params: { path: { restaurantId, id } },
          body: { isAvailable },
        }),
      ),
    // Flip the switch at once; the refetch puts it back if the server said no.
    onMutate: ({ id, isAvailable }) => {
      queryClient.setQueryData<PartnerMenu>(qk.partner.menu(restaurantId), (menu) =>
        menu
          ? {
              ...menu,
              categories: menu.categories.map((c) => ({
                ...c,
                items: c.items.map((i) => (i.id === id ? { ...i, isAvailable } : i)),
              })),
            }
          : menu,
      );
    },
    onSettled: () => refresh(),
  });
}
