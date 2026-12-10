import { useEffect, useRef, useState } from 'react';
import type { CaptchaChallenge } from '@rovo/auth';
import { useTranslation } from '@rovo/i18n';
import { Button } from '@rovo/ui';
import { uuidv7 } from '@rovo/utils';

const TURNSTILE_SRC = 'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit';

interface TurnstileApi {
  render: (el: HTMLElement, opts: Record<string, unknown>) => string;
  remove: (widgetId: string) => void;
}

declare global {
  interface Window {
    turnstile?: TurnstileApi;
  }
}

let turnstileScript: Promise<TurnstileApi> | null = null;

/** Loads the Turnstile script once per page (explicit rendering). */
function loadTurnstile(): Promise<TurnstileApi> {
  if (window.turnstile) return Promise.resolve(window.turnstile);
  turnstileScript ??= new Promise<TurnstileApi>((resolve, reject) => {
    const s = document.createElement('script');
    s.src = TURNSTILE_SRC;
    s.async = true;
    s.defer = true;
    s.onload = () => (window.turnstile ? resolve(window.turnstile) : reject(new Error('turnstile missing')));
    s.onerror = () => {
      turnstileScript = null;
      reject(new Error('turnstile failed to load'));
    };
    document.head.appendChild(s);
  });
  return turnstileScript;
}

export interface BotChallengeProps {
  challenge: CaptchaChallenge;
  /** Tokens the server rejected so far; each rejection shows the retry state. */
  rejections?: number;
  /** Called with a fresh, single-use token once the check passes. */
  onToken: (token: string) => void;
  onCancel: () => void;
}

/**
 * The risk-based bot check shown before an OTP is sent (doc 12 AUTH-D07). Turnstile renders
 * Cloudflare's managed widget; the fake provider (dev, CI, E2E; RV-020) passes at once with no
 * third-party script, like an invisible challenge that needs no interaction.
 */
export function BotChallenge({ challenge, rejections = 0, onToken, onCancel }: BotChallengeProps) {
  const { t } = useTranslation(['auth']);
  const box = useRef<HTMLDivElement>(null);
  const [state, setState] = useState<'loading' | 'ready' | 'failed'>('loading');
  const [attempt, setAttempt] = useState(0);
  const tokenRef = useRef(onToken);
  tokenRef.current = onToken;

  useEffect(() => {
    if (challenge.provider === 'fake') {
      setState('ready');
      tokenRef.current(`fake-${uuidv7()}`);
      return;
    }
    let widgetId: string | null = null;
    let cancelled = false;
    setState('loading');
    loadTurnstile()
      .then((ts) => {
        if (cancelled || !box.current) return;
        widgetId = ts.render(box.current, {
          sitekey: challenge.siteKey,
          action: challenge.action,
          theme: 'auto',
          language: 'auto',
          callback: (token: string) => tokenRef.current(token),
          'error-callback': () => setState('failed'),
          'expired-callback': () => setState('failed'),
        });
        setState('ready');
      })
      .catch(() => !cancelled && setState('failed'));
    return () => {
      cancelled = true;
      if (widgetId && window.turnstile) window.turnstile.remove(widgetId);
    };
  }, [challenge, attempt]);

  useEffect(() => {
    if (rejections > 0) setState('failed');
  }, [rejections]);

  return (
    <section className="flex flex-col gap-4" data-testid="login-bot-challenge" aria-live="polite">
      <h1 className="text-xl font-semibold text-fg">{t('auth:captcha.title')}</h1>
      <p className="text-fg-muted">{t('auth:captcha.hint')}</p>
      {challenge.provider === 'turnstile' && <div ref={box} className="min-h-16" />}
      {state === 'loading' && challenge.provider === 'turnstile' && <p className="text-sm text-fg-muted">{t('auth:captcha.loading')}</p>}
      {state === 'failed' && (
        <div className="flex flex-col gap-2">
          <p className="text-sm text-danger" role="alert">
            {t('auth:captcha.failed')}
          </p>
          <Button type="button" variant="secondary" onClick={() => setAttempt((n) => n + 1)} data-testid="login-captcha-retry">
            {t('auth:captcha.retry')}
          </Button>
        </div>
      )}
      <button type="button" className="min-h-11 self-start text-sm font-semibold text-link" onClick={onCancel} data-testid="login-captcha-cancel">
        {t('auth:otp.changeNumber')}
      </button>
    </section>
  );
}
