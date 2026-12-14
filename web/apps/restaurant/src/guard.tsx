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

function Redirect({ to }: { to: '/onboarding' }) {
  const navigate = useNavigate();
  useEffect(() => {
    void navigate({ to, replace: true });
  }, [navigate, to]);
  return <Loading />;
}

/**
 * A signed-in user without an outlet role. Someone with no rider or admin role is a prospective
 * partner (roles are granted on approval), so they go to onboarding; riders and admins who
 * opened the wrong host still see the wrong-app screen.
 */
function NotAPartner() {
  const me = useMe();
  const elsewhere = hasAnyRole(me, [...ROLES_BY_APP.rider, ...ROLES_BY_APP.admin]);
  return elsewhere ? <WrongAppScreen audience="restaurant" /> : <Redirect to="/onboarding" />;
}

/** Restaurant app admits owners and staff (doc 17 §6). */
export function Protected({ children }: { children: ReactNode }) {
  return (
    <RequireAuth roles={['RESTAURANT_OWNER', 'RESTAURANT_STAFF']} fallback={<Loading />} onGuest={<LoginRedirect />} onForbidden={<NotAPartner />}>
      {children}
    </RequireAuth>
  );
}

/** Onboarding admits any signed-in user: applicants have no role until approval (doc 05 §3). */
export function SignedIn({ children }: { children: ReactNode }) {
  return (
    <RequireAuth fallback={<Loading />} onGuest={<LoginRedirect />}>
      {children}
    </RequireAuth>
  );
}

export { Loading };
