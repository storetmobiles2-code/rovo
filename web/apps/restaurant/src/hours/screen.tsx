import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Plus, Trash2 } from 'lucide-react';
import { type FormEvent, useState } from 'react';
import {
  type ApiError,
  ifMatch,
  type OperatingDay,
  type PartnerRestaurant,
  qk,
  unwrap,
} from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';
import { useTranslation } from '@rovo/i18n';
import { Button, IconButton, Input, Switch, toast } from '@rovo/ui';
import { Protected } from '../guard';
import { errorMessage } from '../lib/errors';
import { Screen } from '../lib/screen';
import { WithOutlet } from '../outlet/current';

const DAYS = [1, 2, 3, 4, 5, 6, 7] as const;
const MAX_SLOTS = 3;

interface Slot {
  opensAt: string;
  closesAt: string;
}
interface Day {
  open: boolean;
  slots: Slot[];
}

const DEFAULT_SLOT: Slot = { opensAt: '10:00', closesAt: '22:00' };

function fromWeek(hours: readonly OperatingDay[]): Day[] {
  return DAYS.map((d) => {
    const slots = hours.find((h) => h.dayOfWeek === d)?.slots ?? [];
    return slots.length
      ? { open: true, slots: slots.map((s) => ({ opensAt: s.opensAt, closesAt: s.closesAt })) }
      : { open: false, slots: [DEFAULT_SLOT] };
  });
}

/** Weekly opening hours (doc 05 §4): up to 3 windows a day; only the last may run past midnight. */
export function HoursScreen() {
  const { t } = useTranslation('restaurant');
  return (
    <Protected>
      <Screen title={t('screens.hours.title')} testId="hours-screen">
        <WithOutlet>{(outlet) => <HoursForm key={outlet.version} outlet={outlet} />}</WithOutlet>
      </Screen>
    </Protected>
  );
}

function HoursForm({ outlet }: { outlet: PartnerRestaurant }) {
  const { t } = useTranslation('restaurant');
  const { api } = useApiClient();
  const queryClient = useQueryClient();
  const [week, setWeek] = useState<Day[]>(() => fromWeek(outlet.hours));
  const owner = outlet.myRole === 'RESTAURANT_OWNER';
  const dayName = (d: number) => t(`hours.days.${d}`);

  const save = useMutation<PartnerRestaurant, ApiError, Day[]>({
    mutationFn: (days) =>
      unwrap(
        api.PUT('/partner/restaurants/{restaurantId}/operating-hours', {
          params: {
            path: { restaurantId: outlet.id },
            header: { 'If-Match': ifMatch(outlet.version) },
          },
          body: { week: days.map((d, i) => ({ dayOfWeek: i + 1, slots: d.open ? d.slots : [] })) },
        }),
      ),
    onSuccess: (r) => {
      queryClient.setQueryData(qk.partner.restaurant(r.id), r);
      void queryClient.invalidateQueries({ queryKey: qk.partner.restaurants(), exact: true });
      toast({ title: t('hours.saved'), tone: 'success' });
    },
  });

  // Field errors name the day as `week[i]...`; show each under its day.
  const dayErrors: Record<number, string> = {};
  for (const fe of save.error?.fieldErrors ?? []) {
    const m = /^week\[(\d+)\]/.exec(fe.field);
    const index = m ? Number(m[1]) : -1;
    if (index >= 0 && index < 7)
      dayErrors[index] ??= t([`hours.fieldErrors.${fe.code}`, 'errors:VALIDATION_FAILED'], {
        day: dayName(index + 1),
      });
  }
  const generalError =
    save.error && Object.keys(dayErrors).length === 0 ? errorMessage(save.error, t) : null;

  const update = (i: number, fn: (d: Day) => Day) =>
    setWeek((w) => w.map((d, j) => (j === i ? fn(d) : d)));
  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    save.mutate(week);
  };

  return (
    <form noValidate onSubmit={onSubmit} className="flex flex-col gap-4">
      <p className="text-fg">{t('hours.intro')}</p>
      {!owner && (
        <p role="status" className="rounded-md bg-surface-muted p-3 text-fg">
          {t('outlet.ownerOnly')}
        </p>
      )}
      {generalError && (
        <p role="alert" className="rounded-md bg-danger-bg p-3 font-medium text-danger">
          {generalError}
        </p>
      )}
      <ul className="flex flex-col gap-3">
        {week.map((day, i) => (
          <li key={i} className="rounded-lg border border-border-subtle bg-surface p-4 shadow-card">
            <Switch
              label={t('hours.open', { day: dayName(i + 1) })}
              description={day.open ? undefined : t('hours.closed')}
              checked={day.open}
              disabled={!owner}
              onCheckedChange={(open) => update(i, (d) => ({ ...d, open }))}
            />
            {day.open && (
              <div className="mt-3 flex flex-col gap-3">
                {day.slots.map((slot, n) => (
                  <fieldset key={n} className="flex flex-wrap items-end gap-3">
                    <legend className="sr-only">
                      {t('hours.slot', { day: dayName(i + 1), n: n + 1 })}
                    </legend>
                    <Input
                      type="time"
                      label={t('hours.opensAt')}
                      value={slot.opensAt}
                      disabled={!owner}
                      containerClassName="min-w-32 flex-1"
                      onChange={(e) =>
                        update(i, (d) => ({
                          ...d,
                          slots: d.slots.map((s, k) =>
                            k === n ? { ...s, opensAt: e.target.value } : s,
                          ),
                        }))
                      }
                    />
                    <Input
                      type="time"
                      label={t('hours.closesAt')}
                      value={slot.closesAt}
                      disabled={!owner}
                      containerClassName="min-w-32 flex-1"
                      onChange={(e) =>
                        update(i, (d) => ({
                          ...d,
                          slots: d.slots.map((s, k) =>
                            k === n ? { ...s, closesAt: e.target.value } : s,
                          ),
                        }))
                      }
                    />
                    {owner && day.slots.length > 1 && (
                      <IconButton
                        label={t('hours.removeSlot', { day: dayName(i + 1), n: n + 1 })}
                        onClick={() =>
                          update(i, (d) => ({ ...d, slots: d.slots.filter((_, k) => k !== n) }))
                        }
                      >
                        <Trash2 />
                      </IconButton>
                    )}
                  </fieldset>
                ))}
                {owner && day.slots.length < MAX_SLOTS && (
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    className="self-start"
                    leadingIcon={<Plus aria-hidden />}
                    onClick={() =>
                      update(i, (d) => ({
                        ...d,
                        slots: [...d.slots, { opensAt: '18:00', closesAt: '23:00' }],
                      }))
                    }
                  >
                    {t('hours.addSlot')}
                  </Button>
                )}
              </div>
            )}
            {dayErrors[i] && (
              <p role="alert" className="mt-2 text-sm font-medium text-danger">
                {dayErrors[i]}
              </p>
            )}
          </li>
        ))}
      </ul>
      <p className="text-sm text-fg-muted">{t('hours.overnightHint')}</p>
      {owner && (
        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            variant="secondary"
            onClick={() =>
              setWeek((w) =>
                w.map(() => ({ open: w[0]!.open, slots: w[0]!.slots.map((s) => ({ ...s })) })),
              )
            }
          >
            {t('hours.copyMonday')}
          </Button>
          <Button type="submit" loading={save.isPending}>
            {t('hours.save')}
          </Button>
        </div>
      )}
    </form>
  );
}
