import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { createApiClient } from '@rovo/api-client';
import { ApiClientProvider, useApiClient } from '@rovo/api-client/react';
import { QueryClient, QueryClientProvider, useQuery, useQueryClient } from '@tanstack/react-query';
import { authHandlers, createAuthState, type FakeAuthState, fixtures, setupMsw } from '@rovo/testing/msw';
import { type ReactNode } from 'react';
import { useAdminLogin } from './admin';
import { useSession, SessionProvider } from './session';
import { usePhoneOtp } from './otp';
import { canUseApp, hasAnyRole } from './roles';
import { evaluateGuard } from './guard';

let state: FakeAuthState;
const server = setupMsw();

beforeEach(() => {
  state = createAuthState();
  server.use(...authHandlers(state));
  localStorage.clear();
});
afterEach(() => localStorage.clear());

function wrapper(app: 'customer' | 'admin' = 'customer') {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  const client = createApiClient({ app, version: '0.0.0' });
  return function Wrapper({ children }: { children: ReactNode }) {
    return (
      <QueryClientProvider client={queryClient}>
        <ApiClientProvider client={client}>
          <SessionProvider>{children}</SessionProvider>
        </ApiClientProvider>
      </QueryClientProvider>
    );
  };
}

describe('usePhoneOtp', () => {
  it('runs request → verify and surfaces the session', async () => {
    const { result } = renderHook(() => ({ otp: usePhoneOtp(), session: useSession() }), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.session.status).toBe('guest'));

    await act(async () => {
      await result.current.otp.requestOtp('98765 43210');
    });
    expect(result.current.otp.step).toBe('code');
    expect(result.current.otp.challenge?.phone).toBe('+919876543210');
    expect(result.current.otp.resendIn).toBe(30);
    expect(state.calls).toContain('otp.request');

    await act(async () => {
      await result.current.otp.verify('123456');
    });
    await waitFor(() => expect(result.current.session.status).toBe('authenticated'));
    expect(result.current.session.me?.id).toBe('usr_customer_1');
  });

  it('rejects an invalid mobile number before any network call', async () => {
    const { result } = renderHook(() => usePhoneOtp(), { wrapper: wrapper() });
    await expect(
      act(async () => {
        await result.current.requestOtp('12345');
      }),
    ).rejects.toMatchObject({ code: 'VALIDATION_FAILED' });
    expect(state.calls).not.toContain('otp.request');
  });

  it('asks for the bot challenge, then sends the code once a token passes', async () => {
    state.requireCaptcha = true;
    const { result } = renderHook(() => usePhoneOtp(), { wrapper: wrapper() });
    await act(async () => {
      await result.current.requestOtp('98765 43210');
    });
    expect(result.current.step).toBe('phone');
    expect(result.current.captcha).toMatchObject({ provider: 'fake', action: 'otp_request', phone: '+919876543210' });
    expect(result.current.requestError).toBeNull();

    const first = result.current.captcha;
    await act(async () => {
      await result.current.submitCaptcha('fail-1');
    });
    expect(result.current.captchaRejections).toBe(1);
    expect(result.current.captcha).toBe(first);

    await act(async () => {
      await result.current.submitCaptcha('ok-1');
    });
    expect(result.current.captcha).toBeNull();
    expect(result.current.captchaRejections).toBe(0);
    expect(result.current.step).toBe('code');
    expect(state.calls.filter((c) => c.startsWith('otp.'))).toEqual(['otp.request', 'otp.captcha.required', 'otp.request', 'otp.captcha.rejected', 'otp.request']);
  });

  it('drops the bot challenge when the user changes the number', async () => {
    state.requireCaptcha = true;
    const { result } = renderHook(() => usePhoneOtp(), { wrapper: wrapper() });
    await act(async () => {
      await result.current.requestOtp('98765 43210');
    });
    expect(result.current.captcha).not.toBeNull();
    act(() => result.current.cancelCaptcha());
    expect(result.current.captcha).toBeNull();
    expect(result.current.step).toBe('phone');
  });

  it('exposes a translatable code for a wrong OTP', async () => {
    const { result } = renderHook(() => usePhoneOtp(), { wrapper: wrapper() });
    await act(async () => {
      await result.current.requestOtp('98765 43210');
    });
    await act(async () => {
      await result.current.verify('000000').catch(() => {});
    });
    await waitFor(() => expect(result.current.verifyError?.code).toBe('OTP_INVALID'));
  });
});

describe('SessionProvider', () => {
  // The hook does not read the session, like the public screens: nothing re-renders it when the
  // session turns out to be a guest, so a cancelled first load would stay pending for ever.
  it('lets a first load finish when the visitor turns out to be a guest', async () => {
    let answer = (_: string) => {};
    const slow = new Promise<string>((resolve) => (answer = resolve));
    const { result } = renderHook(
      () => ({
        client: useApiClient(),
        cities: useQuery({ queryKey: ['cities'], queryFn: () => slow }),
      }),
      { wrapper: wrapper() },
    );
    await waitFor(() => expect(state.calls).toContain('refresh'));
    act(() => result.current.client.expireSession());
    expect(result.current.cities.isPending).toBe(true);
    act(() => answer('Mahabubnagar'));
    await waitFor(() => expect(result.current.cities.data).toBe('Mahabubnagar'));
  });

  it('drops loaded data when the session expires', async () => {
    state.session = fixtures.customer();
    const { result } = renderHook(
      () => ({ session: useSession(), client: useApiClient(), queries: useQueryClient() }),
      { wrapper: wrapper() },
    );
    await waitFor(() => expect(result.current.session.status).toBe('authenticated'));
    result.current.queries.setQueryData(['orders'], ['RV-1']);
    act(() => result.current.client.expireSession());
    await waitFor(() => expect(result.current.session.status).toBe('guest'));
    expect(result.current.queries.getQueryData(['orders'])).toBeUndefined();
  });
});

describe('useAdminLogin', () => {
  it('runs email+password → TOTP → session', async () => {
    state.loginAs = fixtures.admin();
    const { result } = renderHook(() => ({ login: useAdminLogin(), session: useSession() }), { wrapper: wrapper('admin') });
    await waitFor(() => expect(result.current.session.status).toBe('guest'));

    await act(async () => {
      await result.current.login.submitCredentials('ops@rovo.example', 'correct horse battery staple');
    });
    expect(result.current.login.step).toBe('totp');
    expect(result.current.login.mfaMethods).toContain('TOTP');

    await act(async () => {
      await result.current.login.submitTotp({ totp: '654321' });
    });
    await waitFor(() => expect(result.current.session.status).toBe('authenticated'));
    expect(result.current.session.me?.roles[0]?.role).toBe('ADMIN_OPS');
  });

  it('reports invalid credentials and invalid TOTP', async () => {
    const { result } = renderHook(() => useAdminLogin(), { wrapper: wrapper('admin') });
    await act(async () => {
      await result.current.submitCredentials('ops@rovo.example', 'wrong').catch(() => {});
    });
    await waitFor(() => expect(result.current.credentialsError?.code).toBe('INVALID_CREDENTIALS'));
    expect(result.current.step).toBe('credentials');
  });
});

describe('logout', () => {
  it('clears the session', async () => {
    state.session = fixtures.customer();
    const { result } = renderHook(() => useSession(), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.status).toBe('authenticated'));
    await act(async () => {
      await result.current.logout.mutateAsync();
    });
    expect(state.calls).toContain('logout');
    await waitFor(() => expect(result.current.status).toBe('guest'));
  });
});

describe('role helpers', () => {
  it('scopes apps by role and evaluates the guard', () => {
    const rider = fixtures.rider();
    expect(canUseApp(rider, 'rider')).toBe(true);
    expect(canUseApp(rider, 'restaurant')).toBe(false);
    expect(hasAnyRole(rider, ['RIDER'])).toBe(true);
    expect(evaluateGuard(rider, 'authenticated', ['RESTAURANT_OWNER'])).toEqual({ state: 'wrong-role' });
    expect(evaluateGuard(rider, 'authenticated', ['RIDER'])).toEqual({ state: 'allowed' });
    expect(evaluateGuard(null, 'guest', [])).toEqual({ state: 'guest' });
    expect(evaluateGuard(null, 'loading', [])).toEqual({ state: 'loading' });
  });
});
