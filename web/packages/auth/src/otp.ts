import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useCallback, useEffect, useRef, useState } from 'react';
import { type ApiError, isApiError, qk, unwrap } from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';
import { normalizeIndianMobile, uuidv7 } from '@rovo/utils';

const DEVICE_KEY = 'rovo.deviceInstallId';

/** Stable per-device install id (used for OTP verify + sessions). Falls back to memory. */
export function getDeviceInstallId(): string {
  try {
    const existing = localStorage.getItem(DEVICE_KEY);
    if (existing) return existing;
    const id = uuidv7();
    localStorage.setItem(DEVICE_KEY, id);
    return id;
  } catch {
    return uuidv7();
  }
}

/** The bot challenge the server asked for before it sends a code (doc 12 AUTH-D07, risk-based). */
export interface CaptchaChallenge {
  provider: 'fake' | 'turnstile';
  siteKey: string;
  action: string;
  phone: string;
}

/** Reads a `captchaRequired` answer to an OTP request, or null when it is any other error. */
export function captchaChallengeFrom(err: unknown, phone: string): CaptchaChallenge | null {
  if (!isApiError(err) || err.code !== 'CAPTCHA_FAILED' || err.problem.captchaRequired !== true) return null;
  const p = err.problem as Record<string, unknown>;
  const provider = p.captchaProvider === 'turnstile' ? 'turnstile' : 'fake';
  return {
    provider,
    siteKey: typeof p.captchaSiteKey === 'string' ? p.captchaSiteKey : '',
    action: typeof p.captchaAction === 'string' ? p.captchaAction : 'otp_request',
    phone,
  };
}

export interface OtpChallengeState {
  challengeId: string;
  phone: string;
  resendAfterSeconds: number;
  expiresAt: string;
}

export interface UsePhoneOtpResult {
  step: 'phone' | 'code';
  challenge: OtpChallengeState | null;
  /** Seconds until resend is allowed (0 = allowed). */
  resendIn: number;
  requesting: boolean;
  verifying: boolean;
  requestError: ApiError | null;
  verifyError: ApiError | null;
  /** Set when the server needs the bot challenge before sending a code. */
  captcha: CaptchaChallenge | null;
  /** How many tokens the server has rejected for the current challenge. */
  captchaRejections: number;
  /** Repeats the pending OTP request with the bot challenge token. */
  submitCaptcha: (token: string) => Promise<void>;
  /** Drops the pending bot challenge (back to the phone form). */
  cancelCaptcha: () => void;
  /** Normalises to E.164 and requests an OTP. Rejects an invalid number without a request. */
  requestOtp: (phoneInput: string) => Promise<void>;
  resend: () => Promise<void>;
  verify: (code: string) => Promise<boolean>;
  reset: () => void;
}

/**
 * Phone-OTP login flow (request → verify) with a resend countdown. On success the session
 * cookies are set by the server and the `me` query is invalidated so the guard re-evaluates.
 */
export function usePhoneOtp(): UsePhoneOtpResult {
  const client = useApiClient();
  const queryClient = useQueryClient();
  const [challenge, setChallenge] = useState<OtpChallengeState | null>(null);
  const [resendIn, setResendIn] = useState(0);
  const [captcha, setCaptcha] = useState<CaptchaChallenge | null>(null);
  const [captchaRejections, setCaptchaRejections] = useState(0);
  const timerRef = useRef<ReturnType<typeof setInterval> | null>(null);

  const startCountdown = useCallback((seconds: number) => {
    setResendIn(seconds);
    if (timerRef.current) clearInterval(timerRef.current);
    timerRef.current = setInterval(() => {
      setResendIn((s) => {
        if (s <= 1 && timerRef.current) clearInterval(timerRef.current);
        return Math.max(0, s - 1);
      });
    }, 1000);
  }, []);

  useEffect(() => () => void (timerRef.current && clearInterval(timerRef.current)), []);

  const request = useMutation<OtpChallengeState, ApiError, { phone: string; captchaToken?: string }>({
    mutationFn: async ({ phone, captchaToken }) => {
      const data = await unwrap(
        client.api.POST('/auth/otp/request', {
          body: { phone, channel: 'WHATSAPP', deviceInstallId: getDeviceInstallId(), ...(captchaToken ? { captchaToken } : {}) },
        }),
      );
      return { ...data, phone };
    },
    onSuccess: (data) => {
      setCaptcha(null);
      setCaptchaRejections(0);
      setChallenge(data);
      startCountdown(data.resendAfterSeconds);
    },
    onError: (err, { phone, captchaToken }) => {
      const next = captchaChallengeFrom(err, phone);
      // Keep the same object when only the token was rejected, so the widget does not restart by
      // itself (a fake widget would otherwise resubmit in a loop); the user retries instead.
      setCaptcha((prev) =>
        next && prev && prev.phone === next.phone && prev.provider === next.provider && prev.siteKey === next.siteKey ? prev : next,
      );
      setCaptchaRejections((n) => (next && captchaToken ? n + 1 : next ? n : 0));
    },
  });

  // A captcha answer is a step, not a failure: callers see it through `captcha`, not a rejection.
  const send = useCallback(
    async (vars: { phone: string; captchaToken?: string }) => {
      try {
        await request.mutateAsync(vars);
      } catch (err) {
        if (!captchaChallengeFrom(err, vars.phone)) throw err;
      }
    },
    [request],
  );

  const verifyMutation = useMutation<boolean, ApiError, string>({
    mutationFn: async (code: string) => {
      if (!challenge) throw new Error('No OTP challenge in progress');
      await unwrap(
        client.api.POST('/auth/otp/verify', {
          body: { challengeId: challenge.challengeId, code, deviceInstallId: getDeviceInstallId() },
        }),
      );
      return true;
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: qk.me() });
    },
  });

  const requestOtp = useCallback(
    async (phoneInput: string) => {
      const e164 = normalizeIndianMobile(phoneInput);
      if (!e164) {
        // Surface as a field error without hitting the network.
        throw Object.assign(new Error('invalidPhone'), { code: 'VALIDATION_FAILED', fieldErrors: [{ field: 'phone', code: 'invalidPhone' }] });
      }
      await send({ phone: e164 });
    },
    [send],
  );

  return {
    step: challenge ? 'code' : 'phone',
    challenge,
    resendIn,
    requesting: request.isPending,
    verifying: verifyMutation.isPending,
    requestError: captcha ? null : (request.error ?? null),
    verifyError: verifyMutation.error ?? null,
    captcha,
    captchaRejections,
    submitCaptcha: async (token: string) => {
      if (captcha) await send({ phone: captcha.phone, captchaToken: token });
    },
    cancelCaptcha: () => {
      setCaptcha(null);
      setCaptchaRejections(0);
      request.reset();
    },
    requestOtp,
    resend: async () => {
      if (challenge && resendIn === 0) await send({ phone: challenge.phone });
    },
    verify: (code: string) => verifyMutation.mutateAsync(code),
    reset: () => {
      setChallenge(null);
      setCaptcha(null);
      setCaptchaRejections(0);
      setResendIn(0);
      request.reset();
      verifyMutation.reset();
    },
  };
}
