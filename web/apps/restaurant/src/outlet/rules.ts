import type { PartnerRestaurant } from '@rovo/api-client';

/** Outlets whose hours and menu can be managed (operating routes answer 404 before approval). */
const OPERATING = new Set<PartnerRestaurant['status']>(['ACTIVE', 'SUSPENDED']);

/** The outlet this session works on: the active context, else the first approved outlet. */
export function pickOutlet(
  all: readonly PartnerRestaurant[],
  activeContext: string | null | undefined,
): PartnerRestaurant | undefined {
  const live = all.filter((r) => OPERATING.has(r.status));
  const activeId = activeContext?.startsWith('restaurant:')
    ? activeContext.slice('restaurant:'.length)
    : undefined;
  return live.find((r) => r.id === activeId) ?? live[0];
}

/** Owners and staff with MENU_EDIT change the menu; anyone on the outlet switches stock. */
export function canEditMenu(r: PartnerRestaurant): boolean {
  return r.myRole === 'RESTAURANT_OWNER' || r.myPermissions.includes('MENU_EDIT');
}
