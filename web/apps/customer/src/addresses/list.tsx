import { useNavigate, useSearch } from '@tanstack/react-router';
import { Home, MapPin, Plus } from 'lucide-react';
import { useState } from 'react';
import type { Address } from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';
import { Badge, Button, Card, Dialog, EmptyState } from '@rovo/ui';
import { safeRedirect } from '@rovo/utils';
import { Protected } from '../guard';
import { QueryState, Screen } from '../lib/screen';
import { addressLine, deliveryAddress, MAX_ADDRESSES, useAddresses, useDeleteAddress } from './api';
import { useAddressLabel } from './label';
import { pickedAddressStore, usePickedAddressId } from './store';

/** Saved addresses (CUS-ADDR-004): pick one for delivery, add, edit or delete. */
export function AddressesScreen() {
  return (
    <Protected>
      <AddressesBody />
    </Protected>
  );
}

function AddressesBody() {
  const { t } = useTranslation('customer');
  const navigate = useNavigate();
  const { redirect } = useSearch({ from: '/account/addresses' });
  const addresses = useAddresses();
  const picked = usePickedAddressId();
  const remove = useDeleteAddress();
  const labelOf = useAddressLabel();
  const [confirm, setConfirm] = useState<Address | null>(null);
  const list = addresses.data ?? [];
  const current = deliveryAddress(list, picked);
  const full = list.length >= MAX_ADDRESSES;

  const back = () => void navigate({ to: safeRedirect(redirect, '/account') });
  const pick = (a: Address) => {
    pickedAddressStore.set(a.id);
    if (redirect) back();
  };

  return (
    <Screen title={t('screens.addresses.title')} testId="addresses-screen" onBack={back}>
      {addresses.isPending || addresses.isError ? (
        <QueryState
          isPending={addresses.isPending}
          error={addresses.error}
          onRetry={() => void addresses.refetch()}
        />
      ) : list.length === 0 ? (
        <EmptyState
          icon={<Home aria-hidden />}
          title={t('addresses.emptyTitle')}
          description={t('addresses.emptyBody')}
        />
      ) : (
        <ul className="flex flex-col gap-3" data-testid="addresses-list">
          {list.map((a) => (
            <li key={a.id}>
              <Card className="flex flex-col gap-2" data-testid={`address-${a.id}`}>
                <div className="flex items-center gap-2">
                  <MapPin aria-hidden className="size-5 shrink-0 text-fg-muted" />
                  <h2 className="flex-1 font-semibold">{labelOf(a)}</h2>
                  {a.isDefault && <Badge tone="info">{t('addresses.default')}</Badge>}
                </div>
                <p className="text-sm text-fg-muted">{addressLine(a)}</p>
                <div className="flex flex-wrap gap-2">
                  {current?.id === a.id ? (
                    <Badge tone="success">{t('addresses.deliveringHere')}</Badge>
                  ) : (
                    <Button size="sm" onClick={() => pick(a)}>
                      {t('addresses.deliverHere')}
                    </Button>
                  )}
                  <Button
                    size="sm"
                    variant="secondary"
                    onClick={() =>
                      void navigate({
                        to: '/account/addresses/$addressId',
                        params: { addressId: a.id },
                        search: { redirect },
                      })
                    }
                    aria-label={t('addresses.editNamed', { name: labelOf(a) })}
                  >
                    {t('addresses.edit')}
                  </Button>
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={() => setConfirm(a)}
                    aria-label={t('addresses.deleteNamed', { name: labelOf(a) })}
                  >
                    {t('addresses.delete')}
                  </Button>
                </div>
              </Card>
            </li>
          ))}
        </ul>
      )}

      {!addresses.isPending && (
        <div className="flex flex-col gap-1">
          <Button
            leadingIcon={<Plus aria-hidden className="size-5" />}
            disabled={full}
            onClick={() => void navigate({ to: '/account/addresses/new', search: { redirect } })}
            data-testid="address-add"
          >
            {t('addresses.add')}
          </Button>
          {full && <p className="text-sm text-fg-muted">{t('addresses.full')}</p>}
        </div>
      )}

      <Dialog
        open={Boolean(confirm)}
        onOpenChange={(open) => !open && setConfirm(null)}
        title={t('addresses.deleteTitle')}
        description={confirm ? addressLine(confirm) : undefined}
        footer={
          <>
            <Button variant="secondary" onClick={() => setConfirm(null)}>
              {t('actions.cancel', { ns: 'common' })}
            </Button>
            <Button
              variant="danger"
              loading={remove.isPending}
              onClick={() =>
                confirm &&
                remove.mutate(confirm.id, {
                  onSuccess: () => {
                    if (pickedAddressStore.get() === confirm.id) pickedAddressStore.set(null);
                    setConfirm(null);
                  },
                })
              }
              data-testid="address-delete-confirm"
            >
              {t('addresses.delete')}
            </Button>
          </>
        }
      >
        {remove.isError && (
          <p role="alert" className="text-sm text-danger">
            {t([`errors:${remove.error.code}`, 'errors:generic'])}
          </p>
        )}
      </Dialog>
    </Screen>
  );
}
