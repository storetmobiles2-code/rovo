import { ExternalLink, Mail, MessageCircle, Phone } from 'lucide-react';
import type { ReactNode } from 'react';
import type { ClientConfig } from '@rovo/api-client';
import { useTranslation } from '@rovo/i18n';
import { Button, Card, ErrorState, SkeletonList } from '@rovo/ui';
import { formatIndianMobile } from '@rovo/utils';
import { useClientConfig } from './client-config';

/** `wa.me` link that opens a chat with the message already typed. */
export function whatsappLink(phone: string, message: string): string {
  return `https://wa.me/${phone.replace(/\D/g, '')}?text=${encodeURIComponent(message)}`;
}

function LoadedConfig({ children }: { children: (config: ClientConfig) => ReactNode }) {
  const { ready } = useTranslation('account');
  const config = useClientConfig();
  if (!ready || config.isPending) return <SkeletonList rows={2} />;
  if (config.isError) return <ErrorState error={config.error} onRetry={() => void config.refetch()} />;
  return children(config.data);
}

/**
 * Call, WhatsApp and email buttons for customer care. The numbers come from the server's
 * configuration; when none is published yet the card says so rather than showing a stand-in.
 */
export function SupportContact({ message }: { message: string }) {
  const { t } = useTranslation('account');
  return (
    <Card as="section" aria-labelledby="support-heading" className="flex flex-col gap-3" data-testid="support-contact">
      <h2 id="support-heading" className="text-lg font-semibold text-fg">
        {t('support.title')}
      </h2>
      <LoadedConfig>
        {({ support }) =>
          support.phone || support.whatsapp || support.email ? (
            <>
              {support.whatsapp && (
                <Button asChild fullWidth>
                  <a href={whatsappLink(support.whatsapp, message)} target="_blank" rel="noopener noreferrer" data-testid="support-whatsapp">
                    <MessageCircle aria-hidden className="size-5" />
                    {t('support.whatsapp')}
                  </a>
                </Button>
              )}
              {support.phone && (
                <Button asChild fullWidth variant={support.whatsapp ? 'secondary' : 'primary'}>
                  <a href={`tel:${support.phone}`} data-testid="support-call">
                    <Phone aria-hidden className="size-5" />
                    {t('support.call', { phone: formatIndianMobile(support.phone) })}
                  </a>
                </Button>
              )}
              {support.email && (
                <Button asChild fullWidth variant="secondary">
                  <a href={`mailto:${support.email}?subject=${encodeURIComponent(message)}`} data-testid="support-email">
                    <Mail aria-hidden className="size-5" />
                    {t('support.email')}
                  </a>
                </Button>
              )}
              {support.hours && <p className="text-sm text-fg-muted">{t('support.hours', { hours: support.hours })}</p>}
            </>
          ) : (
            <p className="text-sm text-fg-muted" data-testid="support-missing">
              {t('support.missing')}
            </p>
          )
        }
      </LoadedConfig>
    </Card>
  );
}

function Detail({ label, value, href }: { label: string; value: string | null; href?: string }) {
  const { t } = useTranslation('account');
  return (
    <div className="flex flex-col">
      <dt className="text-sm text-fg-muted">{label}</dt>
      <dd className="whitespace-pre-line text-fg">
        {value === null ? t('company.missing') : href ? <a href={href} className="font-semibold text-link underline">{value}</a> : value}
      </dd>
    </div>
  );
}

/** Company identity, customer care and grievance officer, as consumer law asks (doc 09 LEG-CP-001/002). */
export function CompanyDetails() {
  const { t } = useTranslation('account');
  const tel = (v: string | null) => (v ? `tel:${v}` : undefined);
  const mail = (v: string | null) => (v ? `mailto:${v}` : undefined);
  return (
    <LoadedConfig>
      {({ company, support, grievanceOfficer: officer }) => (
        <>
          <Card as="section" aria-labelledby="company-heading" className="flex flex-col gap-3" data-testid="company-details">
            <h2 id="company-heading" className="text-lg font-semibold text-fg">
              {t('company.title')}
            </h2>
            <dl className="flex flex-col gap-3">
              <Detail label={t('company.legalName')} value={company.legalName} />
              <Detail label={t('company.address')} value={company.address} />
              {/* Only a registered company has a CIN, so an unset one is left out, not "missing". */}
              {company.cin && <Detail label={t('company.cin')} value={company.cin} />}
              <Detail label={t('company.gstin')} value={company.gstin} />
              <Detail label={t('company.fssai')} value={company.fssaiLicenseNo} />
              <Detail label={t('company.carePhone')} value={support.phone} href={tel(support.phone)} />
              <Detail label={t('company.careEmail')} value={support.email} href={mail(support.email)} />
            </dl>
          </Card>
          <Card as="section" aria-labelledby="grievance-heading" className="flex flex-col gap-3" data-testid="grievance-officer">
            <h2 id="grievance-heading" className="text-lg font-semibold text-fg">
              {t('grievance.title')}
            </h2>
            <p className="text-sm text-fg-muted">{t('grievance.body')}</p>
            <dl className="flex flex-col gap-3">
              <Detail label={t('grievance.name')} value={officer.name} />
              <Detail label={t('grievance.designation')} value={officer.designation} />
              <Detail label={t('grievance.phone')} value={officer.phone} href={tel(officer.phone)} />
              <Detail label={t('grievance.email')} value={officer.email} href={mail(officer.email)} />
            </dl>
          </Card>
        </>
      )}
    </LoadedConfig>
  );
}

/** Links to the public legal pages, for the partner apps (the pages live on the customer site). */
export function LegalLinks() {
  const { t } = useTranslation('account');
  return (
    <LoadedConfig>
      {({ legalLinks }) => (
        <Card as="section" aria-labelledby="legal-links-heading" className="flex flex-col gap-1" data-testid="legal-links">
          <h2 id="legal-links-heading" className="text-lg font-semibold text-fg">
            {t('legal.title')}
          </h2>
          <ul className="flex flex-col">
            {(['privacy', 'terms', 'contact', 'deleteAccount'] as const).map((doc) =>
              legalLinks[doc] ? (
                <li key={doc}>
                  <a
                    href={legalLinks[doc]}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="flex min-h-11 items-center justify-between gap-2 font-semibold text-link"
                  >
                    {t(`legal.${doc}`)}
                    <ExternalLink aria-hidden className="size-4" />
                  </a>
                </li>
              ) : null,
            )}
          </ul>
        </Card>
      )}
    </LoadedConfig>
  );
}
