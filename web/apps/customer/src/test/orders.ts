import type { Order, OrderSummary } from '@rovo/api-client';
import { inr, item, R1 } from './render';

export const ORDER_ID = '0193a000-0000-7000-8000-0000000000e1';

/** A cash-on-delivery order as the server returns it, just placed. */
export function order(over: Partial<Order> = {}): Order {
  return {
    id: ORDER_ID,
    code: 'RV-7Q2K9',
    status: 'PLACED',
    paymentMethod: 'COD',
    paymentStatus: 'COD_DUE',
    createdAt: '2026-12-15T08:00:00Z',
    total: inr(11400),
    restaurant: { id: R1, name: 'Sri Sai Tiffins', nameI18n: { te: 'శ్రీ సాయి టిఫిన్స్' } },
    version: 1,
    items: [
      {
        lineNo: 1,
        menuItemId: item().id,
        variantId: null,
        name: 'Idli (2 pcs)',
        vegType: 'VEG',
        quantity: 2,
        unitPrice: inr(4000),
        lineTotal: inr(8000),
        available: true,
        addons: [],
      },
    ],
    bill: {
      lines: [
        { component: 'ITEM_TOTAL', label: 'Item total', amount: inr(8000), isIncluded: false },
        { component: 'DELIVERY_FEE', label: 'Delivery fee', amount: inr(3000), isIncluded: false },
        { component: 'TAX', label: 'GST', amount: inr(400), isIncluded: false },
      ],
      payable: inr(11400),
    },
    deliveryAddress: { houseNo: '4-1-12', landmark: 'Near Hanuman temple', pinCode: '509001' },
    deliveryInstructions: 'Ring the bell twice',
    customerNote: null,
    etaAt: '2026-12-15T08:40:00Z',
    timeline: [{ at: '2026-12-15T08:00:00Z', status: 'PLACED' }],
    cancellable: {
      allowed: true,
      freeUntil: null,
      reasonCodes: [
        'CUSTOMER_CHANGED_MIND',
        'CUSTOMER_ORDERED_BY_MISTAKE',
        'CUSTOMER_WRONG_ADDRESS',
        'CUSTOMER_TAKING_TOO_LONG',
        'CUSTOMER_OTHER',
      ],
    },
    cancelReasonCode: null,
    placedVia: 'CUSTOMER_APP',
    prepTimeMinutes: null,
    ...over,
  };
}

export function summary(o: Order = order()): OrderSummary {
  const { id, code, status, paymentMethod, createdAt, total, restaurant } = o;
  return { id, code, status, paymentMethod, createdAt, total, restaurant };
}
