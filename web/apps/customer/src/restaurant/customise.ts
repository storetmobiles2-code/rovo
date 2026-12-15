import type { AddonGroup, ItemVariant, MenuItem } from '@rovo/api-client';

/** True when an item opens the sheet instead of adding straight away (CUS-CUST-001). */
export const needsSheet = (item: MenuItem): boolean =>
  (item.variants?.length ?? 0) > 0 || (item.addonGroups?.length ?? 0) > 0;

/** The variant picked when the sheet opens: the default, else the first available. */
export function defaultVariant(item: MenuItem): ItemVariant | undefined {
  const available = (item.variants ?? []).filter((v) => v.isAvailable !== false);
  return available.find((v) => v.isDefault) ?? available[0];
}

export interface GroupProblem {
  groupId: string;
  kind: 'min' | 'max';
  limit: number;
}

/** Checks an add-on selection against each group's min and max (CUS-CUST-002). */
export function addonProblems(
  groups: readonly AddonGroup[],
  picked: ReadonlySet<string>,
): GroupProblem[] {
  const out: GroupProblem[] = [];
  for (const g of groups) {
    const n = g.addons.filter((a) => picked.has(a.id)).length;
    if (n < g.minSelect) out.push({ groupId: g.id, kind: 'min', limit: g.minSelect });
    else if (n > g.maxSelect) out.push({ groupId: g.id, kind: 'max', limit: g.maxSelect });
  }
  return out;
}

/**
 * Menu price of one unit: the variant's absolute price (R: one variant group, absolute prices)
 * or the item price, plus the picked add-ons. Preview only; the quote is the authority.
 */
export function unitPaise(
  item: MenuItem,
  variant: ItemVariant | undefined,
  picked: ReadonlySet<string>,
): number {
  const base = variant ? variant.price.amountPaise : item.price.amountPaise;
  let addons = 0;
  for (const g of item.addonGroups ?? [])
    for (const a of g.addons) if (picked.has(a.id)) addons += a.price.amountPaise;
  return base + addons;
}
