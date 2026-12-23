import { useQuery } from '@tanstack/react-query';
import { type ApiError, type ClientConfig, qk, unwrap } from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';

/** Public start-up configuration (`GET /config/client`): support contact, company details, links. */
export function useClientConfig() {
  const client = useApiClient();
  return useQuery<ClientConfig, ApiError>({
    queryKey: qk.config(client.app),
    queryFn: () => unwrap(client.api.GET('/config/client')),
    staleTime: 5 * 60_000,
  });
}
