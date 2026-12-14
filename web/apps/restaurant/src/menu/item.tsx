import { useNavigate } from '@tanstack/react-router';
import { type FormEvent, useState } from 'react';
import type {
  MenuCategory,
  MenuItem,
  PartnerMenu,
  PartnerRestaurant,
  VegType,
} from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';
import { Button, Checkbox, Field, Input, inputClass, RadioGroup, toast } from '@rovo/ui';
import { paiseToRupeesString, rupeesToPaise } from '@rovo/utils';
import { Protected } from '../guard';
import { errorMessage, fieldMessages } from '../lib/errors';
import { QueryState, Screen } from '../lib/screen';
import { WithOutlet } from '../outlet/current';
import { canEditMenu } from '../outlet/rules';
import { findItem, useMenu, useSaveItem } from './api';

/** Add or edit one item (name, price, food type). Photos and Telugu names come later. */
export function MenuItemScreen({ itemId }: { itemId?: string }) {
  const { t } = useTranslation('restaurant');
  const navigate = useNavigate();
  return (
    <Protected>
      <Screen
        title={itemId ? t('menu.item.editTitle') : t('menu.item.newTitle')}
        testId={itemId ? 'menu-item-screen' : 'menu-item-new-screen'}
        onBack={() => void navigate({ to: '/menu' })}
      >
        <WithOutlet>{(outlet) => <ItemLoader outlet={outlet} itemId={itemId} />}</WithOutlet>
      </Screen>
    </Protected>
  );
}

function ItemLoader({ outlet, itemId }: { outlet: PartnerRestaurant; itemId?: string }) {
  const { t } = useTranslation('restaurant');
  const menu = useMenu(outlet.id);
  if (!menu.data)
    return (
      <QueryState
        isPending={menu.isPending}
        error={menu.error}
        onRetry={() => void menu.refetch()}
      />
    );
  if (!canEditMenu(outlet)) return <p role="status">{t('outlet.ownerOnly')}</p>;
  const found = itemId ? findItem(menu.data, itemId) : undefined;
  if (itemId && !found) return <p role="status">{t('menu.item.notFound')}</p>;
  return (
    <ItemForm
      key={found?.item.version ?? 'new'}
      outlet={outlet}
      menu={menu.data}
      item={found?.item}
      category={found?.category}
    />
  );
}

interface FormState {
  name: string;
  description: string;
  categoryId: string;
  vegType: VegType | '';
  price: string;
  packaging: string;
  isRecommended: boolean;
}

function ItemForm({
  outlet,
  menu,
  item,
  category,
}: {
  outlet: PartnerRestaurant;
  menu: PartnerMenu;
  item?: MenuItem;
  category?: MenuCategory;
}) {
  const { t } = useTranslation('restaurant');
  const navigate = useNavigate();
  const save = useSaveItem(outlet.id, item);
  const pureVeg = outlet.dietType === 'PURE_VEG';
  const [form, setForm] = useState<FormState>(() => ({
    name: item?.name ?? '',
    description: item?.description ?? '',
    categoryId: category?.id ?? menu.categories[0]?.id ?? '',
    vegType: item?.vegType ?? (pureVeg ? 'VEG' : ''),
    price: item ? paiseToRupeesString(item.price.amountPaise) : '',
    packaging:
      item?.packaging && item.packaging.amountPaise > 0
        ? paiseToRupeesString(item.packaging.amountPaise)
        : '',
    isRecommended: item?.isRecommended ?? false,
  }));
  const [clientErrors, setClientErrors] = useState<Partial<Record<keyof FormState, string>>>({});
  const set = <K extends keyof FormState>(k: K, v: FormState[K]) => {
    setForm((f) => ({ ...f, [k]: v }));
    setClientErrors((e) => ({ ...e, [k]: undefined }));
  };

  const server: Partial<Record<keyof FormState, string>> = {};
  for (const [field, message] of Object.entries(fieldMessages(save.error, t, 'menu.fieldErrors'))) {
    const key = (
      field.startsWith('price') ? 'price' : field.startsWith('packaging') ? 'packaging' : field
    ) as keyof FormState;
    server[key] ??= message;
  }
  const errors = {
    ...server,
    ...Object.fromEntries(Object.entries(clientErrors).filter(([, v]) => v)),
  };
  const generalError =
    save.error && Object.keys(server).length === 0 ? errorMessage(save.error, t) : null;

  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    const price = rupeesToPaise(form.price);
    const packaging = form.packaging ? rupeesToPaise(form.packaging) : 0;
    const next: typeof clientErrors = {};
    if (!form.name.trim()) next.name = t('menu.fieldErrors.REQUIRED');
    if (!form.categoryId) next.categoryId = t('menu.fieldErrors.REQUIRED');
    if (!form.vegType) next.vegType = t('menu.fieldErrors.REQUIRED');
    if (!form.price) next.price = t('menu.fieldErrors.REQUIRED');
    else if (price === null || price <= 0) next.price = t('menu.item.invalidPrice');
    if (packaging === null) next.packaging = t('menu.item.invalidPrice');
    setClientErrors(next);
    if (Object.keys(next).length > 0) {
      requestAnimationFrame(() =>
        document.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus(),
      );
      return;
    }
    save.mutate(
      {
        categoryId: form.categoryId,
        name: form.name.trim(),
        description: form.description.trim() || null,
        vegType: form.vegType as VegType,
        price: { amountPaise: price!, currency: 'INR' },
        packaging: { amountPaise: packaging ?? 0, currency: 'INR' },
        isRecommended: form.isRecommended,
      },
      {
        onSuccess: () => {
          toast({ title: item ? t('menu.item.saved') : t('menu.item.created'), tone: 'success' });
          void navigate({ to: '/menu' });
        },
      },
    );
  };

  return (
    <form noValidate onSubmit={onSubmit} className="flex flex-col gap-5">
      {generalError && (
        <p role="alert" className="rounded-md bg-danger-bg p-3 font-medium text-danger">
          {generalError}
        </p>
      )}
      <Input
        label={t('menu.item.name')}
        error={errors.name}
        value={form.name}
        maxLength={80}
        onChange={(e) => set('name', e.target.value)}
        required
      />
      <Field label={t('menu.item.description')} error={errors.description}>
        {(field) => (
          <textarea
            {...field}
            className={`${inputClass} min-h-24 py-2`}
            maxLength={300}
            value={form.description}
            onChange={(e) => set('description', e.target.value)}
          />
        )}
      </Field>
      <Field label={t('menu.item.category')} error={errors.categoryId}>
        {(field) => (
          <select
            {...field}
            className={inputClass}
            value={form.categoryId}
            onChange={(e) => set('categoryId', e.target.value)}
          >
            {menu.categories.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </select>
        )}
      </Field>
      <div className="flex flex-col gap-1">
        <RadioGroup
          label={t('menu.item.vegType')}
          value={form.vegType || undefined}
          onValueChange={(v) => set('vegType', v as VegType)}
          orientation="horizontal"
          options={(['VEG', 'NON_VEG', 'EGG'] as const).map((v) => ({
            value: v,
            label: t(`menu.item.veg.${v}`),
            disabled: pureVeg && v !== 'VEG',
          }))}
        />
        {errors.vegType && (
          <p role="alert" className="text-sm font-medium text-danger">
            {errors.vegType}
          </p>
        )}
      </div>
      <Input
        label={t('menu.item.price')}
        error={errors.price}
        value={form.price}
        inputMode="decimal"
        onChange={(e) => set('price', e.target.value)}
        required
      />
      <Input
        label={t('menu.item.packaging')}
        error={errors.packaging}
        value={form.packaging}
        inputMode="decimal"
        onChange={(e) => set('packaging', e.target.value)}
      />
      <Checkbox
        label={t('menu.item.recommended')}
        checked={form.isRecommended}
        onCheckedChange={(v) => set('isRecommended', v)}
      />
      <Button type="submit" size="lg" loading={save.isPending}>
        {t('menu.item.save')}
      </Button>
    </form>
  );
}
