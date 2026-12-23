import { useNavigate } from '@tanstack/react-router';
import { MapPin, ScrollText, UserRound } from 'lucide-react';
import { useTranslation } from '@rovo/i18n';
import { DeleteAccount, SupportContact } from '@rovo/shell/account';
import { Card } from '@rovo/ui';
import { pickedAddressStore } from '../addresses/store';
import { cartStore } from '../cart/store';
import { Protected } from '../guard';
import { locationStore } from '../location/store';
import { Screen } from '../lib/screen';
import { RowLink } from './row';

/** Privacy and data: what is kept in short, where to change it, how to ask about the rest, and deleting the account. */
export function PrivacyScreen() {
  return (
    <Protected>
      <PrivacyBody />
    </Protected>
  );
}

function PrivacyBody() {
  const { t } = useTranslation('customer');
  const navigate = useNavigate();
  // Nothing about this customer stays on the phone, and the guarded screen is left first (its
  // guard would send them to the login page).
  const forget = async () => {
    await navigate({ to: '/', replace: true });
    cartStore.reset();
    locationStore.reset();
    pickedAddressStore.reset();
  };
  const keep = t('privacy.keep', { returnObjects: true }) as string[];
  return (
    <Screen
      title={t('screens.privacy.title')}
      testId="privacy-screen"
      onBack={() => void navigate({ to: '/account' })}
    >
      <Card as="section" className="flex flex-col gap-3">
        <h2 className="text-lg font-semibold text-fg">{t('privacy.keepTitle')}</h2>
        <ul className="list-disc pl-5 text-fg">
          {keep.map((line) => (
            <li key={line}>{line}</li>
          ))}
        </ul>
        <h2 className="text-lg font-semibold text-fg">{t('privacy.useTitle')}</h2>
        <p className="text-fg">{t('privacy.use')}</p>
      </Card>
      <Card>
        <ul className="flex flex-col">
          <RowLink to="/legal/$doc" params={{ doc: 'privacy' }} icon={ScrollText} testId="privacy-policy">
            {t('privacy.policy')}
          </RowLink>
          <RowLink to="/account" icon={UserRound}>
            {t('privacy.changeName')}
          </RowLink>
          <RowLink to="/account/addresses" icon={MapPin}>
            {t('privacy.manageAddresses')}
          </RowLink>
        </ul>
      </Card>
      <Card as="section" className="flex flex-col gap-1">
        <h2 className="text-lg font-semibold text-fg">{t('privacy.askTitle')}</h2>
        <p className="text-sm text-fg-muted">{t('privacy.askBody')}</p>
      </Card>
      <SupportContact message={t('privacy.askMessage')} />
      <DeleteAccount onDeleted={forget} />
    </Screen>
  );
}
