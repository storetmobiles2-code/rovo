import { Link } from '@tanstack/react-router';
import { ChevronRight, Store } from 'lucide-react';
import { useTranslation } from '@rovo/i18n';
import { Button, EmptyState, LanguageSwitcher } from '@rovo/ui';
import { SignedIn } from '../guard';
import { AccountLink } from '../lib/account-link';
import { QueryState, Screen, StatusBadge } from '../lib/screen';
import { useMyRestaurants } from './api';

/** Every application and outlet of the signed-in member, with a way to start a new one. */
export function ApplicationsScreen() {
  const { t } = useTranslation('restaurant');
  const query = useMyRestaurants();
  return (
    <SignedIn>
      <Screen
        title={t('onboarding.title')}
        testId="onboarding-screen"
        actions={
          <>
            <LanguageSwitcher variant="icon" />
            <AccountLink />
          </>
        }
      >
        {!query.data ? (
          <QueryState
            isPending={query.isPending}
            error={query.error}
            onRetry={() => void query.refetch()}
          />
        ) : (
          <>
            <section aria-labelledby="applications-heading" className="flex flex-col gap-3">
              <h2 id="applications-heading" className="text-xl font-semibold text-fg">
                {t('onboarding.list.title')}
              </h2>
              <p className="text-fg-muted">{t('onboarding.list.intro')}</p>
              {query.data.length === 0 ? (
                <EmptyState
                  icon={<Store />}
                  title={t('onboarding.list.emptyTitle')}
                  description={t('onboarding.list.emptyBody')}
                />
              ) : (
                <ul className="flex flex-col gap-2">
                  {query.data.map((r) => (
                    <li key={r.id}>
                      <Link
                        to="/onboarding/$restaurantId"
                        params={{ restaurantId: r.id }}
                        className="flex min-h-16 items-center gap-3 rounded-lg border border-border-subtle bg-surface p-4 text-fg shadow-card hover:bg-surface-muted"
                      >
                        <span className="flex flex-1 flex-col items-start gap-1">
                          <span className="font-semibold">{r.name}</span>
                          <StatusBadge status={r.status} />
                        </span>
                        <ChevronRight aria-hidden className="size-5 text-fg-muted" />
                      </Link>
                    </li>
                  ))}
                </ul>
              )}
            </section>
            <Button asChild variant="primary" size="lg">
              <Link to="/onboarding/new">{t('onboarding.list.new')}</Link>
            </Button>
          </>
        )}
      </Screen>
    </SignedIn>
  );
}
