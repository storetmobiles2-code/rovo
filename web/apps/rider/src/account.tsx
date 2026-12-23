import { Link, useNavigate, useRouter } from '@tanstack/react-router';
import { CircleHelp } from 'lucide-react';
import type { ReactNode } from 'react';
import { useTranslation } from '@rovo/i18n';
import { HelpPanel, PartnerAccount } from '@rovo/shell/account';
import { Button, PageHeader } from '@rovo/ui';
import { SignedIn } from './guard';

function Page({ title, testId, children }: { title: string; testId: string; children: ReactNode }) {
  const navigate = useNavigate();
  const { history } = useRouter();
  const back = () => (history.canGoBack() ? history.back() : void navigate({ to: '/' }));
  return (
    <div data-testid={testId} className="flex flex-col">
      <PageHeader title={title} onBack={back} />
      <main id="main" className="mx-auto flex w-full max-w-xl flex-col gap-4 p-4">
        {children}
      </main>
    </div>
  );
}

/** Account and privacy. People who have applied but are not approved yet can open it too. */
export function SettingsScreen() {
  const { t } = useTranslation('rider');
  const navigate = useNavigate();
  return (
    <SignedIn>
      <Page title={t('screens.settings.title')} testId="settings-screen">
        <PartnerAccount onSignedOut={() => void navigate({ to: '/login', replace: true })}>
          <Button asChild variant="secondary">
            <Link to="/help" data-testid="account-help">
              <CircleHelp aria-hidden className="size-5" />
              {t('screens.help.title')}
            </Link>
          </Button>
        </PartnerAccount>
      </Page>
    </SignedIn>
  );
}

/** Help is open to guests: someone who cannot log in needs it most. */
export function HelpScreen() {
  const { t } = useTranslation('rider');
  return (
    <Page title={t('screens.help.title')} testId="help-screen">
      <HelpPanel topic="rider" />
    </Page>
  );
}
