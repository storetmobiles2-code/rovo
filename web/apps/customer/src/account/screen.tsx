import { useNavigate } from '@tanstack/react-router';
import { CircleHelp, LogOut, MapPin, ReceiptText, ScrollText, ShieldCheck } from 'lucide-react';
import { type FormEvent, useEffect, useRef, useState } from 'react';
import { useSession } from '@rovo/auth';
import { useLanguage, useTranslation } from '@rovo/i18n';
import { Button, Card, Dialog, Input, LanguageSwitcher, toast } from '@rovo/ui';
import { pickedAddressStore } from '../addresses/store';
import { Protected } from '../guard';
import { Screen } from '../lib/screen';
import { useUpdateMe } from './api';
import { RowLink } from './row';

const MAX_NAME = 100;

/** Your account (E17): name, number, language, and the way to addresses, orders, privacy and help. */
export function AccountScreen() {
  return (
    <Protected>
      <AccountBody />
    </Protected>
  );
}

function AccountBody() {
  const { t } = useTranslation(['customer', 'common']);
  const { me } = useSession();
  useSyncLocale();
  return (
    <Screen title={t('customer:screens.account.title')} testId="account-screen">
      <Card as="section" className="flex flex-col gap-3">
        <NameForm />
        {me?.phoneMasked && (
          <dl>
            <dt className="text-sm text-fg-muted">{t('customer:account.phone')}</dt>
            <dd className="text-fg" data-testid="account-phone">
              {me.phoneMasked}
            </dd>
          </dl>
        )}
      </Card>
      <Card className="flex items-center justify-between gap-3">
        <span className="font-semibold text-fg">{t('customer:account.language')}</span>
        <LanguageSwitcher />
      </Card>
      <Card>
        <ul className="flex flex-col">
          <RowLink to="/orders" icon={ReceiptText} testId="account-orders">
            {t('customer:account.orders')}
          </RowLink>
          <RowLink to="/account/addresses" icon={MapPin} testId="account-addresses">
            {t('customer:account.addresses')}
          </RowLink>
          <RowLink to="/account/privacy" icon={ShieldCheck} testId="account-privacy">
            {t('customer:account.privacy')}
          </RowLink>
          <RowLink to="/help" icon={CircleHelp} testId="account-help">
            {t('customer:account.help')}
          </RowLink>
          <RowLink to="/legal/$doc" params={{ doc: 'terms' }} icon={ScrollText} testId="account-legal">
            {t('customer:account.policies')}
          </RowLink>
        </ul>
      </Card>
      <LogOutButton />
      <p className="text-center text-sm text-fg-muted">
        {t('customer:account.version', { version: import.meta.env.VITE_APP_VERSION ?? '0.0.0' })}
      </p>
    </Screen>
  );
}

/** Messages (WhatsApp) use the language saved on the server, so keep it equal to the app's. */
function useSyncLocale() {
  const { me } = useSession();
  const [lang] = useLanguage();
  const update = useUpdateMe();
  const { mutate } = update;
  const sent = useRef<string | null>(null);
  const saved = me?.preferredLocale;
  useEffect(() => {
    if ((lang !== 'en' && lang !== 'te') || !saved || saved === lang || sent.current === lang) return;
    sent.current = lang;
    mutate({ preferredLocale: lang });
  }, [lang, saved, mutate]);
}

function NameForm() {
  const { t } = useTranslation(['customer', 'common', 'errors']);
  const { me } = useSession();
  const [draft, setDraft] = useState<string | null>(null);
  const update = useUpdateMe();
  const editButton = useRef<HTMLButtonElement>(null);
  const close = () => {
    setDraft(null);
    update.reset();
    // Return focus to where it came from once the form is gone.
    requestAnimationFrame(() => editButton.current?.focus());
  };

  if (draft === null) {
    return (
      <div className="flex items-start justify-between gap-3">
        <h2 className="text-lg font-semibold text-fg" data-testid="account-name">
          {me?.fullName || t('customer:account.noName')}
        </h2>
        <Button ref={editButton} size="sm" variant="secondary" onClick={() => setDraft(me?.fullName ?? '')} data-testid="account-edit-name">
          {t('customer:account.editName')}
        </Button>
      </div>
    );
  }

  function save(e: FormEvent) {
    e.preventDefault();
    update.mutate(
      { fullName: draft?.trim() || null },
      {
        onSuccess: () => {
          toast({ title: t('customer:account.nameSaved'), tone: 'success' });
          close();
        },
      },
    );
  }

  return (
    <form onSubmit={save} className="flex flex-col gap-3" noValidate data-testid="account-name-form">
      <Input
        label={t('customer:account.name')}
        hint={t('customer:account.nameHint')}
        error={update.error ? t([`errors:${update.error.code}`, 'errors:generic']) : undefined}
        value={draft}
        maxLength={MAX_NAME}
        autoComplete="name"
        onChange={(e) => setDraft(e.target.value)}
      />
      <div className="flex gap-2">
        <Button type="submit" size="sm" loading={update.isPending}>
          {t('customer:account.saveName')}
        </Button>
        <Button size="sm" variant="ghost" onClick={close}>
          {t('common:actions.cancel')}
        </Button>
      </div>
    </form>
  );
}

function LogOutButton() {
  const { t } = useTranslation(['customer', 'common']);
  const { logout } = useSession();
  const navigate = useNavigate();
  const [open, setOpen] = useState(false);
  const signOut = async () => {
    // Leave the guarded screen first; otherwise its guard sends the customer to the login page.
    await navigate({ to: '/', replace: true });
    // The next person to use this phone should not start with this customer's address.
    pickedAddressStore.reset();
    logout.mutate();
  };
  return (
    <Dialog
      open={open}
      onOpenChange={setOpen}
      title={t('customer:account.logoutTitle')}
      description={t('customer:account.logoutBody')}
      trigger={
        <Button variant="secondary" leadingIcon={<LogOut aria-hidden className="size-5" />} data-testid="account-logout">
          {t('common:actions.logout')}
        </Button>
      }
      footer={
        <Button fullWidth onClick={() => void signOut()} data-testid="account-logout-confirm">
          {t('common:actions.logout')}
        </Button>
      }
    />
  );
}
