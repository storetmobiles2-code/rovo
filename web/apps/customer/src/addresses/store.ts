import { createPersistedStore } from '../lib/persisted';

/**
 * The saved address picked for delivery on this device (`rovo.address.v1`). Only the id is
 * kept: the address itself always comes from the server.
 */
export const pickedAddressStore = createPersistedStore<string | null>(
  'rovo.address.v1',
  null,
  (raw) => (raw === null || typeof raw === 'string' ? raw : undefined),
);

export const usePickedAddressId = () => pickedAddressStore.use();
