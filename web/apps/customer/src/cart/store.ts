import type { VegType } from '@rovo/api-client';
import { createPersistedStore, isObject } from '../lib/persisted';

/** Quote limits (QuoteRequest / QuoteLineInput): 50 lines, 1–20 of each. */
export const MAX_LINES = 50;
export const MAX_QTY = 20;
/** A cart left alone this long is dropped (doc 17 §4.3). */
export const CART_TTL_MS = 24 * 60 * 60 * 1000;

/**
 * One cart line. Names and the menu price are kept only to draw the cart before a quote comes
 * back; the server prices every line again and is the only authority (R12).
 */
export interface CartLine {
  key: string;
  itemId: string;
  variantId: string | null;
  addonIds: string[];
  qty: number;
  name: string;
  nameI18n?: Record<string, string>;
  vegType: VegType;
  variantName: string | null;
  addonNames: string[];
  /** Menu price of one unit with its variant and add-ons, in paise (preview only). */
  unitPaise: number;
}

export interface CartRestaurant {
  restaurantId: string;
  restaurantName: string;
  restaurantNameI18n?: Record<string, string>;
  city: string;
  menuVersion: number;
}

export interface Cart extends CartRestaurant {
  lines: CartLine[];
  updatedAt: number;
}

export const CART_STORAGE_KEY = 'rovo.cart.v1';

const str = (v: unknown): v is string => typeof v === 'string';

function parseLine(raw: unknown): CartLine | undefined {
  if (!isObject(raw) || !str(raw.itemId) || !str(raw.key) || !str(raw.name)) return undefined;
  const qty = Number(raw.qty);
  if (!Number.isInteger(qty) || qty < 1 || qty > MAX_QTY) return undefined;
  return {
    key: raw.key,
    itemId: raw.itemId,
    variantId: str(raw.variantId) ? raw.variantId : null,
    addonIds: Array.isArray(raw.addonIds) ? raw.addonIds.filter(str) : [],
    qty,
    name: raw.name,
    nameI18n: isObject(raw.nameI18n) ? (raw.nameI18n as Record<string, string>) : undefined,
    vegType: raw.vegType === 'VEG' || raw.vegType === 'EGG' ? raw.vegType : 'NON_VEG',
    variantName: str(raw.variantName) ? raw.variantName : null,
    addonNames: Array.isArray(raw.addonNames) ? raw.addonNames.filter(str) : [],
    unitPaise: Number.isInteger(raw.unitPaise) ? (raw.unitPaise as number) : 0,
  };
}

export function parseCart(raw: unknown, now = Date.now()): Cart | null | undefined {
  if (raw === null) return null;
  if (!isObject(raw) || !str(raw.restaurantId) || !Array.isArray(raw.lines)) return undefined;
  const updatedAt = typeof raw.updatedAt === 'number' ? raw.updatedAt : 0;
  if (now - updatedAt > CART_TTL_MS) return null;
  const lines = raw.lines
    .map(parseLine)
    .filter((l): l is CartLine => Boolean(l))
    .slice(0, MAX_LINES);
  if (lines.length === 0) return null;
  return {
    restaurantId: raw.restaurantId,
    restaurantName: str(raw.restaurantName) ? raw.restaurantName : '',
    restaurantNameI18n: isObject(raw.restaurantNameI18n)
      ? (raw.restaurantNameI18n as Record<string, string>)
      : undefined,
    city: str(raw.city) ? raw.city : 'city',
    menuVersion: typeof raw.menuVersion === 'number' ? raw.menuVersion : 0,
    lines,
    updatedAt,
  };
}

export const cartStore = createPersistedStore<Cart | null>(CART_STORAGE_KEY, null, (raw) =>
  parseCart(raw),
);

export const useCart = () => cartStore.use();

/** Lines with the same item, variant and add-ons merge into one (CUS-CART-002). */
export function lineKey(
  itemId: string,
  variantId: string | null,
  addonIds: readonly string[],
): string {
  return [itemId, variantId ?? '-', [...addonIds].sort().join('+')].join('|');
}

export type NewLine = Omit<CartLine, 'key' | 'qty'> & { qty?: number };

export type AddResult = 'added' | 'other-restaurant' | 'full';

/**
 * Adds a line to the cart. A cart holds one restaurant: an add from another one returns
 * `other-restaurant` and changes nothing, so the screen can ask before replacing.
 */
export function addToCart(
  r: CartRestaurant,
  line: NewLine,
  opts: { replace?: boolean } = {},
): AddResult {
  const current = cartStore.get();
  if (current && current.restaurantId !== r.restaurantId && !opts.replace)
    return 'other-restaurant';
  const base: Cart =
    current && current.restaurantId === r.restaurantId
      ? { ...current, ...r }
      : { ...r, lines: [], updatedAt: Date.now() };
  const key = lineKey(line.itemId, line.variantId, line.addonIds);
  const qty = line.qty ?? 1;
  const existing = base.lines.find((l) => l.key === key);
  let lines: CartLine[];
  if (existing) {
    lines = base.lines.map((l) =>
      l.key === key ? { ...l, qty: Math.min(MAX_QTY, l.qty + qty), unitPaise: line.unitPaise } : l,
    );
  } else {
    if (base.lines.length >= MAX_LINES) return 'full';
    lines = [
      ...base.lines,
      { ...line, key, qty: Math.min(MAX_QTY, qty), addonIds: [...line.addonIds].sort() },
    ];
  }
  cartStore.set({ ...base, lines, updatedAt: Date.now() });
  return 'added';
}

/** Sets a line's quantity; 0 removes it, and an empty cart is cleared. */
export function setLineQty(key: string, qty: number): void {
  const cart = cartStore.get();
  if (!cart) return;
  const lines =
    qty <= 0
      ? cart.lines.filter((l) => l.key !== key)
      : cart.lines.map((l) => (l.key === key ? { ...l, qty: Math.min(MAX_QTY, qty) } : l));
  if (lines.length === 0) cartStore.reset();
  else cartStore.set({ ...cart, lines, updatedAt: Date.now() });
}

export function clearCart(): void {
  cartStore.reset();
}

/** Records the menu version the cart was last checked against. */
export function markMenuVersion(version: number): void {
  const cart = cartStore.get();
  if (cart && cart.menuVersion !== version) cartStore.set({ ...cart, menuVersion: version });
}

export const cartCount = (cart: Cart | null): number =>
  cart?.lines.reduce((n, l) => n + l.qty, 0) ?? 0;

/** Menu-price total before a quote (preview only, never sent to the server). */
export const cartPreviewPaise = (cart: Cart | null): number =>
  cart?.lines.reduce((n, l) => n + l.unitPaise * l.qty, 0) ?? 0;
