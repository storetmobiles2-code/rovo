import { useMutation, useQueryClient } from '@tanstack/react-query';
import { type ApiError, type Me, qk, unwrap } from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';

/** `PATCH /me`: name or message language. The answer replaces the cached session. */
export function useUpdateMe() {
  const client = useApiClient();
  const queryClient = useQueryClient();
  return useMutation<Me, ApiError, { fullName?: string | null; preferredLocale?: 'en' | 'te' }>({
    mutationFn: (body) => unwrap(client.api.PATCH('/me', { body })),
    onSuccess: (me) => queryClient.setQueryData(qk.me(), me),
  });
}
