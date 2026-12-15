import { useState } from 'react';
import type { AdminCity, AdminZone } from '@rovo/api-client';
import { useFormatters, useTranslation } from '@rovo/i18n';
import { Button, ErrorState, SkeletonList, toast } from '@rovo/ui';
import { newIdempotencyKey } from '@rovo/utils';
import { ConfirmDialog, ReasonDialog } from '../restaurants/dialogs';
import { useStepUp } from '../step-up';
import { type ZoneCommand, useZoneCommand, useZones } from './api';
import { ZoneStatusBadge } from './shared';
import { failure, missingOf } from './util';
import { PauseDialog, ZoneDialog } from './zone-dialog';

type Open =
  | { kind: 'new' }
  | { kind: 'edit'; zone: AdminZone }
  | { kind: 'activate' | 'deactivate' | 'pause' | 'resume'; zone: AdminZone };

/** The city's delivery zones with their status commands (doc 16 §9.2–9.3). */
export function ZonesSection({ city }: { city: AdminCity }) {
  const { t } = useTranslation(['admin', 'common', 'errors']);
  const fmt = useFormatters();
  const zones = useZones(city.id);
  const [open, setOpen] = useState<Open | null>(null);
  const items = zones.data?.items ?? [];
  const codeOf = (id: string | null) =>
    (id && items.find((z) => z.id === id)?.code) || t('admin:geography.noZone');
  return (
    <section aria-labelledby="zones-heading" className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 id="zones-heading" className="text-lg font-semibold text-fg">
          {t('admin:geography.zones')}
        </h2>
        <Button variant="secondary" onClick={() => setOpen({ kind: 'new' })}>
          {t('admin:geography.newZone')}
        </Button>
      </div>
      {zones.isPending ? (
        <SkeletonList rows={3} />
      ) : zones.isError ? (
        <ErrorState error={zones.error} onRetry={() => void zones.refetch()} />
      ) : items.length === 0 ? (
        <p className="rounded-lg border border-border-subtle bg-surface p-6 text-fg-muted">
          {t('admin:geography.noZones')}
        </p>
      ) : (
        <div className="overflow-x-auto rounded-lg border border-border-subtle bg-surface">
          <table className="w-full min-w-[44rem] text-start text-sm">
            <thead className="bg-surface-muted text-fg-muted">
              <tr>
                <th scope="col" className="px-3 py-2 text-start font-semibold">
                  {t('admin:geography.columns.zone')}
                </th>
                <th scope="col" className="px-3 py-2 text-start font-semibold">
                  {t('admin:geography.columns.status')}
                </th>
                <th scope="col" className="px-3 py-2 text-end font-semibold">
                  {t('admin:geography.columns.area')}
                </th>
                <th scope="col" className="px-3 py-2 text-end font-semibold">
                  {t('admin:geography.columns.outlets')}
                </th>
                <th scope="col" className="px-3 py-2 text-start font-semibold">
                  {t('admin:geography.columns.fee')}
                </th>
                <th scope="col" className="px-3 py-2 text-end font-semibold">
                  <span className="sr-only">{t('admin:geography.columns.actions')}</span>
                </th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border-subtle">
              {items.map((z) => (
                <tr key={z.id}>
                  <th scope="row" className="px-3 py-2 text-start">
                    <span className="block font-semibold text-fg">{z.name}</span>
                    <span className="block text-fg-muted">{z.code}</span>
                  </th>
                  <td className="px-3 py-2">
                    <ZoneStatusBadge zone={z} />
                    {z.paused && z.pausedUntil && (
                      <span className="mt-1 block text-fg-muted">
                        {t('admin:geography.pausedUntil', {
                          time: fmt.dateTime(z.pausedUntil),
                          reason: t(`admin:geography.pauseReasons.${z.pauseReason ?? 'OTHER'}`),
                        })}
                      </span>
                    )}
                  </td>
                  <td className="px-3 py-2 text-end text-fg tabular-nums">
                    {t('admin:geography.km2', { value: fmt.number(z.areaKm2) })}
                  </td>
                  <td className="px-3 py-2 text-end text-fg tabular-nums">
                    {fmt.number(z.activeOutlets)}
                  </td>
                  <td className="px-3 py-2 text-fg">
                    {t(z.hasFeeConfig ? 'admin:geography.yes' : 'admin:geography.no')}
                  </td>
                  <td className="px-3 py-2">
                    <div className="flex flex-wrap justify-end gap-2">
                      <Button
                        size="sm"
                        variant="secondary"
                        aria-label={t('admin:geography.editZone', { name: z.name })}
                        onClick={() => setOpen({ kind: 'edit', zone: z })}
                      >
                        {t('admin:geography.edit')}
                      </Button>
                      {commandsFor(z).map((kind) => (
                        <Button
                          key={kind}
                          size="sm"
                          variant={kind === 'deactivate' ? 'danger' : 'secondary'}
                          aria-label={t(`admin:geography.commandFor.${kind}`, { name: z.name })}
                          onClick={() => setOpen({ kind, zone: z })}
                        >
                          {t(`admin:geography.commands.${kind}`)}
                        </Button>
                      ))}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {open?.kind === 'new' && (
        <ZoneDialog city={city} codeOf={codeOf} onClose={() => setOpen(null)} />
      )}
      {open?.kind === 'edit' && (
        <ZoneDialog city={city} zone={open.zone} codeOf={codeOf} onClose={() => setOpen(null)} />
      )}
      {open && open.kind !== 'new' && open.kind !== 'edit' && (
        <CommandDialog
          kind={open.kind}
          zone={open.zone}
          codeOf={codeOf}
          onClose={() => setOpen(null)}
        />
      )}
    </section>
  );
}

function commandsFor(z: AdminZone): ('activate' | 'deactivate' | 'pause' | 'resume')[] {
  if (z.status !== 'ACTIVE') return ['activate'];
  return z.paused ? ['resume', 'deactivate'] : ['pause', 'deactivate'];
}

function CommandDialog({
  kind,
  zone,
  codeOf,
  onClose,
}: {
  kind: 'activate' | 'deactivate' | 'pause' | 'resume';
  zone: AdminZone;
  codeOf: (id: string | null) => string;
  onClose: () => void;
}) {
  const { t } = useTranslation(['admin', 'common', 'errors']);
  const stepUp = useStepUp();
  const command = useZoneCommand(stepUp.run);
  const [key] = useState(newIdempotencyKey);
  const run = (c: ZoneCommand) =>
    command.mutate(
      { id: zone.id, command: c, key },
      {
        onSuccess: (z) => {
          onClose();
          const moved = z.outletChanges ?? [];
          toast({
            title: t(`admin:geography.done.${kind}`, { name: z.name }),
            description: moved.length
              ? t('admin:geography.outletsMoved', {
                  count: moved.length,
                  names: moved
                    .map((m) => `${m.name} (${codeOf(m.fromZoneId)} → ${codeOf(m.toZoneId)})`)
                    .join(', '),
                })
              : undefined,
            tone: 'success',
          });
        },
      },
    );
  const missing = missingOf(command.error);
  const error = missing.length
    ? missing.map((m) => t([`admin:geography.missing.${m}`, 'errors:generic'])).join(' ')
    : failure(command.error, t);
  if (kind === 'pause')
    return (
      <PauseDialog
        zone={zone}
        pending={command.isPending}
        error={error}
        onConfirm={(body) => run({ kind: 'pause', body })}
        onClose={onClose}
      />
    );
  if (kind === 'deactivate')
    return (
      <>
        {stepUp.dialog}
        <ReasonDialog
          title={t('admin:geography.deactivateTitle', { name: zone.name })}
          description={t('admin:geography.deactivateHint')}
          textLabel={t('admin:geography.reason')}
          minLength={3}
          confirmLabel={t('admin:geography.commands.deactivate')}
          danger
          pending={command.isPending}
          error={error}
          onConfirm={(v) => run({ kind: 'deactivate', reason: v.text })}
          onClose={onClose}
        />
      </>
    );
  return (
    <ConfirmDialog
      title={t(`admin:geography.confirm.${kind}`, { name: zone.name })}
      description={t(`admin:geography.confirmHint.${kind}`)}
      confirmLabel={t(`admin:geography.commands.${kind}`)}
      pending={command.isPending}
      error={error}
      onConfirm={() => run({ kind })}
      onClose={onClose}
    />
  );
}
