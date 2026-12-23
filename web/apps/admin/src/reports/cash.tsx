import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { type City, type DailyCashReport, qk, unwrap } from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';
import { useFormatters, useTranslation } from '@rovo/i18n';
import { Button, Card, ErrorState, Field, Input, inputClass, SkeletonList } from '@rovo/ui';
import { useDailyCash } from '../orders/api';
import { downloadCsv, todayInIndia } from './csv';

function useCityList() {
  const { api } = useApiClient();
  return useQuery<City[]>({
    queryKey: qk.geo.cities(),
    queryFn: () => unwrap(api.GET('/public/cities')),
    staleTime: 60 * 60_000,
  });
}

/**
 * The daily cash report (launch plan: restaurants are paid by hand each week from it). Shows the
 * day's orders, the cash each rider took and handed in, and what each restaurant is owed.
 */
export function ReportsScreen() {
  const { t } = useTranslation(['admin', 'common']);
  const cities = useCityList();
  const [cityId, setCityId] = useState('');
  const [date, setDate] = useState(todayInIndia);
  const city = cityId || cities.data?.[0]?.id;
  const report = useDailyCash(city, date);
  return (
    <section
      data-testid="reports-screen"
      aria-labelledby="screen-title"
      className="mx-auto flex w-full max-w-6xl flex-col gap-4"
    >
      <h1 id="screen-title" className="text-2xl font-semibold text-fg">
        {t('admin:cashReport.title')}
      </h1>
      <p className="text-fg-muted">{t('admin:cashReport.intro')}</p>
      <div className="flex flex-wrap items-end gap-3">
        {(cities.data?.length ?? 0) > 1 && (
          <Field label={t('admin:cashReport.city')} className="w-full sm:w-56">
            {(field) => (
              <select
                {...field}
                className={inputClass}
                value={city}
                onChange={(e) => setCityId(e.target.value)}
              >
                {cities.data!.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </select>
            )}
          </Field>
        )}
        <Input
          label={t('admin:cashReport.date')}
          type="date"
          value={date}
          max={todayInIndia()}
          onChange={(e) => setDate(e.target.value || todayInIndia())}
          containerClassName="w-full sm:w-56"
        />
        {report.data && (
          <Button variant="secondary" onClick={() => downloadCsv(report.data, (k) => t(k))}>
            {t('admin:cashReport.download')}
          </Button>
        )}
      </div>
      {cities.isError ? (
        <ErrorState error={cities.error} onRetry={() => void cities.refetch()} />
      ) : report.isPending ? (
        <SkeletonList rows={6} />
      ) : report.isError ? (
        <ErrorState error={report.error} onRetry={() => void report.refetch()} />
      ) : (
        <Report report={report.data} />
      )}
    </section>
  );
}

function Report({ report: r }: { report: DailyCashReport }) {
  const { t } = useTranslation(['admin', 'common']);
  const fmt = useFormatters();
  const head = 'px-3 py-2 text-start font-semibold';
  const num = 'px-3 py-2 text-end font-semibold';
  const cell = 'px-3 py-2 text-end text-fg tabular-nums';
  return (
    <>
      <dl className="grid grid-cols-2 gap-3 md:grid-cols-4">
        <Tile
          label={t('admin:cashReport.tiles.delivered')}
          value={fmt.number(r.orders.delivered)}
          note={t('admin:cashReport.tiles.ofPlaced', {
            placed: fmt.number(r.orders.placed),
            cancelled: fmt.number(r.orders.cancelled),
          })}
        />
        <Tile
          label={t('admin:cashReport.tiles.codCollected')}
          value={fmt.money(r.totals.codCollected)}
        />
        <Tile label={t('admin:cashReport.tiles.handedIn')} value={fmt.money(r.totals.handedIn)} />
        <Tile
          label={t('admin:cashReport.tiles.owed')}
          value={fmt.money(r.totals.owedToRestaurants)}
          note={[
            t('admin:cashReport.tiles.commission', { amount: fmt.money(r.totals.commission) }),
            r.totals.compensation.amountPaise > 0 &&
              t('admin:cashReport.tiles.compensation', {
                amount: fmt.money(r.totals.compensation),
              }),
          ]
            .filter(Boolean)
            .join(' · ')}
        />
      </dl>

      <section aria-labelledby="restaurants-heading" className="flex flex-col gap-2">
        <h2 id="restaurants-heading" className="text-lg font-semibold text-fg">
          {t('admin:cashReport.restaurants')}
        </h2>
        {r.restaurants.length === 0 ? (
          <p className="text-fg-muted">{t('admin:cashReport.noDeliveries')}</p>
        ) : (
          <div className="overflow-x-auto rounded-lg border border-border-subtle bg-surface">
            <table className="w-full min-w-[40rem] text-sm">
              <thead className="bg-surface-muted text-fg-muted">
                <tr>
                  <th scope="col" className={head}>
                    {t('admin:cashReport.columns.restaurant')}
                  </th>
                  <th scope="col" className={num}>
                    {t('admin:cashReport.columns.delivered')}
                  </th>
                  <th scope="col" className={num}>
                    {t('admin:cashReport.columns.foodValue')}
                  </th>
                  <th scope="col" className={num}>
                    {t('admin:cashReport.columns.commission')}
                  </th>
                  <th scope="col" className={num}>
                    {t('admin:cashReport.columns.compensated')}
                  </th>
                  <th scope="col" className={num}>
                    {t('admin:cashReport.columns.compensation')}
                  </th>
                  <th scope="col" className={num}>
                    {t('admin:cashReport.columns.owed')}
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border-subtle">
                {r.restaurants.map((x) => (
                  <tr key={x.restaurantId}>
                    <th scope="row" className="px-3 py-2 text-start font-semibold text-fg">
                      {x.name}
                    </th>
                    <td className={cell}>{fmt.number(x.delivered)}</td>
                    <td className={cell}>{fmt.money(x.foodValue)}</td>
                    <td className={cell}>{fmt.money(x.commission)}</td>
                    <td className={cell}>{fmt.number(x.compensated)}</td>
                    <td className={cell}>{fmt.money(x.compensation)}</td>
                    <td className={`${cell} font-semibold`}>{fmt.money(x.owed)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <section aria-labelledby="riders-heading" className="flex flex-col gap-2">
        <h2 id="riders-heading" className="text-lg font-semibold text-fg">
          {t('admin:cashReport.riders')}
        </h2>
        {r.riders.length === 0 ? (
          <p className="text-fg-muted">{t('admin:cashReport.noCash')}</p>
        ) : (
          <div className="overflow-x-auto rounded-lg border border-border-subtle bg-surface">
            <table className="w-full min-w-[40rem] text-sm">
              <thead className="bg-surface-muted text-fg-muted">
                <tr>
                  <th scope="col" className={head}>
                    {t('admin:cashReport.columns.partner')}
                  </th>
                  <th scope="col" className={num}>
                    {t('admin:cashReport.columns.deliveries')}
                  </th>
                  <th scope="col" className={num}>
                    {t('admin:cashReport.columns.collected')}
                  </th>
                  <th scope="col" className={num}>
                    {t('admin:cashReport.columns.handedIn')}
                  </th>
                  <th scope="col" className={num}>
                    {t('admin:cashReport.columns.inHandNow')}
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border-subtle">
                {r.riders.map((x) => (
                  <tr key={x.riderId}>
                    <th scope="row" className="px-3 py-2 text-start font-semibold text-fg">
                      {x.name || t('admin:ridersScreen.unnamed')}
                    </th>
                    <td className={cell}>{fmt.number(x.deliveries)}</td>
                    <td className={cell}>{fmt.money(x.codCollected)}</td>
                    <td className={cell}>{fmt.money(x.handedIn)}</td>
                    <td className={`${cell} font-semibold`}>{fmt.money(x.cashInHand)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <p className="text-sm text-fg-muted">{t('admin:cashReport.inHandNote')}</p>
      </section>
    </>
  );
}

function Tile({ label, value, note }: { label: string; value: string; note?: string }) {
  return (
    <Card className="flex flex-col gap-1">
      <dt className="text-sm text-fg-muted">{label}</dt>
      <dd className="text-2xl font-semibold text-fg tabular-nums">{value}</dd>
      {note && <dd className="text-sm text-fg-muted">{note}</dd>}
    </Card>
  );
}
