import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  type Address,
  type AddressInput,
  type ApiError,
  qk,
  type SavedAddress,
  unwrap,
} from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';
import { useSession } from '@rovo/auth';

/** The most addresses a customer may keep (CUS-ADDR-004); the server enforces it too. */
export const MAX_ADDRESSES = 10;

/** The signed-in customer's saved addresses, the default first. Guests have none. */
export function useAddresses() {
  const { api } = useApiClient();
  const session = useSession();
  return useQuery<Address[], ApiError>({
    queryKey: qk.addresses.all(),
    queryFn: () => unwrap(api.GET('/me/addresses')),
    enabled: session.status === 'authenticated',
    staleTime: 60_000,
  });
}

export function useSaveAddress(addressId: string | undefined) {
  const { api } = useApiClient();
  const queryClient = useQueryClient();
  return useMutation<Address, ApiError, AddressInput>({
    mutationFn: async (body) => {
      if (addressId) {
        return unwrap(
          api.PATCH('/me/addresses/{id}', { params: { path: { id: addressId } }, body }),
        );
      }
      const saved: SavedAddress = await unwrap(api.POST('/me/addresses', { body }));
      return saved.address;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: qk.addresses.all() }),
  });
}

export function useDeleteAddress() {
  const { api } = useApiClient();
  const queryClient = useQueryClient();
  return useMutation<void, ApiError, string>({
    mutationFn: async (id) => {
      await unwrap(api.DELETE('/me/addresses/{id}', { params: { path: { id } } }));
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: qk.addresses.all() }),
  });
}

/** The address an order goes to: the one picked on this device, else the default. */
export function deliveryAddress(
  addresses: Address[] | undefined,
  pickedId: string | null,
): Address | undefined {
  if (!addresses?.length) return undefined;
  return (
    addresses.find((a) => a.id === pickedId) ?? addresses.find((a) => a.isDefault) ?? addresses[0]
  );
}

/** One line for an address: house, building, landmark and PIN. */
export function addressLine(
  a: Pick<Address, 'houseNo' | 'buildingStreet' | 'landmark' | 'pinCode'>,
) {
  return [a.houseNo, a.buildingStreet, a.landmark, a.pinCode].filter(Boolean).join(', ');
}
