import { type FormEvent, useRef, useState } from 'react';
import { useSession } from '@rovo/auth';
import { useTranslation } from '@rovo/i18n';
import { Button, Checkbox, PhoneInput } from '@rovo/ui';
import { useJoinWaitlist, WAITLIST_NOTICE_VERSION } from './api';

export interface WaitlistPin {
  lat: number;
  lng: number;
  localityId: string | null;
}

/**
 * "Notify me when you arrive" (C-04, CUS-ADDR-003). A guest leaves a phone number; a signed-in
 * customer needs none. The consent box starts unticked and nothing is sent until it is ticked.
 */
export function WaitlistForm({ pin }: { pin: WaitlistPin }) {
  const { t } = useTranslation('customer');
  const session = useSession();
  const join = useJoinWaitlist();
  const signedIn = session.status === 'authenticated';
  const [phone, setPhone] = useState('');
  const [consent, setConsent] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // One key per sign-up, reused if the customer retries after a network failure.
  const key = useRef<string | null>(null);

  if (join.isSuccess) {
    return (
      <p role="status" className="font-semibold text-success" data-testid="waitlist-joined">
        {t('waitlist.joined')}
      </p>
    );
  }

  function submit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    if (!signedIn && !/^[6-9][0-9]{9}$/.test(phone)) {
      setError(t('waitlist.phoneInvalid'));
      return;
    }
    if (!consent) {
      setError(t('waitlist.consentNeeded'));
      return;
    }
    key.current ??= globalThis.crypto.randomUUID();
    join.mutate(
      {
        key: key.current,
        body: {
          location: { lat: pin.lat, lng: pin.lng },
          phone: signedIn ? null : `+91${phone}`,
          localityId: pin.localityId,
          noticeVersion: WAITLIST_NOTICE_VERSION,
        },
      },
      {
        onError: (err) => {
          // A refused request frees its key on the server; a lost one may have been saved.
          if (err.status >= 400 && err.status < 500) key.current = null;
        },
      },
    );
  }

  return (
    <form className="flex flex-col gap-3" onSubmit={submit} noValidate data-testid="waitlist-form">
      <p className="font-semibold">{t('waitlist.heading')}</p>
      {!signedIn && (
        <PhoneInput
          label={t('waitlist.phone')}
          value={phone}
          onValueChange={setPhone}
          data-testid="waitlist-phone"
        />
      )}
      <Checkbox label={t('waitlist.consent')} checked={consent} onCheckedChange={setConsent} />
      {(error || join.isError) && (
        <p role="alert" className="text-sm text-danger">
          {error ??
            (join.error ? t([`errors:${join.error.code}`, 'errors:generic']) : t('errors:generic'))}
        </p>
      )}
      <Button type="submit" loading={join.isPending} className="self-start">
        {t('waitlist.submit')}
      </Button>
    </form>
  );
}
