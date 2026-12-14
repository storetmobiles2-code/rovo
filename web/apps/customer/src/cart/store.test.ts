import { beforeEach, describe, expect, it } from 'vitest';
import { addonProblems, needsSheet, unitPaise } from '../restaurant/customise';
import { dosa, item, R1, R2, resetStores } from '../test/render';
import {
  addToCart,
  CART_TTL_MS,
  cartCount,
  cartPreviewPaise,
  cartStore,
  type CartRestaurant,
  lineKey,
  MAX_QTY,
  type NewLine,
  parseCart,
  setLineQty,
} from './store';

const here: CartRestaurant = {
  restaurantId: R1,
  restaurantName: 'A',
  restaurantNameI18n: {},
  city: 'mbnr',
  menuVersion: 1,
};
const line = (over: Partial<NewLine> = {}): NewLine => ({
  itemId: 'i1',
  variantId: null,
  addonIds: [],
  name: 'Idli',
  nameI18n: {},
  vegType: 'VEG',
  variantName: null,
  addonNames: [],
  unitPaise: 4000,
  ...over,
});

beforeEach(() => resetStores());

describe('cart store', () => {
  it('merges the same dish with the same options into one line', () => {
    addToCart(here, line({ addonIds: ['b', 'a'] }));
    addToCart(here, line({ addonIds: ['a', 'b'] }));
    addToCart(here, line({ addonIds: ['a'] }));
    const cart = cartStore.get()!;
    expect(cart.lines).toHaveLength(2);
    expect(cart.lines[0]).toMatchObject({ qty: 2, addonIds: ['a', 'b'] });
    expect(lineKey('i1', null, ['b', 'a'])).toBe(lineKey('i1', null, ['a', 'b']));
    expect(cartCount(cart)).toBe(3);
    expect(cartPreviewPaise(cart)).toBe(12000);
  });

  it('holds one restaurant at a time unless told to replace', () => {
    addToCart(here, line());
    expect(addToCart({ ...here, restaurantId: R2 }, line())).toBe('other-restaurant');
    expect(cartStore.get()?.restaurantId).toBe(R1);
    expect(addToCart({ ...here, restaurantId: R2 }, line(), { replace: true })).toBe('added');
    expect(cartStore.get()?.restaurantId).toBe(R2);
  });

  it('caps a line at the most a customer can order and drops an emptied cart', () => {
    addToCart(here, line());
    const key = cartStore.get()!.lines[0]!.key;
    setLineQty(key, 99);
    expect(cartStore.get()?.lines[0]?.qty).toBe(MAX_QTY);
    setLineQty(key, 0);
    expect(cartStore.get()).toBeNull();
  });

  it('forgets a cart left alone for a day and ignores a damaged one', () => {
    addToCart(here, line());
    const stored = cartStore.get()!;
    expect(parseCart(stored, stored.updatedAt + 1000)).toMatchObject({ restaurantId: R1 });
    expect(parseCart(stored, stored.updatedAt + CART_TTL_MS + 1)).toBeNull();
    expect(parseCart({ lines: 'nope' })).toBeUndefined();
    expect(parseCart({ ...stored, lines: [{ qty: 'x' }] }, stored.updatedAt)).toBeNull();
  });
});

describe('item options', () => {
  const groups = dosa().addonGroups!;

  it('reports a group below its minimum or above its maximum', () => {
    expect(addonProblems(groups, new Set())).toEqual([
      { groupId: 'g-chutney', kind: 'min', limit: 1 },
    ]);
    expect(addonProblems(groups, new Set(['a-coconut']))).toEqual([]);
    expect(addonProblems(groups, new Set(['a-coconut', 'a-tomato', 'a-peanut']))).toEqual([
      { groupId: 'g-chutney', kind: 'max', limit: 2 },
    ]);
  });

  it('prices a unit from the variant plus add-ons', () => {
    const d = dosa();
    const family = d.variants!.find((v) => v.id === 'v-big');
    expect(unitPaise(d, family, new Set(['a-tomato', 'a-coconut']))).toBe(12000);
    expect(unitPaise(item(), undefined, new Set())).toBe(4000);
    expect(needsSheet(item())).toBe(false);
    expect(needsSheet(d)).toBe(true);
  });
});
