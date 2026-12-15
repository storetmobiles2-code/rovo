import type { Address } from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';

/** Label for an address: Home, Work, or the customer's own name for it. */
export function useAddressLabel() {
  const { t } = useTranslation('customer');
  return (a: Pick<Address, 'label' | 'labelCustom'>) =>
    a.label === 'OTHER' && a.labelCustom ? a.labelCustom : t(`addresses.label.${a.label}`);
}
