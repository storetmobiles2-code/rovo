import { ChevronRight, type LucideIcon } from 'lucide-react';
import { Link, type LinkProps } from '@tanstack/react-router';
import type { ReactNode } from 'react';

/** One full-width link in an account list. */
export function RowLink({
  icon: Icon,
  children,
  testId,
  ...to
}: Pick<LinkProps, 'to' | 'params'> & { icon?: LucideIcon; children: ReactNode; testId?: string }) {
  return (
    <li className="border-b border-border last:border-b-0">
      <Link {...to} className="flex min-h-12 items-center gap-3 py-2 font-semibold text-fg" data-testid={testId}>
        {Icon && <Icon aria-hidden className="size-5 shrink-0 text-fg-muted" />}
        <span className="flex-1">{children}</span>
        <ChevronRight aria-hidden className="size-5 shrink-0 text-fg-muted" />
      </Link>
    </li>
  );
}
