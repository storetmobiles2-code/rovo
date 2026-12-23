import { LogOut } from 'lucide-react';
import type { ReactNode } from 'react';
import { useSession } from '@rovo/auth';
import { useTranslation } from '@rovo/i18n';
import { Button, Card, LanguageSwitcher, SkeletonList } from '@rovo/ui';
import { LegalLinks } from './contact';
import { DeleteAccount } from './delete-account';

export interface PartnerAccountProps {
  /** Called after the session has ended. */
  onSignedOut: () => void;
  /** App links (help and so on), shown between the profile and the policies. */
  children?: ReactNode;
}

/** Account body shared by the restaurant and delivery partner apps: who is signed in, language, policies, log out, delete. */
export function PartnerAccount({ onSignedOut, children }: PartnerAccountProps) {
  const { t, ready } = useTranslation(['account', 'common']);
  const { me, logout } = useSession();
  if (!ready) return <SkeletonList rows={4} />;
  return (
    <>
      <Card as="section" aria-labelledby="account-heading" className="flex flex-col gap-3">
        <h2 id="account-heading" className="text-lg font-semibold text-fg">
          {me?.fullName || t('account:partner.title')}
        </h2>
        {me?.phoneMasked && (
          <dl>
            <dt className="text-sm text-fg-muted">{t('account:partner.phone')}</dt>
            <dd className="text-fg">{me.phoneMasked}</dd>
          </dl>
        )}
        <div className="flex items-center justify-between gap-3">
          <span className="text-fg">{t('common:language.label')}</span>
          <LanguageSwitcher />
        </div>
      </Card>
      {children}
      <LegalLinks />
      <Button
        variant="secondary"
        onClick={() => logout.mutate(undefined, { onSettled: onSignedOut })}
        loading={logout.isPending}
        leadingIcon={<LogOut aria-hidden className="size-5" />}
        data-testid="logout-button"
      >
        {t('common:actions.logout')}
      </Button>
      <DeleteAccount onDeleted={onSignedOut} />
    </>
  );
}
