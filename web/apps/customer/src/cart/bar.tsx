import { Link } from '@tanstack/react-router';
import { ShoppingBag } from 'lucide-react';
import { useTranslation } from '@rovo/i18n';
import { Money } from '@rovo/ui';
import { cartCount, cartPreviewPaise, useCart } from './store';

/** Sticky "View cart" bar above the tab bar on a restaurant page (CUS-CART-001). */
export function CartBar() {
  const { t } = useTranslation('customer');
  const cart = useCart();
  const count = cartCount(cart);
  if (!cart || count === 0) return null;
  return (
    <div className="sticky bottom-14 z-10 px-4 pb-3">
      <Link
        to="/cart"
        className="flex min-h-14 items-center gap-3 rounded-lg bg-primary px-4 text-on-primary shadow-sheet"
        data-testid="cart-bar"
      >
        <ShoppingBag aria-hidden className="size-6" />
        <span className="flex-1 font-semibold">
          {t('items.count', { ns: 'common', count })} · <Money value={cartPreviewPaise(cart)} />
        </span>
        <span className="font-semibold">{t('cart.view')}</span>
      </Link>
    </div>
  );
}
