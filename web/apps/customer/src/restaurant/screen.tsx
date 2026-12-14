import { useNavigate, useParams, useSearch } from '@tanstack/react-router';
import { Clock, Leaf, Minus, Plus } from 'lucide-react';
import { useMemo, useState } from 'react';
import type { MenuItem, RestaurantDetail } from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';
import {
  Badge,
  Button,
  Card,
  Dialog,
  EmptyState,
  IconButton,
  Money,
  Rating,
  Switch,
  VegMarker,
} from '@rovo/ui';
import { CartBar } from '../cart/bar';
import { addToCart, type CartRestaurant, type NewLine, setLineQty, useCart } from '../cart/store';
import { formatClock } from '../lib/format';
import { localName, secondaryName } from '../lib/names';
import { QueryState, Screen } from '../lib/screen';
import { useDeliveryLocation } from '../location/store';
import { useMenu, useRestaurant } from './api';
import { needsSheet } from './customise';
import { vegToFood } from './diet';
import { ItemSheet } from './item-sheet';

/** Restaurant page and menu (E17-S03). */
export function RestaurantScreen() {
  const { t, i18n } = useTranslation('customer');
  const lang = i18n.language ?? 'en';
  const navigate = useNavigate();
  const { city, restaurantId } = useParams({ from: '/layout/$city/r/$restaurantId' });
  const { item: itemParam } = useSearch({ from: '/layout/$city/r/$restaurantId' });
  const loc = useDeliveryLocation();
  const detail = useRestaurant(restaurantId, loc);
  const menu = useMenu(restaurantId);
  const cart = useCart();
  const [vegOnly, setVegOnly] = useState(false);
  const [sheetItem, setSheetItem] = useState<MenuItem | null>(null);
  const [repeatItem, setRepeatItem] = useState<MenuItem | null>(null);
  const [pending, setPending] = useState<NewLine | null>(null);

  const r = detail.data;
  const canOrder = r?.availability === 'OPEN';
  const categories = useMemo(
    () =>
      (menu.data?.categories ?? [])
        .map((c) => ({
          ...c,
          items: vegOnly ? c.items.filter((i) => i.vegType === 'VEG') : c.items,
        }))
        .filter((c) => c.items.length > 0),
    [menu.data, vegOnly],
  );

  // ?item= deep-links straight into an item's sheet (doc 17 §3.1).
  const deepLinked = useMemo(() => {
    if (!itemParam) return null;
    for (const c of menu.data?.categories ?? [])
      for (const i of c.items) if (i.id === itemParam) return i;
    return null;
  }, [itemParam, menu.data]);
  const openItem = sheetItem ?? (deepLinked?.isAvailable ? deepLinked : null);

  const back = () => void navigate({ to: '/' });

  if (detail.isPending || detail.isError || !r) {
    return (
      <Screen title={t('screens.restaurant.title')} testId="restaurant-screen" onBack={back}>
        <QueryState
          isPending={detail.isPending}
          error={detail.error}
          onRetry={() => void detail.refetch()}
        />
      </Screen>
    );
  }

  const ident: CartRestaurant = {
    restaurantId: r.id,
    restaurantName: r.name,
    restaurantNameI18n: r.nameI18n,
    city,
    menuVersion: menu.data?.menuVersion ?? 0,
  };

  function add(line: NewLine, replace = false) {
    const result = addToCart(ident, line, { replace });
    if (result === 'other-restaurant') {
      setPending(line);
      return;
    }
    setSheetItem(null);
    if (itemParam) void navigate({ to: '.', search: {}, replace: true });
  }

  function quickAdd(item: MenuItem) {
    if (!needsSheet(item)) {
      add({
        itemId: item.id,
        variantId: null,
        addonIds: [],
        name: item.name,
        nameI18n: item.nameI18n,
        vegType: item.vegType,
        variantName: null,
        addonNames: [],
        unitPaise: item.price.amountPaise,
      });
      return;
    }
    const inCart = cart?.restaurantId === r!.id && cart.lines.some((l) => l.itemId === item.id);
    if (inCart) setRepeatItem(item);
    else setSheetItem(item);
  }

  function repeatLast(item: MenuItem) {
    const last = [...(cart?.lines ?? [])].reverse().find((l) => l.itemId === item.id);
    if (last) setLineQty(last.key, last.qty + 1);
    setRepeatItem(null);
  }

  const cartHere = cart?.restaurantId === r.id ? cart : null;
  const otherName = cart ? localName(cart.restaurantName, cart.restaurantNameI18n, lang) : '';

  return (
    <Screen
      title={localName(r.name, r.nameI18n, lang)}
      testId="restaurant-screen"
      onBack={back}
      footer={cartHere ? <CartBar /> : undefined}
    >
      <Header r={r} />

      {r.dietType !== 'PURE_VEG' && (
        <Switch label={t('menu.vegOnly')} checked={vegOnly} onCheckedChange={setVegOnly} />
      )}

      {menu.isPending || menu.isError ? (
        <QueryState
          isPending={menu.isPending}
          error={menu.error}
          onRetry={() => void menu.refetch()}
        />
      ) : categories.length === 0 ? (
        <EmptyState title={t('menu.empty')} />
      ) : (
        categories.map((c) => (
          <section key={c.id} aria-labelledby={`cat-${c.id}`} data-testid={`menu-category-${c.id}`}>
            <h2 id={`cat-${c.id}`} className="mb-2 text-lg font-semibold">
              {localName(c.name, c.nameI18n, lang)}
            </h2>
            <ul className="flex flex-col divide-y divide-border-subtle rounded-lg border border-border-subtle bg-surface">
              {c.items.map((item) => (
                <MenuRow
                  key={item.id}
                  item={item}
                  canOrder={canOrder}
                  qtyInCart={
                    cartHere && !needsSheet(item)
                      ? (cartHere.lines.find((l) => l.itemId === item.id)?.qty ?? 0)
                      : 0
                  }
                  onAdd={() => quickAdd(item)}
                  onDecrease={() => {
                    const line = cartHere?.lines.find((l) => l.itemId === item.id);
                    if (line) setLineQty(line.key, line.qty - 1);
                  }}
                />
              ))}
            </ul>
          </section>
        ))
      )}

      <p className="text-sm text-fg-muted" data-testid="gst-note">
        {t('menu.gstNote')}
      </p>

      {openItem && (
        <ItemSheet
          key={openItem.id}
          item={openItem}
          open
          canOrder={canOrder}
          onOpenChange={(o) => {
            if (o) return;
            setSheetItem(null);
            if (itemParam) void navigate({ to: '.', search: {}, replace: true });
          }}
          onAdd={(line) => add(line)}
        />
      )}

      <Dialog
        open={Boolean(repeatItem)}
        onOpenChange={(o) => !o && setRepeatItem(null)}
        title={t('menu.repeatTitle')}
        description={repeatItem ? localName(repeatItem.name, repeatItem.nameI18n, lang) : undefined}
        footer={
          <>
            <Button
              variant="secondary"
              onClick={() => {
                const item = repeatItem;
                setRepeatItem(null);
                setSheetItem(item);
              }}
            >
              {t('menu.chooseNew')}
            </Button>
            <Button onClick={() => repeatItem && repeatLast(repeatItem)} data-testid="repeat-last">
              {t('menu.repeatLast')}
            </Button>
          </>
        }
      />

      <Dialog
        open={Boolean(pending)}
        onOpenChange={(o) => !o && setPending(null)}
        title={t('cart.replaceTitle')}
        description={t('cart.replaceBody', {
          current: otherName,
          next: localName(r.name, r.nameI18n, lang),
        })}
        footer={
          <>
            <Button variant="secondary" onClick={() => setPending(null)}>
              {t('actions.cancel', { ns: 'common' })}
            </Button>
            <Button
              data-testid="replace-cart"
              onClick={() => {
                const line = pending;
                setPending(null);
                if (line) add(line, true);
              }}
            >
              {t('cart.replace')}
            </Button>
          </>
        }
      />
    </Screen>
  );
}

function Header({ r }: { r: RestaurantDetail }) {
  const { t, i18n } = useTranslation('customer');
  const lang = i18n.language ?? 'en';
  const other = secondaryName(r.name, r.nameI18n, lang);
  const count = r.rating?.count ?? 0;
  return (
    <Card
      as="section"
      aria-label={t('menu.about')}
      className="flex flex-col gap-2"
      data-testid="restaurant-header"
    >
      {r.cover && (
        <img
          src={r.cover.url}
          alt=""
          className="-mx-4 -mt-4 mb-1 h-36 w-[calc(100%+2rem)] max-w-none rounded-t-lg object-cover"
        />
      )}
      {other && (
        <p className="text-fg-muted" lang={lang.startsWith('te') ? 'en' : 'te'}>
          {other}
        </p>
      )}
      {(r.cuisines ?? []).length > 0 && (
        <p className="text-sm text-fg-muted">{r.cuisines?.join(', ')}</p>
      )}
      <div className="flex flex-wrap items-center gap-2 text-sm">
        {typeof r.rating?.avg === 'number' && count >= 5 ? (
          <Rating value={r.rating.avg} count={count} size={14} />
        ) : (
          <Rating value={0} isNew />
        )}
        {r.dietType === 'PURE_VEG' && (
          <Badge tone="success" icon={<Leaf aria-hidden className="size-3.5" />}>
            {t('discovery.pureVeg')}
          </Badge>
        )}
      </div>
      {r.availability === 'OPEN' ? (
        <p className="flex flex-wrap items-center gap-x-3 text-sm">
          {r.eta && (
            <span className="inline-flex items-center gap-1">
              <Clock aria-hidden className="size-4" />
              {t('discovery.eta', { min: r.eta.minMinutes, max: r.eta.maxMinutes })}
            </span>
          )}
          {r.deliveryFee && (
            <span>
              {t('discovery.deliveryFee')} <Money value={r.deliveryFee} />
            </span>
          )}
        </p>
      ) : (
        <p
          role="status"
          className="font-semibold text-warning"
          data-testid="restaurant-unavailable"
        >
          {r.availability === 'CLOSED' && r.opensAt
            ? t('discovery.closedOpensAt', { time: formatClock(r.opensAt, lang) })
            : t(`discovery.availability.${r.availability}`)}
          <span className="block text-sm font-normal text-fg-muted">{t('menu.browseOnly')}</span>
        </p>
      )}
      {r.fssaiLicenseNo && (
        <p className="text-sm text-fg-muted" data-testid="fssai">
          {t('menu.fssai', { number: r.fssaiLicenseNo })}
        </p>
      )}
    </Card>
  );
}

function MenuRow({
  item,
  canOrder,
  qtyInCart,
  onAdd,
  onDecrease,
}: {
  item: MenuItem;
  canOrder: boolean;
  qtyInCart: number;
  onAdd: () => void;
  onDecrease: () => void;
}) {
  const { t, i18n } = useTranslation('customer');
  const lang = i18n.language ?? 'en';
  const name = localName(item.name, item.nameI18n, lang);
  const out = !item.isAvailable;
  const custom = needsSheet(item);
  return (
    <li className="flex gap-3 p-4" data-testid={`menu-item-${item.id}`}>
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        <span className="flex items-center gap-2">
          <VegMarker type={vegToFood(item.vegType)} />
          {item.isRecommended && <Badge tone="brand">{t('menu.recommended')}</Badge>}
        </span>
        <h3 className="font-semibold">{name}</h3>
        <Money value={item.price} className="text-fg" />
        {item.description && (
          <p className="line-clamp-2 text-sm text-fg-muted">
            {localName(item.description, item.descriptionI18n, lang)}
          </p>
        )}
        {custom && !out && <p className="text-sm text-fg-muted">{t('menu.customisable')}</p>}
      </div>
      <div className="flex w-28 shrink-0 flex-col items-center gap-2">
        {item.image && (
          <img
            src={item.image.url}
            alt=""
            loading="lazy"
            decoding="async"
            width={112}
            height={96}
            className={`h-24 w-28 rounded-md object-cover ${out ? 'grayscale' : ''}`}
          />
        )}
        {out ? (
          <span className="text-sm font-semibold text-fg-muted" data-testid="item-out-of-stock">
            {t('menu.outOfStock')}
          </span>
        ) : qtyInCart > 0 ? (
          <div
            className="flex items-center gap-1 rounded-md border border-primary"
            role="group"
            aria-label={t('menu.quantityOf', { name })}
          >
            <IconButton label={t('menu.decrease')} onClick={onDecrease} className="size-11">
              <Minus />
            </IconButton>
            <span className="w-5 text-center font-semibold tabular-nums" aria-live="polite">
              {qtyInCart}
            </span>
            <IconButton
              label={t('menu.increase')}
              onClick={onAdd}
              className="size-11"
              disabled={!canOrder}
            >
              <Plus />
            </IconButton>
          </div>
        ) : (
          <Button
            variant="secondary"
            size="sm"
            onClick={onAdd}
            disabled={!canOrder}
            aria-label={t('menu.addItem', { name })}
            data-testid={`add-${item.id}`}
          >
            {t('menu.add')}
          </Button>
        )}
      </div>
    </li>
  );
}
