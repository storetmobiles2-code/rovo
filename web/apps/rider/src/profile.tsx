import { Link, useNavigate } from '@tanstack/react-router';
import { CircleHelp, LogOut, ShieldCheck } from 'lucide-react';
import type { ReactNode } from 'react';
import { useSession } from '@rovo/auth';
import { useFormatters, useTranslation } from '@rovo/i18n';
import {
  Badge,
  Button,
  Card,
  ErrorState,
  LanguageSwitcher,
  PageHeader,
  SkeletonList,
} from '@rovo/ui';
import { formatIndianMobile } from '@rovo/utils';
import { useRiderMe } from './api';
import { Protected } from './guard';

export function ProfileRoute() {
  return (
    <Protected>
      <ProfileScreen />
    </Protected>
  );
}

function ProfileScreen() {
  const { t } = useTranslation(['rider', 'common']);
  const fmt = useFormatters();
  const { me, logout } = useSession();
  const rider = useRiderMe();
  const navigate = useNavigate();
  const r = rider.data;
  const signOut = () =>
    logout.mutate(undefined, { onSettled: () => void navigate({ to: '/login', replace: true }) });
  return (
    <div data-testid="profile-screen" className="flex flex-col">
      <PageHeader title={t('rider:screens.profile.title')} />
      <main id="main" className="mx-auto flex w-full max-w-xl flex-col gap-4 p-4">
        {rider.isPending ? (
          <SkeletonList rows={4} />
        ) : rider.isError ? (
          <ErrorState error={rider.error} onRetry={() => void rider.refetch()} />
        ) : (
          r && (
            <>
              <Card as="section" aria-labelledby="me-heading" className="flex flex-col gap-3">
                <div className="flex flex-wrap items-center gap-2">
                  <h2 id="me-heading" className="text-lg font-semibold text-fg">
                    {me?.fullName || r.legalName || t('rider:profile.partner')}
                  </h2>
                  <Badge tone={r.status === 'ACTIVE' ? 'success' : 'warning'}>
                    {t(`rider:onboarding.status.${r.status}`)}
                  </Badge>
                </div>
                <dl className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  {me?.phoneMasked && (
                    <Fact label={t('rider:profile.phone')}>{me.phoneMasked}</Fact>
                  )}
                  <Fact label={t('rider:profile.vehicle')}>
                    {[t(`rider:vehicleType.${r.vehicleType}`), r.vehicleRegNo]
                      .filter(Boolean)
                      .join(' · ')}
                  </Fact>
                  <Fact label={t('rider:profile.emergency')}>
                    {`${r.emergencyContact.name} · ${formatIndianMobile(r.emergencyContact.phone)}`}
                  </Fact>
                  <Fact label={t('rider:profile.cashLimit')}>{fmt.money(r.cashLimit)}</Fact>
                  {r.approvedAt && (
                    <Fact label={t('rider:profile.since')}>{fmt.date(r.approvedAt)}</Fact>
                  )}
                </dl>
                <p className="text-sm text-fg-muted">{t('rider:profile.changes')}</p>
              </Card>
              <Card as="section" aria-labelledby="lang-heading" className="flex flex-col gap-3">
                <h2 id="lang-heading" className="text-lg font-semibold text-fg">
                  {t('rider:profile.language')}
                </h2>
                <LanguageSwitcher />
              </Card>
            </>
          )
        )}
        <Button asChild variant="secondary">
          <Link to="/settings" data-testid="open-settings">
            <ShieldCheck aria-hidden className="size-5" />
            {t('rider:screens.settings.title')}
          </Link>
        </Button>
        <Button asChild variant="secondary">
          <Link to="/help" data-testid="open-help">
            <CircleHelp aria-hidden className="size-5" />
            {t('rider:screens.help.title')}
          </Link>
        </Button>
        <Button
          variant="secondary"
          onClick={signOut}
          loading={logout.isPending}
          leadingIcon={<LogOut aria-hidden className="size-5" />}
          data-testid="logout-button"
        >
          {t('common:actions.logout')}
        </Button>
      </main>
    </div>
  );
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col">
      <dt className="text-sm text-fg-muted">{label}</dt>
      <dd className="text-fg">{children}</dd>
    </div>
  );
}
