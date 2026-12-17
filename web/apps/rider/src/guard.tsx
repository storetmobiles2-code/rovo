import { useLocation, useNavigate } from '@tanstack/react-router';
import { type ReactNode, useEffect, useState } from 'react';
import { hasAnyRole, RequireAuth, ROLES_BY_APP, useMe } from '@rovo/auth';
import { SkeletonList } from '@rovo/ui';
import { WrongAppScreen } from '@rovo/shell';

function Loading() {
  return (
    <div className="p-4">
      <SkeletonList rows={6} />
    </div>
  );
}

function LoginRedirect() {
  const navigate = useNavigate();
  const { href } = useLocation();
  // Captured once: the page the user asked for, before this redirect changes the location.
  const [redirect] = useState(href);
  useEffect(() => {
    void navigate({ to: '/login', search: { redirect }, replace: true });
  }, [navigate, redirect]);
  return <Loading />;
}

function ToOnboarding() {
  const navigate = useNavigate();
  useEffect(() => {
    void navigate({ to: '/onboarding', replace: true });
  }, [navigate]);
  return <Loading />;
}

/**
 * A signed-in user without the rider role. Someone with no restaurant or admin role is a
 * prospective partner (the role comes with approval), so they go to onboarding; owners and
 * admins who opened the wrong host still see the wrong-app screen.
 */
function NotARider() {
  const me = useMe();
  const elsewhere = hasAnyRole(me, [...ROLES_BY_APP.restaurant, ...ROLES_BY_APP.admin]);
  return elsewhere ? <WrongAppScreen audience="rider" /> : <ToOnboarding />;
}

/** Rider app admits delivery partners only (doc 17 §6). */
export function Protected({ children }: { children: ReactNode }) {
  return (
    <RequireAuth
      roles={['RIDER']}
      fallback={<Loading />}
      onGuest={<LoginRedirect />}
      onForbidden={<NotARider />}
    >
      {children}
    </RequireAuth>
  );
}

/** Onboarding admits any signed-in user: applicants have no role until approval (doc 06 §2). */
export function SignedIn({ children }: { children: ReactNode }) {
  return (
    <RequireAuth fallback={<Loading />} onGuest={<LoginRedirect />}>
      {children}
    </RequireAuth>
  );
}
