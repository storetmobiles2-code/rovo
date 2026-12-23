import { Link, useNavigate, useRouter } from '@tanstack/react-router';
import { CircleHelp } from 'lucide-react';
import { useTranslation } from '@rovo/i18n';
import { HelpPanel, PartnerAccount } from '@rovo/shell/account';
import { Button } from '@rovo/ui';
import { SignedIn } from './guard';
import { Screen } from './lib/screen';

function useBack() {
  const navigate = useNavigate();
  const { history } = useRouter();
  return () => (history.canGoBack() ? history.back() : void navigate({ to: '/' }));
}

/** Account and privacy. Applicants without an outlet role can open it too. */
export function AccountScreen() {
  const { t } = useTranslation('restaurant');
  const navigate = useNavigate();
  const back = useBack();
  return (
    <SignedIn>
      <Screen title={t('screens.profile.title')} testId="profile-screen" onBack={back}>
        <PartnerAccount onSignedOut={() => void navigate({ to: '/login', replace: true })}>
          <Button asChild variant="secondary">
            <Link to="/help" data-testid="account-help">
              <CircleHelp aria-hidden className="size-5" />
              {t('screens.help.title')}
            </Link>
          </Button>
        </PartnerAccount>
      </Screen>
    </SignedIn>
  );
}

/** Help is open to guests: someone who cannot log in needs it most. */
export function HelpScreen() {
  const { t } = useTranslation('restaurant');
  const back = useBack();
  return (
    <Screen title={t('screens.help.title')} testId="help-screen" onBack={back}>
      <HelpPanel topic="restaurant" />
    </Screen>
  );
}
