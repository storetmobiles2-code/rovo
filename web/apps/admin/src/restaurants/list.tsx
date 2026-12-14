import { Link } from '@tanstack/react-router';
import { type FormEvent, useState } from 'react';
import type { AdminRestaurant, RestaurantStatus } from '@rovo/api-client';
import { useFormatters, useTranslation } from '@rovo/i18n';
import { Button, ErrorState, Field, Input, inputClass, SkeletonList } from '@rovo/ui';
import { formatIndianMobile } from '@rovo/utils';
import { type ListKind, RESTAURANT_STATUSES, useRestaurantList } from './api';
import { StatusBadge } from './status';

/** Applications waiting for review, and every outlet with search (doc 07 A-20). */
export function RestaurantsScreen() {
  const { t } = useTranslation(['admin', 'common']);
  const [kind, setKind] = useState<ListKind>('applications');
  const [status, setStatus] = useState<RestaurantStatus | ''>('SUBMITTED');
  const [draft, setDraft] = useState('');
  const [q, setQ] = useState('');
  const choose = (k: ListKind) => {
    setKind(k);
    setStatus(k === 'applications' ? 'SUBMITTED' : '');
  };
  const onSearch = (e: FormEvent) => {
    e.preventDefault();
    setQ(draft.trim());
  };
  return (
    <section
      data-testid="restaurants-screen"
      aria-labelledby="screen-title"
      className="mx-auto flex w-full max-w-5xl flex-col gap-4"
    >
      <h1 id="screen-title" className="text-2xl font-semibold text-fg">
        {t('admin:screens.restaurants.title')}
      </h1>
      <div
        role="group"
        aria-label={t('admin:restaurantsScreen.tabs.label')}
        className="inline-flex self-start rounded-md border border-border p-0.5"
      >
        {(['applications', 'all'] as const).map((k) => (
          <button
            key={k}
            type="button"
            aria-pressed={kind === k}
            onClick={() => choose(k)}
            className={`min-h-11 rounded px-4 font-semibold ${kind === k ? 'bg-primary text-on-primary' : 'text-fg hover:bg-surface-muted'}`}
          >
            {t(`admin:restaurantsScreen.tabs.${k}`)}
          </button>
        ))}
      </div>
      <form onSubmit={onSearch} className="flex flex-wrap items-end gap-3" role="search">
        <Field label={t('admin:restaurantsScreen.statusFilter')} className="w-full sm:w-56">
          {(field) => (
            <select
              {...field}
              className={inputClass}
              value={status}
              onChange={(e) => setStatus(e.target.value as RestaurantStatus | '')}
            >
              <option value="">{t('admin:restaurantsScreen.anyStatus')}</option>
              {RESTAURANT_STATUSES.map((s) => (
                <option key={s} value={s}>
                  {t(`admin:restaurantStatus.${s}`)}
                </option>
              ))}
            </select>
          )}
        </Field>
        {kind === 'all' && (
          <>
            <Input
              label={t('admin:restaurantsScreen.search')}
              type="search"
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              containerClassName="w-full flex-1 sm:w-auto"
            />
            <Button type="submit" variant="secondary">
              {t('admin:restaurantsScreen.searchButton')}
            </Button>
          </>
        )}
      </form>
      <RestaurantTable
        kind={kind}
        status={status || undefined}
        q={kind === 'all' ? q : undefined}
      />
    </section>
  );
}

function RestaurantTable({
  kind,
  status,
  q,
}: {
  kind: ListKind;
  status?: RestaurantStatus;
  q?: string;
}) {
  const { t } = useTranslation(['admin', 'common']);
  const fmt = useFormatters();
  const query = useRestaurantList({ kind, status, q });
  if (query.isPending) return <SkeletonList rows={5} />;
  if (query.isError) return <ErrorState error={query.error} onRetry={() => void query.refetch()} />;
  const rows: AdminRestaurant[] = query.data.pages.flatMap((p) => p.items);
  if (rows.length === 0) {
    return (
      <p className="rounded-lg border border-border-subtle bg-surface p-6 text-fg-muted">
        {t(
          kind === 'applications'
            ? 'admin:restaurantsScreen.emptyApplications'
            : 'admin:restaurantsScreen.emptyAll',
        )}
      </p>
    );
  }
  const dateColumn = kind === 'applications' ? 'submitted' : 'created';
  return (
    <>
      <div className="overflow-x-auto rounded-lg border border-border-subtle bg-surface">
        <table className="w-full min-w-[40rem] text-start text-sm">
          <thead className="bg-surface-muted text-fg-muted">
            <tr>
              <th scope="col" className="px-3 py-2 text-start font-semibold">
                {t('admin:restaurantsScreen.columns.name')}
              </th>
              <th scope="col" className="px-3 py-2 text-start font-semibold">
                {t('admin:restaurantsScreen.columns.status')}
              </th>
              <th scope="col" className="px-3 py-2 text-start font-semibold">
                {t('admin:restaurantsScreen.columns.phone')}
              </th>
              <th scope="col" className="px-3 py-2 text-start font-semibold">
                {t(`admin:restaurantsScreen.columns.${dateColumn}`)}
              </th>
              <th scope="col" className="px-3 py-2 text-end font-semibold">
                {t('admin:restaurantsScreen.columns.menuItems')}
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-border-subtle">
            {rows.map((r) => {
              const when = kind === 'applications' ? r.submittedAt : r.createdAt;
              return (
                <tr key={r.id}>
                  <th scope="row" className="px-3 py-2 text-start font-semibold">
                    <Link
                      to="/restaurants/$restaurantId"
                      params={{ restaurantId: r.id }}
                      className="inline-flex min-h-11 items-center text-link underline-offset-2 hover:underline"
                    >
                      {r.name}
                    </Link>
                  </th>
                  <td className="px-3 py-2">
                    <StatusBadge status={r.status} />
                  </td>
                  <td className="px-3 py-2 whitespace-nowrap text-fg">
                    {formatIndianMobile(r.phone)}
                  </td>
                  <td className="px-3 py-2 whitespace-nowrap text-fg">
                    {when ? fmt.date(when) : t('admin:restaurantsScreen.never')}
                  </td>
                  <td className="px-3 py-2 text-end text-fg tabular-nums">
                    {fmt.number(r.menuItems)}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {query.hasNextPage && (
        <Button
          variant="secondary"
          className="self-center"
          loading={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
        >
          {t('admin:restaurantsScreen.loadMore')}
        </Button>
      )}
    </>
  );
}
