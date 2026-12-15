import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  type AdminCity,
  type AdminLocality,
  type AdminZone,
  type ApiError,
  type CityPatch,
  idempotencyHeaders,
  ifMatch,
  type LocalityCreate,
  type LocalityPatch,
  qk,
  unwrap,
  type ZoneCreate,
  type ZonePause,
  type ZoneUpdate,
} from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';

export type Wrap = <T>(fn: () => Promise<T>) => Promise<T>;

export const ZONE_PAUSE_REASONS = [
  'RAIN',
  'RIDER_SHORTAGE',
  'LAW_AND_ORDER',
  'FESTIVAL',
  'TECHNICAL',
  'OTHER',
] as const;

export const CITY_STATUSES = ['PLANNED', 'LIVE', 'PAUSED', 'RETIRED'] as const;

export function useCities() {
  const { api } = useApiClient();
  return useQuery<{ items: AdminCity[] }, ApiError>({
    queryKey: qk.admin.list('cities', {}),
    queryFn: () => unwrap(api.GET('/admin/cities')),
  });
}

export function useZones(cityId: string) {
  const { api } = useApiClient();
  return useQuery<{ items: AdminZone[] }, ApiError>({
    queryKey: qk.admin.list('zones', { cityId }),
    queryFn: () => unwrap(api.GET('/admin/zones', { params: { query: { cityId } } })),
  });
}

export function useLocalities(cityId: string, q: string) {
  const { api } = useApiClient();
  return useQuery<{ items: AdminLocality[] }, ApiError>({
    queryKey: qk.admin.list('localities', { cityId, q }),
    queryFn: () =>
      unwrap(api.GET('/admin/localities', { params: { query: { cityId, q: q || undefined } } })),
  });
}

/** Marks every geography list stale: zone changes move counts on the city card too. */
function useInvalidate() {
  const queryClient = useQueryClient();
  return () => {
    for (const k of ['cities', 'zones', 'localities'])
      void queryClient.invalidateQueries({ queryKey: ['admin', k, 'list'] });
  };
}

/** City rename or status change; a status change needs a recent step-up (`wrap`). */
export function useUpdateCity(wrap: Wrap) {
  const { api } = useApiClient();
  const invalidate = useInvalidate();
  return useMutation<AdminCity, unknown, { city: AdminCity; body: CityPatch }>({
    mutationFn: ({ city, body }) =>
      wrap(() =>
        unwrap(
          api.PATCH('/admin/cities/{id}', {
            params: { path: { id: city.id }, header: { 'If-Match': ifMatch(city.version) } },
            body,
          }),
        ),
      ),
    onSuccess: invalidate,
  });
}

export type ZoneSave =
  | { kind: 'create'; body: ZoneCreate; key: string }
  | { kind: 'update'; zone: AdminZone; body: ZoneUpdate };

export function useSaveZone() {
  const { api } = useApiClient();
  const invalidate = useInvalidate();
  return useMutation<AdminZone, ApiError, ZoneSave>({
    mutationFn: (save) =>
      save.kind === 'create'
        ? unwrap(
            api.POST('/admin/zones', {
              params: { header: idempotencyHeaders(save.key) },
              body: save.body,
            }),
          )
        : unwrap(
            api.PUT('/admin/zones/{id}', {
              params: {
                path: { id: save.zone.id },
                header: { 'If-Match': ifMatch(save.zone.version) },
              },
              body: save.body,
            }),
          ),
    onSuccess: invalidate,
  });
}

export type ZoneCommand =
  | { kind: 'activate' }
  | { kind: 'deactivate'; reason: string }
  | { kind: 'pause'; body: ZonePause }
  | { kind: 'resume' };

/** Zone status commands (doc 16 §9.3); deactivating a LIVE city's last zone needs a step-up. */
export function useZoneCommand(wrap: Wrap) {
  const { api } = useApiClient();
  const invalidate = useInvalidate();
  return useMutation<AdminZone, unknown, { id: string; command: ZoneCommand; key: string }>({
    mutationFn: ({ id, command, key }) => {
      const params = { path: { id }, header: idempotencyHeaders(key) };
      switch (command.kind) {
        case 'activate':
          return unwrap(api.POST('/admin/zones/{id}/activate', { params }));
        case 'deactivate':
          return wrap(() =>
            unwrap(
              api.POST('/admin/zones/{id}/deactivate', {
                params,
                body: { reason: command.reason },
              }),
            ),
          );
        case 'pause':
          return unwrap(api.POST('/admin/zones/{id}/pause', { params, body: command.body }));
        case 'resume':
          return unwrap(api.POST('/admin/zones/{id}/resume', { params }));
      }
    },
    onSuccess: invalidate,
  });
}

export type LocalitySave =
  | { kind: 'create'; body: LocalityCreate; key: string }
  | { kind: 'update'; locality: AdminLocality; body: LocalityPatch };

export function useSaveLocality() {
  const { api } = useApiClient();
  const invalidate = useInvalidate();
  return useMutation<AdminLocality, ApiError, LocalitySave>({
    mutationFn: (save) =>
      save.kind === 'create'
        ? unwrap(
            api.POST('/admin/localities', {
              params: { header: idempotencyHeaders(save.key) },
              body: save.body,
            }),
          )
        : unwrap(
            api.PATCH('/admin/localities/{id}', {
              params: {
                path: { id: save.locality.id },
                header: { 'If-Match': ifMatch(save.locality.version) },
              },
              body: save.body,
            }),
          ),
    onSuccess: invalidate,
  });
}
