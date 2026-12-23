import { Link } from '@tanstack/react-router';
import { CircleUserRound } from 'lucide-react';
import { useTranslation } from '@rovo/i18n';

/** Header button that opens the account screen. */
export function AccountLink() {
  const { t } = useTranslation('restaurant');
  return (
    <Link
      to="/profile"
      aria-label={t('screens.profile.title')}
      className="flex size-11 items-center justify-center rounded-full text-fg hover:bg-surface-muted"
      data-testid="open-account"
    >
      <CircleUserRound aria-hidden className="size-6" />
    </Link>
  );
}
