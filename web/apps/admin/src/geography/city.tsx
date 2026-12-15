import { type ReactNode, useState } from 'react';
import type { AdminCity } from '@rovo/api-client';
import { hasAnyRole, useMe } from '@rovo/auth';
import { useFormatters, useTranslation } from '@rovo/i18n';
import { Card, Field, inputClass, toast } from '@rovo/ui';
import { ConfirmDialog } from '../restaurants/dialogs';
import { useStepUp } from '../step-up';
import { CITY_STATUSES, useUpdateCity } from './api';
import { CityStatusBadge } from './shared';
import { failure, missingOf } from './util';

export function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col">
      <dt className="text-sm text-fg-muted">{label}</dt>
      <dd className="font-medium text-fg">{children}</dd>
    </div>
  );
}

/** City facts and, for ADMIN_SUPER, the status switch with its LIVE gate (doc 16 §9.1). */
export function CityCard({ city }: { city: AdminCity }) {
  const { t } = useTranslation(['admin', 'common', 'errors']);
  const fmt = useFormatters();
  const isSuper = hasAnyRole(useMe(), ['ADMIN_SUPER']);
  const stepUp = useStepUp();
  const update = useUpdateCity(stepUp.run);
  const [next, setNext] = useState<AdminCity['status'] | null>(null);
  const yesNo = (v: boolean) => t(v ? 'admin:geography.yes' : 'admin:geography.no');
  const missing = missingOf(update.error);
  const confirm = () => {
    if (!next) return;
    update.mutate(
      { city, body: { status: next } },
      {
        onSuccess: (c) => {
          setNext(null);
          toast({
            title: t('admin:geography.cityStatusChanged', {
              name: c.name,
              status: t(`admin:geography.cityStatus.${c.status}`),
            }),
            tone: 'success',
          });
        },
      },
    );
  };
  return (
    <Card as="section" aria-labelledby="city-heading" className="flex flex-col gap-3">
      {stepUp.dialog}
      <div className="flex flex-wrap items-center gap-3">
        <h2 id="city-heading" className="text-lg font-semibold text-fg">
          {city.name}
        </h2>
        <CityStatusBadge status={city.status} />
      </div>
      <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <Fact label={t('admin:geography.activeZones')}>{fmt.number(city.activeZones)}</Fact>
        <Fact label={t('admin:geography.localitiesCount')}>{fmt.number(city.localities)}</Fact>
        <Fact label={t('admin:geography.feeConfig')}>{yesNo(city.hasFeeConfig)}</Fact>
        <Fact label={t('admin:geography.launchedAt')}>
          {city.launchedAt ? fmt.date(city.launchedAt) : t('admin:geography.notLaunched')}
        </Fact>
      </dl>
      {isSuper && (
        <div className="flex flex-wrap items-end gap-3">
          <Field label={t('admin:geography.changeStatus')} className="w-full sm:w-56">
            {(field) => (
              <select
                {...field}
                className={inputClass}
                value=""
                onChange={(e) => {
                  update.reset();
                  setNext(e.target.value as AdminCity['status']);
                }}
              >
                <option value="">{t('admin:geography.chooseStatus')}</option>
                {CITY_STATUSES.filter((s) => s !== city.status).map((s) => (
                  <option key={s} value={s}>
                    {t(`admin:geography.cityStatus.${s}`)}
                  </option>
                ))}
              </select>
            )}
          </Field>
        </div>
      )}
      {next && (
        <ConfirmDialog
          title={t('admin:geography.confirmCityStatus', {
            name: city.name,
            status: t(`admin:geography.cityStatus.${next}`),
          })}
          description={t(`admin:geography.cityStatusHint.${next}`)}
          confirmLabel={t('admin:geography.confirmChange')}
          danger={next === 'PAUSED' || next === 'RETIRED'}
          pending={update.isPending}
          error={missing.length ? null : failure(update.error, t)}
          onConfirm={confirm}
          onClose={() => setNext(null)}
        >
          {missing.length > 0 && (
            <div role="alert" className="flex flex-col gap-1 text-danger">
              <p className="font-medium">{t('admin:geography.liveBlocked')}</p>
              <ul className="list-disc ps-5">
                {missing.map((m) => (
                  <li key={m}>{t([`admin:geography.missing.${m}`, 'errors:generic'])}</li>
                ))}
              </ul>
            </div>
          )}
        </ConfirmDialog>
      )}
    </Card>
  );
}
