import { Link } from '@tanstack/react-router';
import { type FormEvent, useState } from 'react';
import type { RiderStatus } from '@rovo/api-client';
import { useFormatters, useTranslation } from '@rovo/i18n';
import { Button, ErrorState, Field, Input, inputClass, SkeletonList } from '@rovo/ui';
import { formatIndianMobile } from '@rovo/utils';
import { RIDER_STATUSES, useRiderList } from './api';
import { RiderStateBadge, RiderStatusBadge } from './status';

/** Partner applications waiting for review, and every partner with search (doc 07 A-30). */
export function RidersScreen() {
  const { t } = useTranslation(['admin', 'common']);
  const [status, setStatus] = useState<RiderStatus | ''>('UNDER_REVIEW');
  const [draft, setDraft] = useState('');
  const [q, setQ] = useState('');
  const onSearch = (e: FormEvent) => {
    e.preventDefault();
    setQ(draft.trim());
  };
  return (
    <section
      data-testid="riders-screen"
      aria-labelledby="screen-title"
      className="mx-auto flex w-full max-w-5xl flex-col gap-4"
    >
      <h1 id="screen-title" className="text-2xl font-semibold text-fg">
        {t('admin:screens.riders.title')}
      </h1>
      <form onSubmit={onSearch} className="flex flex-wrap items-end gap-3" role="search">
        <Field label={t('admin:ridersScreen.statusFilter')} className="w-full sm:w-56">
          {(field) => (
            <select
              {...field}
              className={inputClass}
              value={status}
              onChange={(e) => setStatus(e.target.value as RiderStatus | '')}
            >
              <option value="">{t('admin:ridersScreen.anyStatus')}</option>
              {RIDER_STATUSES.map((s) => (
                <option key={s} value={s}>
                  {t(`admin:riderStatus.${s}`)}
                </option>
              ))}
            </select>
          )}
        </Field>
        <Input
          label={t('admin:ridersScreen.search')}
          type="search"
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          containerClassName="w-full flex-1 sm:w-auto"
        />
        <Button type="submit" variant="secondary">
          {t('admin:ridersScreen.searchButton')}
        </Button>
      </form>
      <RiderTable status={status || undefined} q={q} />
    </section>
  );
}

function RiderTable({ status, q }: { status?: RiderStatus; q: string }) {
  const { t } = useTranslation(['admin', 'common']);
  const fmt = useFormatters();
  const query = useRiderList({ status, q });
  if (query.isPending) return <SkeletonList rows={5} />;
  if (query.isError) return <ErrorState error={query.error} onRetry={() => void query.refetch()} />;
  const rows = query.data.items;
  if (rows.length === 0) {
    return (
      <p className="rounded-lg border border-border-subtle bg-surface p-6 text-fg-muted">
        {t('admin:ridersScreen.empty')}
      </p>
    );
  }
  const head = 'px-3 py-2 text-start font-semibold';
  return (
    <div className="overflow-x-auto rounded-lg border border-border-subtle bg-surface">
      <table className="w-full min-w-[44rem] text-start text-sm">
        <thead className="bg-surface-muted text-fg-muted">
          <tr>
            <th scope="col" className={head}>
              {t('admin:ridersScreen.columns.name')}
            </th>
            <th scope="col" className={head}>
              {t('admin:ridersScreen.columns.status')}
            </th>
            <th scope="col" className={head}>
              {t('admin:ridersScreen.columns.availability')}
            </th>
            <th scope="col" className={head}>
              {t('admin:ridersScreen.columns.phone')}
            </th>
            <th scope="col" className={head}>
              {t('admin:ridersScreen.columns.vehicle')}
            </th>
            <th scope="col" className="px-3 py-2 text-end font-semibold">
              {t('admin:ridersScreen.columns.cash')}
            </th>
          </tr>
        </thead>
        <tbody className="divide-y divide-border-subtle">
          {rows.map((r) => (
            <tr key={r.id}>
              <th scope="row" className="px-3 py-2 text-start font-semibold">
                <Link
                  to="/riders/$riderId"
                  params={{ riderId: r.id }}
                  className="inline-flex min-h-11 items-center text-link underline-offset-2 hover:underline"
                >
                  {r.name || r.legalName || t('admin:ridersScreen.unnamed')}
                </Link>
              </th>
              <td className="px-3 py-2">
                <RiderStatusBadge status={r.status} />
              </td>
              <td className="px-3 py-2">
                {r.availability ? <RiderStateBadge state={r.availability.state} /> : '·'}
              </td>
              <td className="px-3 py-2 whitespace-nowrap text-fg">
                {r.phone ? formatIndianMobile(r.phone) : ''}
              </td>
              <td className="px-3 py-2 text-fg">{t(`admin:vehicleType.${r.vehicleType}`)}</td>
              <td className="px-3 py-2 text-end text-fg tabular-nums">
                {r.availability ? fmt.money(r.availability.cashInHand) : ''}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
