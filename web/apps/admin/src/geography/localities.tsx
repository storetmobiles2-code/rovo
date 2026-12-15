import { type FormEvent, useState } from 'react';
import type { AdminCity, AdminLocality } from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';
import { Button, Checkbox, Dialog, ErrorState, Input, SkeletonList, toast } from '@rovo/ui';
import { newIdempotencyKey } from '@rovo/utils';
import { useLocalities, useSaveLocality } from './api';
import { failure, splitList } from './util';

/** Named areas customers search for and that addresses snap to (doc 16 §7). */
export function LocalitiesSection({ city }: { city: AdminCity }) {
  const { t } = useTranslation(['admin', 'common']);
  const [draft, setDraft] = useState('');
  const [q, setQ] = useState('');
  const [open, setOpen] = useState<{ locality?: AdminLocality } | null>(null);
  const list = useLocalities(city.id, q);
  const onSearch = (e: FormEvent) => {
    e.preventDefault();
    setQ(draft.trim());
  };
  const items = list.data?.items ?? [];
  return (
    <section aria-labelledby="localities-heading" className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 id="localities-heading" className="text-lg font-semibold text-fg">
          {t('admin:geography.localities')}
        </h2>
        <Button variant="secondary" onClick={() => setOpen({})}>
          {t('admin:geography.newLocality')}
        </Button>
      </div>
      <form onSubmit={onSearch} role="search" className="flex flex-wrap items-end gap-3">
        <Input
          label={t('admin:geography.searchLocalities')}
          type="search"
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          containerClassName="w-full flex-1 sm:w-auto"
        />
        <Button type="submit" variant="secondary">
          {t('admin:geography.search')}
        </Button>
      </form>
      {list.isPending ? (
        <SkeletonList rows={3} />
      ) : list.isError ? (
        <ErrorState error={list.error} onRetry={() => void list.refetch()} />
      ) : items.length === 0 ? (
        <p className="rounded-lg border border-border-subtle bg-surface p-6 text-fg-muted">
          {t(q ? 'admin:geography.noLocalityMatch' : 'admin:geography.noLocalities')}
        </p>
      ) : (
        <div className="overflow-x-auto rounded-lg border border-border-subtle bg-surface">
          <table className="w-full min-w-[36rem] text-start text-sm">
            <thead className="bg-surface-muted text-fg-muted">
              <tr>
                <th scope="col" className="px-3 py-2 text-start font-semibold">
                  {t('admin:geography.columns.locality')}
                </th>
                <th scope="col" className="px-3 py-2 text-start font-semibold">
                  {t('admin:geography.columns.pinCodes')}
                </th>
                <th scope="col" className="px-3 py-2 text-start font-semibold">
                  {t('admin:geography.columns.shown')}
                </th>
                <th scope="col" className="px-3 py-2 text-end font-semibold">
                  <span className="sr-only">{t('admin:geography.columns.actions')}</span>
                </th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border-subtle">
              {items.map((l) => (
                <tr key={l.id}>
                  <th scope="row" className="px-3 py-2 text-start">
                    <span className="block font-semibold text-fg">{l.name}</span>
                    <span className="block text-fg-muted">{l.slug}</span>
                  </th>
                  <td className="px-3 py-2 text-fg">{l.pinCodes.join(', ') || '–'}</td>
                  <td className="px-3 py-2 text-fg">
                    {t(l.isActive ? 'admin:geography.yes' : 'admin:geography.no')}
                  </td>
                  <td className="px-3 py-2 text-end">
                    <Button
                      size="sm"
                      variant="secondary"
                      aria-label={t('admin:geography.editLocality', { name: l.name })}
                      onClick={() => setOpen({ locality: l })}
                    >
                      {t('admin:geography.edit')}
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {open && (
        <LocalityDialog city={city} locality={open.locality} onClose={() => setOpen(null)} />
      )}
    </section>
  );
}

function LocalityDialog({
  city,
  locality,
  onClose,
}: {
  city: AdminCity;
  locality?: AdminLocality;
  onClose: () => void;
}) {
  const { t } = useTranslation(['admin', 'common', 'errors']);
  const save = useSaveLocality();
  const [key] = useState(newIdempotencyKey);
  const [name, setName] = useState(locality?.name ?? '');
  const [nameTe, setNameTe] = useState(locality?.nameI18n.te ?? '');
  const [slug, setSlug] = useState(locality?.slug ?? '');
  const [pins, setPins] = useState(locality?.pinCodes.join(', ') ?? '');
  const [aliases, setAliases] = useState(locality?.searchAliases.join(', ') ?? '');
  const [lat, setLat] = useState(String(locality?.centroid.lat ?? city.centroid.lat));
  const [lng, setLng] = useState(String(locality?.centroid.lng ?? city.centroid.lng));
  const [isActive, setIsActive] = useState(locality?.isActive ?? true);
  const [errors, setErrors] = useState<Record<string, string>>({});

  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    const required = t('admin:geography.fieldErrors.REQUIRED');
    const next: Record<string, string> = {};
    if (!name.trim()) next.name = required;
    if (!/^[a-z0-9-]{2,60}$/.test(slug)) next.slug = t('admin:geography.slugHint');
    const pinCodes = splitList(pins);
    if (pinCodes.some((p) => !/^[1-9][0-9]{5}$/.test(p)))
      next.pins = t('admin:geography.fieldErrors.PATTERN');
    const la = Number(lat);
    const ln = Number(lng);
    if (!lat.trim() || !Number.isFinite(la) || la < -90 || la > 90)
      next.lat = t('admin:geography.fieldErrors.INVALID_LOCATION');
    if (!lng.trim() || !Number.isFinite(ln) || ln < -180 || ln > 180)
      next.lng = t('admin:geography.fieldErrors.INVALID_LOCATION');
    setErrors(next);
    if (Object.keys(next).length) return;
    const body = {
      name: name.trim(),
      nameI18n: { en: name.trim(), ...(nameTe.trim() ? { te: nameTe.trim() } : {}) },
      slug,
      pinCodes,
      searchAliases: splitList(aliases),
      centroid: { lat: la, lng: ln },
      isActive,
    };
    const done = (l: AdminLocality) => {
      onClose();
      toast({
        title: t(locality ? 'admin:geography.localitySaved' : 'admin:geography.localityCreated', {
          name: l.name,
        }),
        tone: 'success',
      });
    };
    if (locality) save.mutate({ kind: 'update', locality, body }, { onSuccess: done });
    else
      save.mutate({ kind: 'create', key, body: { cityId: city.id, ...body } }, { onSuccess: done });
  };

  const error = failure(save.error, t);
  return (
    <Dialog
      open
      onOpenChange={(o) => {
        if (!o) onClose();
      }}
      title={
        locality
          ? t('admin:geography.editLocalityTitle', { name: locality.name })
          : t('admin:geography.newLocality')
      }
      description={t('admin:geography.localityHint', { city: city.name })}
      className="max-h-[92vh] w-[min(94vw,36rem)] overflow-y-auto"
    >
      <form noValidate onSubmit={onSubmit} className="flex flex-col gap-4">
        <div className="grid gap-4 sm:grid-cols-2">
          <Input
            label={t('admin:geography.fields.name')}
            value={name}
            maxLength={120}
            onChange={(e) => setName(e.target.value)}
            error={errors.name}
          />
          <Input
            label={t('admin:geography.nameTe')}
            lang="te"
            value={nameTe}
            maxLength={120}
            onChange={(e) => setNameTe(e.target.value)}
          />
          <Input
            label={t('admin:geography.fields.slug')}
            hint={t('admin:geography.slugHint')}
            value={slug}
            maxLength={60}
            onChange={(e) => setSlug(e.target.value.toLowerCase())}
            error={errors.slug}
          />
          <Input
            label={t('admin:geography.fields.pinCodes')}
            hint={t('admin:geography.listHint')}
            inputMode="numeric"
            value={pins}
            onChange={(e) => setPins(e.target.value)}
            error={errors.pins}
          />
          <Input
            label={t('admin:geography.latitude')}
            inputMode="decimal"
            value={lat}
            onChange={(e) => setLat(e.target.value)}
            error={errors.lat}
          />
          <Input
            label={t('admin:geography.longitude')}
            inputMode="decimal"
            value={lng}
            onChange={(e) => setLng(e.target.value)}
            error={errors.lng}
          />
        </div>
        <Input
          label={t('admin:geography.fields.searchAliases')}
          hint={t('admin:geography.aliasesHint')}
          value={aliases}
          onChange={(e) => setAliases(e.target.value)}
        />
        <Checkbox
          label={t('admin:geography.showToCustomers')}
          checked={isActive}
          onCheckedChange={setIsActive}
        />
        {error && (
          <p role="alert" className="font-medium text-danger">
            {error}
          </p>
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <Button type="button" variant="secondary" onClick={onClose}>
            {t('common:actions.cancel')}
          </Button>
          <Button type="submit" loading={save.isPending}>
            {t('admin:geography.save')}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}
