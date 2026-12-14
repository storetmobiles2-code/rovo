import { Minus, Plus } from 'lucide-react';
import { useMemo, useState } from 'react';
import type { MenuItem } from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';
import {
  Badge,
  BottomSheet,
  Button,
  Checkbox,
  IconButton,
  Money,
  RadioGroup,
  VegMarker,
} from '@rovo/ui';
import { MAX_QTY, type NewLine } from '../cart/store';
import { useLocalName } from '../lib/names';
import { addonProblems, defaultVariant, unitPaise } from './customise';
import { vegToFood } from './diet';

export interface ItemSheetProps {
  item: MenuItem;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Adding is off while the restaurant cannot take orders. */
  canOrder: boolean;
  onAdd: (line: NewLine) => void;
}

/** Item sheet: variant (required), add-on groups with min/max, quantity (E17-S03). */
export function ItemSheet({ item, open, onOpenChange, canOrder, onAdd }: ItemSheetProps) {
  const { t } = useTranslation('customer');
  const localName = useLocalName();
  const [variantId, setVariantId] = useState<string | undefined>(() => defaultVariant(item)?.id);
  const [picked, setPicked] = useState<Set<string>>(() => new Set());
  const [qty, setQty] = useState(1);
  const groups = useMemo(() => item.addonGroups ?? [], [item.addonGroups]);
  const variants = item.variants ?? [];
  const variant = variants.find((v) => v.id === variantId);
  const problems = useMemo(() => addonProblems(groups, picked), [groups, picked]);
  const variantMissing = variants.length > 0 && !variant;
  const valid = !variantMissing && problems.length === 0;
  const unit = unitPaise(item, variant, picked);

  function toggle(groupId: string, addonId: string, on: boolean) {
    setPicked((prev) => {
      const next = new Set(prev);
      const group = groups.find((g) => g.id === groupId);
      if (on && group?.maxSelect === 1) for (const a of group.addons) next.delete(a.id);
      if (on) next.add(addonId);
      else next.delete(addonId);
      return next;
    });
  }

  function add() {
    if (!valid) return;
    const addons = groups.flatMap((g) => g.addons).filter((a) => picked.has(a.id));
    onAdd({
      itemId: item.id,
      variantId: variant?.id ?? null,
      addonIds: addons.map((a) => a.id),
      name: item.name,
      nameI18n: item.nameI18n,
      vegType: item.vegType,
      variantName: variant ? localName(variant.name, variant.nameI18n) : null,
      addonNames: addons.map((a) => localName(a.name, a.nameI18n)),
      unitPaise: unit,
      qty,
    });
  }

  return (
    <BottomSheet
      open={open}
      onOpenChange={onOpenChange}
      title={
        <span className="flex items-center gap-2">
          <VegMarker type={vegToFood(item.vegType)} />
          {localName(item.name, item.nameI18n)}
        </span>
      }
      description={item.description ? localName(item.description, item.descriptionI18n) : undefined}
      footer={
        <div className="flex w-full items-center gap-3 pb-1">
          <div className="flex items-center gap-1" role="group" aria-label={t('menu.quantity')}>
            <IconButton
              label={t('menu.decrease')}
              onClick={() => setQty((q) => Math.max(1, q - 1))}
              disabled={qty <= 1}
            >
              <Minus />
            </IconButton>
            <span className="w-6 text-center font-semibold tabular-nums" aria-live="polite">
              {qty}
            </span>
            <IconButton
              label={t('menu.increase')}
              onClick={() => setQty((q) => Math.min(MAX_QTY, q + 1))}
              disabled={qty >= MAX_QTY}
            >
              <Plus />
            </IconButton>
          </div>
          <Button
            className="flex-1"
            size="lg"
            disabled={!valid || !canOrder}
            onClick={add}
            data-testid="item-sheet-add"
          >
            {t('menu.addForPrice')} <Money value={unit * qty} />
          </Button>
        </div>
      }
    >
      <div className="flex flex-col gap-5" data-testid="item-sheet">
        {variants.length > 0 && (
          <RadioGroup
            label={
              <span className="flex items-center gap-2">
                {t('menu.chooseOne')} <Badge tone="info">{t('menu.required')}</Badge>
              </span>
            }
            value={variantId}
            onValueChange={setVariantId}
            options={variants.map((v) => ({
              value: v.id,
              disabled: v.isAvailable === false,
              label: (
                <span className="flex flex-1 items-center justify-between gap-3">
                  <span>{localName(v.name, v.nameI18n)}</span>
                  {v.isAvailable === false ? (
                    <span className="text-sm text-fg-muted">{t('menu.outOfStock')}</span>
                  ) : (
                    <Money value={v.price} />
                  )}
                </span>
              ),
            }))}
          />
        )}

        {groups.map((g) => {
          const problem = problems.find((p) => p.groupId === g.id);
          const count = g.addons.filter((a) => picked.has(a.id)).length;
          const atMax = count >= g.maxSelect && g.maxSelect > 1;
          return (
            <fieldset
              key={g.id}
              className="flex flex-col gap-1"
              data-testid={`addon-group-${g.id}`}
            >
              <legend className="mb-1 font-semibold">
                {localName(g.name, g.nameI18n)}
                <span className="ms-2 text-sm font-normal text-fg-muted">
                  {g.minSelect > 0
                    ? t('menu.pickRange', { min: g.minSelect, max: g.maxSelect })
                    : t('menu.pickUpTo', { max: g.maxSelect })}
                </span>
              </legend>
              {g.addons.map((a) => {
                const on = picked.has(a.id);
                return (
                  <Checkbox
                    key={a.id}
                    checked={on}
                    disabled={a.isAvailable === false || (!on && atMax)}
                    onCheckedChange={(v) => toggle(g.id, a.id, v)}
                    label={
                      <span className="flex flex-1 items-center gap-2">
                        <VegMarker type={vegToFood(a.vegType)} size={14} />
                        <span className="flex-1">{localName(a.name, a.nameI18n)}</span>
                        {a.isAvailable === false ? (
                          <span className="text-sm text-fg-muted">{t('menu.outOfStock')}</span>
                        ) : a.price.amountPaise > 0 ? (
                          <span>
                            + <Money value={a.price} />
                          </span>
                        ) : null}
                      </span>
                    }
                  />
                );
              })}
              {problem && count > 0 && problem.kind === 'max' && (
                <p className="text-sm text-danger">{t('menu.tooMany', { count: problem.limit })}</p>
              )}
              {problem?.kind === 'min' && (
                <p className="text-sm text-fg-muted" data-testid={`addon-group-${g.id}-min`}>
                  {t('menu.pickAtLeast', { count: problem.limit })}
                </p>
              )}
            </fieldset>
          );
        })}
      </div>
    </BottomSheet>
  );
}
