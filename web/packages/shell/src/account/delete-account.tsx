import { useMutation, useQueryClient } from '@tanstack/react-query';
import { type FormEvent, useEffect, useState } from 'react';
import { type AccountDeletionHold, type ApiError, qk, unwrap } from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';
import { useMe } from '@rovo/auth';
import { useTranslation } from '@rovo/i18n';
import { Button, Card, OtpInput, SkeletonList, toast, useAutoFocus } from '@rovo/ui';

export interface DeleteAccountProps {
  /** Leaves the signed-in screen and forgets what the app keeps on this device. */
  onDeleted: () => void | Promise<void>;
}

interface Challenge {
  challengeId: string;
  channel: 'WHATSAPP' | 'SMS';
  resendAt: number;
}

/**
 * Delete the account (DPDP erasure; both app stores ask for it): what goes and what stays, then a
 * fresh code to confirm. The server decides whether it can happen now and says every reason why not.
 */
export function DeleteAccount({ onDeleted }: DeleteAccountProps) {
  const { t, ready } = useTranslation(['account', 'errors']);
  const { api } = useApiClient();
  const queryClient = useQueryClient();
  const me = useMe();
  const [challenge, setChallenge] = useState<Challenge | null>(null);
  const [code, setCode] = useState('');
  const resendIn = useSecondsUntil(challenge?.resendAt ?? null);
  // The code field appears after the message is sent; move focus there for keyboard users.
  const codeRef = useAutoFocus<HTMLInputElement>();

  const send = useMutation<Challenge, ApiError>({
    mutationFn: async () => {
      const res = await unwrap(api.POST('/me/erasure-request/otp'));
      return { challengeId: res.challengeId, channel: res.channel, resendAt: Date.now() + res.resendAfterSeconds * 1000 };
    },
    onSuccess: (c) => {
      setChallenge(c);
      setCode('');
      remove.reset();
    },
  });

  const remove = useMutation<unknown, ApiError, string>({
    mutationFn: (value) =>
      unwrap(api.POST('/me/erasure-request', { body: { challengeId: challenge!.challengeId, code: value } })),
    onSuccess: async () => {
      await onDeleted();
      queryClient.setQueryData(qk.me(), null);
      queryClient.clear();
      toast({ title: t('account:delete.done'), tone: 'success' });
    },
    onError: () => setCode(''),
  });

  if (!ready) return <SkeletonList rows={3} />;

  const error = remove.error ?? send.error;
  const holds = error?.code === 'ACCOUNT_DELETION_BLOCKED' ? ((error.problem.holds ?? []) as AccountDeletionHold[]) : null;
  const message = error && !holds ? t([`errors:${error.code}`, 'errors:generic']) : undefined;
  const codeError = remove.error && !holds ? message : undefined;
  const cancel = () => {
    setChallenge(null);
    setCode('');
    send.reset();
    remove.reset();
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (code.length === 6 && !remove.isPending) remove.mutate(code);
  };

  return (
    <Card as="section" aria-labelledby="delete-heading" className="flex flex-col gap-3" data-testid="delete-account">
      <h2 id="delete-heading" className="text-lg font-semibold text-fg">
        {challenge ? t('account:delete.confirmTitle') : t('account:delete.title')}
      </h2>
      {holds && (
        <div role="alert" className="rounded-md border border-warning bg-warning-bg p-3 text-fg" data-testid="delete-blocked">
          <p className="font-semibold">{t('account:delete.blocked')}</p>
          <ul className="list-disc pl-5">
            {holds.map((hold) => (
              <li key={hold}>{t([`account:delete.holds.${hold}`, 'errors:ACCOUNT_DELETION_BLOCKED'])}</li>
            ))}
          </ul>
        </div>
      )}
      {message && !codeError && (
        <p role="alert" className="text-danger">
          {message}
        </p>
      )}
      {challenge ? (
        <form noValidate onSubmit={submit} className="flex flex-col gap-3">
          <p className="text-fg">
            {t(challenge.channel === 'SMS' ? 'account:delete.sentSms' : 'account:delete.sentWhatsapp', {
              phone: me?.phoneMasked ?? '',
            })}
          </p>
          {/* No submit on the last digit: this cannot be undone, so it takes a deliberate tap. */}
          <OtpInput ref={codeRef} label={t('account:delete.code')} value={code} onValueChange={setCode} error={codeError} />
          <Button type="submit" variant="danger" loading={remove.isPending} disabled={code.length !== 6} data-testid="delete-confirm">
            {t('account:delete.confirm')}
          </Button>
          <Button
            variant="secondary"
            onClick={() => send.mutate()}
            loading={send.isPending}
            disabled={resendIn > 0 || remove.isPending}
            data-testid="delete-resend"
          >
            {resendIn > 0 ? t('account:delete.resendIn', { seconds: resendIn }) : t('account:delete.resend')}
          </Button>
          <Button variant="ghost" onClick={cancel} disabled={remove.isPending} data-testid="delete-cancel">
            {t('account:delete.cancel')}
          </Button>
        </form>
      ) : (
        <>
          <p className="text-fg">{t('account:delete.intro')}</p>
          {(['gone', 'kept'] as const).map((part) => (
            <div key={part}>
              <h3 className="font-semibold text-fg">{t(`account:delete.${part}.title`)}</h3>
              <ul className="list-disc pl-5 text-sm text-fg-muted">
                {(t(`account:delete.${part}.items`, { returnObjects: true }) as string[]).map((line) => (
                  <li key={line}>{line}</li>
                ))}
              </ul>
            </div>
          ))}
          <p className="text-sm text-fg-muted">{t('account:delete.money')}</p>
          <Button variant="danger" onClick={() => send.mutate()} loading={send.isPending} data-testid="delete-start">
            {t('account:delete.start')}
          </Button>
        </>
      )}
    </Card>
  );
}

/** Whole seconds until `at`, counting down once a second. */
function useSecondsUntil(at: number | null): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (at === null) return;
    setNow(Date.now());
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [at]);
  return at === null ? 0 : Math.max(0, Math.ceil((at - now) / 1000));
}
