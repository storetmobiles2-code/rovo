import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useNavigate } from '@tanstack/react-router';
import { type FormEvent, useEffect, useState } from 'react';
import {
  type ApiError,
  idempotencyHeaders,
  type KycDocument,
  type PartnerRestaurant,
  qk,
  unwrap,
} from '@rovo/api-client';
import { useApiClient, useIdempotencyKey } from '@rovo/api-client/react';
import { useTranslation } from '@rovo/i18n';
import { Button, Card, Checkbox, OtpInput, toast, useAutoFocus } from '@rovo/ui';
import { kolkataDateKey } from '@rovo/utils';
import { SignedIn } from '../guard';
import { errorMessage, missingItems } from '../lib/errors';
import { QueryState, Screen } from '../lib/screen';
import { isEditable, REQUIRED_DOCS, useApplication, useDocuments } from './api';

export function SubmitScreen({ restaurantId }: { restaurantId: string }) {
  return (
    <SignedIn>
      <SubmitBody restaurantId={restaurantId} />
    </SignedIn>
  );
}

function SubmitBody({ restaurantId }: { restaurantId: string }) {
  const { t } = useTranslation('restaurant');
  const navigate = useNavigate();
  const app = useApplication(restaurantId);
  const docs = useDocuments(restaurantId);
  const back = () => void navigate({ to: '/onboarding/$restaurantId', params: { restaurantId } });
  return (
    <Screen title={t('onboarding.submit.title')} testId="application-submit-screen" onBack={back}>
      {!app.data || !docs.data ? (
        <QueryState
          isPending={app.isPending || docs.isPending}
          error={app.error ?? docs.error}
          onRetry={() => {
            void app.refetch();
            void docs.refetch();
          }}
        />
      ) : isEditable(app.data.status) ? (
        <SubmitForm restaurant={app.data} docs={docs.data} />
      ) : (
        <p role="status">
          {t('onboarding.notEditable', { status: t(`onboarding.status.${app.data.status}`) })}
        </p>
      )}
    </Screen>
  );
}

/** What submit would refuse with KYC_INCOMPLETE, worked out from what we already have. */
function localMissing(r: PartnerRestaurant, docs: readonly KycDocument[], today: string): string[] {
  const out: string[] = [];
  if (!r.fssaiLicenseNo) out.push('FSSAI_LICENSE_NO');
  if (!r.fssaiValidUntil || r.fssaiValidUntil <= today) out.push('FSSAI_VALID_UNTIL');
  if (r.cuisineCodes.length === 0) out.push('CUISINES');
  for (const type of REQUIRED_DOCS) {
    if (
      !docs.some((d) => d.docType === type && (d.status === 'PENDING' || d.status === 'APPROVED'))
    )
      out.push(`DOC_${type}`);
  }
  return out;
}

interface Challenge {
  challengeId: string;
  agreementVersion: string;
  resendAt: number;
}

function SubmitForm({ restaurant, docs }: { restaurant: PartnerRestaurant; docs: KycDocument[] }) {
  const { t } = useTranslation('restaurant');
  const { api } = useApiClient();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const idem = useIdempotencyKey();
  const [accepted, setAccepted] = useState(false);
  const [acceptError, setAcceptError] = useState(false);
  const [challenge, setChallenge] = useState<Challenge | null>(null);
  const [code, setCode] = useState('');
  const now = useNow(challenge !== null);
  // The code field appears after the SMS is sent; move focus there for keyboard users.
  const codeRef = useAutoFocus<HTMLInputElement>();
  const id = restaurant.id;

  const sendCode = useMutation<Challenge, ApiError>({
    mutationFn: async () => {
      const res = await unwrap(
        api.POST('/partner/restaurant-applications/{restaurantId}/agreement-otp', {
          params: { path: { restaurantId: id } },
        }),
      );
      return {
        challengeId: res.challengeId,
        agreementVersion: res.agreementVersion,
        resendAt: Date.now() + res.resendAfterSeconds * 1000,
      };
    },
    onSuccess: (c) => {
      setChallenge(c);
      setCode('');
      idem.reset();
    },
  });

  const submit = useMutation<unknown, ApiError, { code: string; challenge: Challenge }>({
    mutationFn: ({ code: otpCode, challenge: c }) =>
      unwrap(
        api.POST('/partner/restaurant-applications/{restaurantId}/submit', {
          params: { path: { restaurantId: id }, header: idempotencyHeaders(idem.key) },
          body: { agreementVersion: c.agreementVersion, otpChallengeId: c.challengeId, otpCode },
        }),
      ),
    onSuccess: async () => {
      toast({ title: t('onboarding.submit.submitted'), tone: 'success' });
      await queryClient.invalidateQueries({ queryKey: qk.partner.all() });
      void navigate({ to: '/onboarding/$restaurantId', params: { restaurantId: id } });
    },
    onError: (error) => {
      // A wrong code can be retried with the same key; anything else is a new attempt.
      if (error.code !== 'OTP_INVALID') idem.reset();
      if (error.fieldErrors.some((f) => f.code === 'STALE_AGREEMENT')) setChallenge(null);
    },
  });

  const today = kolkataDateKey(Date.now());
  const missing =
    submit.error?.code === 'KYC_INCOMPLETE'
      ? missingItems(submit.error)
      : localMissing(restaurant, docs, today);

  const requestCode = () => {
    if (!accepted) {
      setAcceptError(true);
      return;
    }
    sendCode.mutate();
  };

  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!challenge) return requestCode();
    if (code.length === 6) submit.mutate({ code, challenge });
  };

  const codeError =
    submit.error &&
    (submit.error.code.startsWith('OTP_') ||
      submit.error.fieldErrors.some((f) => f.field === 'otpCode'))
      ? errorMessage(submit.error, t)
      : undefined;
  const otherError =
    submit.error && !codeError && submit.error.code !== 'KYC_INCOMPLETE'
      ? errorMessage(submit.error, t)
      : sendCode.error
        ? errorMessage(sendCode.error, t)
        : null;
  const resendIn = challenge ? Math.max(0, Math.ceil((challenge.resendAt - now) / 1000)) : 0;

  return (
    <form noValidate onSubmit={onSubmit} className="flex flex-col gap-5">
      <p className="text-fg">{t('onboarding.submit.intro')}</p>
      {missing.length > 0 && (
        <Card
          as="section"
          aria-labelledby="missing-heading"
          className="border-warning bg-warning-bg"
          role={submit.error ? 'alert' : undefined}
        >
          <h2 id="missing-heading" className="font-semibold text-fg">
            {t('onboarding.submit.missing')}
          </h2>
          <ul className="mt-2 list-disc ps-5 text-fg">
            {missing.map((m) => (
              <li key={m}>{t([`onboarding.submit.missingItems.${m}`, m])}</li>
            ))}
          </ul>
        </Card>
      )}
      <div className="flex flex-col gap-1">
        <Checkbox
          label={t('onboarding.submit.agreement')}
          description={
            challenge
              ? t('onboarding.submit.agreementVersion', { version: challenge.agreementVersion })
              : undefined
          }
          checked={accepted}
          onCheckedChange={(v) => {
            setAccepted(v);
            setAcceptError(false);
          }}
        />
        {acceptError && (
          <p role="alert" className="text-sm font-medium text-danger">
            {t('onboarding.submit.acceptFirst')}
          </p>
        )}
      </div>
      {otherError && (
        <p role="alert" className="rounded-md bg-danger-bg p-3 font-medium text-danger">
          {otherError}
        </p>
      )}
      {!challenge ? (
        <Button
          type="button"
          size="lg"
          onClick={requestCode}
          loading={sendCode.isPending}
          disabled={missing.length > 0}
        >
          {t('onboarding.submit.sendCode')}
        </Button>
      ) : (
        <>
          <p role="status" className="text-fg">
            {t('onboarding.submit.codeSent')}
          </p>
          <OtpInput
            label={t('onboarding.submit.codeLabel')}
            value={code}
            onValueChange={setCode}
            error={codeError}
            ref={codeRef}
          />
          <Button
            type="submit"
            size="lg"
            loading={submit.isPending}
            disabled={code.length !== 6 || !accepted}
          >
            {t('onboarding.submit.submit')}
          </Button>
          {resendIn > 0 ? (
            <p className="text-sm text-fg-muted">
              {t('onboarding.submit.resendIn', { seconds: resendIn })}
            </p>
          ) : (
            <Button
              type="button"
              variant="ghost"
              onClick={requestCode}
              loading={sendCode.isPending}
            >
              {t('onboarding.submit.resend')}
            </Button>
          )}
        </>
      )}
    </form>
  );
}

/** Wall clock that ticks every second while `active`. */
function useNow(active: boolean): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!active) return;
    setNow(Date.now());
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [active]);
  return now;
}
