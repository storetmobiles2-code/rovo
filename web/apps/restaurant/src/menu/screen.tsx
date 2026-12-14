import { Link } from '@tanstack/react-router';
import { Pencil, Plus, Trash2, UtensilsCrossed } from 'lucide-react';
import { type FormEvent, useState } from 'react';
import type { MenuItem, PartnerRestaurant, VegType } from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';
import {
  Button,
  Card,
  Dialog,
  EmptyState,
  IconButton,
  Input,
  Money,
  Switch,
  toast,
  VegMarker,
} from '@rovo/ui';
import { Protected } from '../guard';
import { errorMessage, fieldMessages } from '../lib/errors';
import { QueryState, Screen } from '../lib/screen';
import { WithOutlet } from '../outlet/current';
import { canEditMenu } from '../outlet/rules';
import { useCreateCategory, useDeleteItem, useMenu, useSetAvailability } from './api';

const VEG_MARK: Record<VegType, 'veg' | 'nonveg' | 'egg'> = {
  VEG: 'veg',
  NON_VEG: 'nonveg',
  EGG: 'egg',
};

/** The outlet's menu by category: stock switches for everyone, editing for owners and editors. */
export function MenuScreen() {
  const { t } = useTranslation('restaurant');
  return (
    <Protected>
      <Screen title={t('screens.menu.title')} testId="menu-screen">
        <WithOutlet>{(outlet) => <MenuBody outlet={outlet} />}</WithOutlet>
      </Screen>
    </Protected>
  );
}

function MenuBody({ outlet }: { outlet: PartnerRestaurant }) {
  const { t } = useTranslation('restaurant');
  const menu = useMenu(outlet.id);
  const stock = useSetAvailability(outlet.id);
  const remove = useDeleteItem(outlet.id);
  const [adding, setAdding] = useState(false);
  const [deleting, setDeleting] = useState<MenuItem | null>(null);
  const editor = canEditMenu(outlet);
  if (!menu.data)
    return (
      <QueryState
        isPending={menu.isPending}
        error={menu.error}
        onRetry={() => void menu.refetch()}
      />
    );
  const categories = menu.data.categories;
  const itemCount = categories.reduce((n, c) => n + c.items.length, 0);

  return (
    <>
      {editor && (
        <div className="flex flex-wrap gap-2">
          <Button
            variant="secondary"
            leadingIcon={<Plus aria-hidden />}
            onClick={() => setAdding(true)}
          >
            {t('menu.addCategory')}
          </Button>
          {categories.length > 0 && (
            <Button asChild leadingIcon={<Plus aria-hidden />}>
              <Link to="/menu/items/new">{t('menu.addItem')}</Link>
            </Button>
          )}
        </div>
      )}
      {stock.error && (
        <p role="alert" className="rounded-md bg-danger-bg p-3 font-medium text-danger">
          {errorMessage(stock.error, t)}
        </p>
      )}
      {itemCount === 0 && (
        <EmptyState
          icon={<UtensilsCrossed />}
          title={t('menu.emptyTitle')}
          description={t('menu.emptyBody')}
        />
      )}
      {categories.map((category) => (
        <Card
          as="section"
          key={category.id}
          aria-labelledby={`cat-${category.id}`}
          className="flex flex-col gap-2"
        >
          <h2 id={`cat-${category.id}`} className="text-lg font-semibold text-fg">
            {category.name}
          </h2>
          {category.items.length === 0 ? (
            <p className="text-sm text-fg-muted">{t('menu.noItemsInCategory')}</p>
          ) : (
            <ul className="flex flex-col divide-y divide-border-subtle">
              {category.items.map((item) => (
                <li key={item.id} className="flex flex-col gap-2 py-3">
                  <div className="flex items-start gap-2">
                    <VegMarker type={VEG_MARK[item.vegType]} className="mt-1" />
                    <div className="flex flex-1 flex-col">
                      <span className="font-semibold text-fg">{item.name}</span>
                      <Money value={item.price} className="text-fg" />
                    </div>
                    {editor && (
                      <>
                        <Link
                          to="/menu/items/$itemId"
                          params={{ itemId: item.id }}
                          aria-label={t('menu.editItem', { name: item.name })}
                          title={t('menu.editItem', { name: item.name })}
                          className="inline-flex size-12 shrink-0 items-center justify-center rounded-full text-fg hover:bg-surface-muted [&_svg]:size-6"
                        >
                          <Pencil aria-hidden />
                        </Link>
                        <IconButton
                          label={t('menu.deleteItem', { name: item.name })}
                          onClick={() => setDeleting(item)}
                        >
                          <Trash2 />
                        </IconButton>
                      </>
                    )}
                  </div>
                  <Switch
                    label={t('menu.inStock', { name: item.name })}
                    description={item.isAvailable ? undefined : t('menu.outOfStock')}
                    checked={item.isAvailable}
                    onCheckedChange={(isAvailable) => stock.mutate({ id: item.id, isAvailable })}
                  />
                </li>
              ))}
            </ul>
          )}
        </Card>
      ))}
      {adding && <AddCategoryDialog restaurantId={outlet.id} onClose={() => setAdding(false)} />}
      {deleting && (
        <Dialog
          open
          onOpenChange={(open) => {
            if (!open) setDeleting(null);
          }}
          title={t('menu.deleteTitle', { name: deleting.name })}
          description={t('menu.deleteBody')}
          footer={
            <>
              <Button variant="secondary" onClick={() => setDeleting(null)}>
                {t('common:actions.cancel')}
              </Button>
              <Button
                variant="danger"
                loading={remove.isPending}
                onClick={() =>
                  remove.mutate(deleting.id, {
                    onSuccess: () => {
                      setDeleting(null);
                      toast({ title: t('menu.deleted'), tone: 'success' });
                    },
                  })
                }
              >
                {t('menu.deleteItem', { name: deleting.name })}
              </Button>
            </>
          }
        >
          {remove.error && (
            <p role="alert" className="font-medium text-danger">
              {errorMessage(remove.error, t)}
            </p>
          )}
        </Dialog>
      )}
    </>
  );
}

function AddCategoryDialog({
  restaurantId,
  onClose,
}: {
  restaurantId: string;
  onClose: () => void;
}) {
  const { t } = useTranslation('restaurant');
  const create = useCreateCategory(restaurantId);
  const [name, setName] = useState('');
  const [required, setRequired] = useState(false);
  const serverError =
    fieldMessages(create.error, t, 'menu.fieldErrors').name ??
    (create.error ? errorMessage(create.error, t) : undefined);
  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!name.trim()) return setRequired(true);
    create.mutate(name.trim(), {
      onSuccess: () => {
        toast({ title: t('menu.categoryCreated'), tone: 'success' });
        onClose();
      },
    });
  };
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('menu.addCategory')}
    >
      <form noValidate onSubmit={onSubmit} className="flex flex-col gap-4">
        <Input
          label={t('menu.categoryName')}
          hint={t('menu.categoryNameHint')}
          error={required ? t('menu.fieldErrors.REQUIRED') : serverError}
          value={name}
          maxLength={60}
          onChange={(e) => {
            setName(e.target.value);
            setRequired(false);
          }}
        />
        <div className="flex flex-wrap justify-end gap-2">
          <Button type="button" variant="secondary" onClick={onClose}>
            {t('common:actions.cancel')}
          </Button>
          <Button type="submit" loading={create.isPending}>
            {t('menu.addCategory')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
