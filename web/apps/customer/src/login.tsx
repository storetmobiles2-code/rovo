import { Link, useNavigate, useSearch } from '@tanstack/react-router';
import { Trans } from '@rovo/i18n';
import { PhoneOtpLoginScreen } from '@rovo/shell';
import { safeRedirect } from '@rovo/utils';

const link = 'font-semibold text-link underline';

/** Customer phone + OTP login; returns to the `redirect` route on success. */
export function LoginScreen() {
  const navigate = useNavigate();
  const { redirect } = useSearch({ strict: false }) as { redirect?: string };
  return (
    <PhoneOtpLoginScreen
      onSuccess={() => void navigate({ to: safeRedirect(redirect), replace: true })}
      notice={
        <Trans
          ns="auth"
          i18nKey="phone.notice"
          components={{
            terms: <Link to="/legal/$doc" params={{ doc: 'terms' }} className={link} />,
            privacy: <Link to="/legal/$doc" params={{ doc: 'privacy' }} className={link} />,
          }}
        />
      }
    />
  );
}
