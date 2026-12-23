import { type FormEvent, useEffect, useRef, useState } from 'react';
import { usePhoneOtp, useSession } from '@rovo/auth';
import { useTranslation } from '@rovo/i18n';
import { isApiError } from '@rovo/api-client';
import { Button, LanguageSwitcher, OtpInput, PhoneInput, useAutoFocus } from '@rovo/ui';
import { BotChallenge } from './BotChallenge';
import { BrandLogo } from './BrandLogo';

export interface PhoneOtpLoginScreenProps {
  /**
   * Called once the app knows the visitor is signed in: after the code is verified, or at once when
   * they open the login page with a session. Protected screens can be shown from here on.
   */
  onSuccess: () => void;
  /** Show the language switcher (customer/partner apps). */
  showLanguage?: boolean;
}

/** Shared phone + OTP login (customer, restaurant, rider). Wires @rovo/auth's usePhoneOtp. */
export function PhoneOtpLoginScreen({ onSuccess, showLanguage = true }: PhoneOtpLoginScreenProps) {
  const { t } = useTranslation(['auth', 'errors']);
  const otp = usePhoneOtp();
  const [phone, setPhone] = useState('');
  const [code, setCode] = useState('');
  const [localError, setLocalError] = useState<string | null>(null);
  const focusPhone = useAutoFocus<HTMLInputElement>();
  const focusOtp = useAutoFocus<HTMLInputElement>();

  // Leave when the session says "signed in", not when the code request returns: the session renders a
  // moment later, and until then a protected screen still sees a guest and sends them back here.
  const signedIn = useSession().status === 'authenticated';
  const left = useRef(false);
  useEffect(() => {
    if (!signedIn || left.current) return;
    left.current = true;
    onSuccess();
  }, [signedIn, onSuccess]);

  const phoneError = (err: unknown): string | undefined => {
    if (isApiError(err)) {
      if (err.fieldErrors[0]) return t('errors:field.invalidPhone');
      return t([`errors:${err.code}`, 'errors:generic']);
    }
    if (err && typeof err === 'object' && 'code' in err) return t('errors:field.invalidPhone');
    return undefined;
  };

  async function submitPhone(e: FormEvent) {
    e.preventDefault();
    setLocalError(null);
    try {
      await otp.requestOtp(phone);
    } catch (err) {
      setLocalError(phoneError(err) ?? t('errors:generic'));
    }
  }

  // `entered` comes from OtpInput.onComplete: the `code` state has not re-rendered yet when the
  // last digit lands, so auto-submit must use the value it was handed.
  async function verify(entered: string = code) {
    // The effect above moves on; a wrong code shows through `otp.verifyError`.
    await otp.verify(entered).catch(() => {});
  }

  return (
    <main className="mx-auto flex min-h-app w-full max-w-screen-sm flex-col justify-center gap-6 p-6">
      <div className="flex items-center justify-between">
        <BrandLogo height={36} />
        {showLanguage && <LanguageSwitcher />}
      </div>
      {otp.captcha ? (
        <BotChallenge
          challenge={otp.captcha}
          rejections={otp.captchaRejections}
          onToken={(token) => {
            setLocalError(null);
            otp.submitCaptcha(token).catch((err: unknown) => setLocalError(phoneError(err) ?? t('errors:generic')));
          }}
          onCancel={otp.cancelCaptcha}
        />
      ) : otp.step === 'phone' ? (
        <form onSubmit={submitPhone} className="flex flex-col gap-4" data-testid="login-phone-form" noValidate>
          <h1 className="text-xl font-semibold text-fg">{t('auth:phone.title')}</h1>
          <PhoneInput
            label={t('auth:phone.label')}
            hint={t('auth:phone.hint')}
            value={phone}
            onValueChange={setPhone}
            error={localError ?? phoneError(otp.requestError)}
            ref={focusPhone}
          />
          <Button type="submit" size="lg" fullWidth loading={otp.requesting} disabled={phone.length !== 10} data-testid="login-request-otp">
            {t('auth:phone.submit')}
          </Button>
        </form>
      ) : (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void verify();
          }}
          className="flex flex-col gap-4"
          data-testid="login-otp-form"
          noValidate
        >
          <h1 className="text-xl font-semibold text-fg">{t('auth:otp.title')}</h1>
          <OtpInput
            label={t('auth:otp.label')}
            hint={t('auth:otp.sentTo', { phone: otp.challenge?.phone ?? '' })}
            value={code}
            onValueChange={setCode}
            onComplete={(entered) => void verify(entered)}
            error={otp.verifyError ? t([`errors:${otp.verifyError.code}`, 'errors:generic']) : undefined}
            ref={focusOtp}
          />
          <Button type="submit" size="lg" fullWidth loading={otp.verifying} disabled={code.length !== 6} data-testid="login-verify-otp">
            {t('auth:otp.submit')}
          </Button>
          <div className="flex items-center justify-between text-sm">
            <button type="button" className="min-h-11 font-semibold text-link" onClick={otp.reset} data-testid="login-change-number">
              {t('auth:otp.changeNumber')}
            </button>
            {otp.resendIn > 0 && otp.challenge ? (
              <span className="text-fg-muted">{t('auth:otp.resendIn', { count: otp.resendIn })}</span>
            ) : (
              <button type="button" className="min-h-11 font-semibold text-link" onClick={() => void otp.resend()} data-testid="login-resend-otp">
                {t('auth:otp.resend')}
              </button>
            )}
          </div>
        </form>
      )}
    </main>
  );
}
