import { Link, useNavigate, useParams, useRouter } from '@tanstack/react-router';
import { useFormatters, useTranslation } from '@rovo/i18n';
import { CompanyDetails } from '@rovo/shell/account';
import { Button, Card, SkeletonList } from '@rovo/ui';
import { RowLink } from '../account/row';
import { Screen } from '../lib/screen';
import { NotFound } from '../not-found';

/**
 * Public legal pages. The texts are in the `legal` catalog and are DRAFTS until a lawyer has
 * approved them: see docs/runbooks/legal-pages.md before changing one, and move its date here.
 */
const DOCS = {
  privacy: { text: 'privacy', updated: '2026-12-23' },
  terms: { text: 'terms', updated: '2026-12-23' },
  refunds: { text: 'refunds', updated: '2026-12-23' },
  contact: { text: 'contact', updated: '2026-12-23' },
  // Google Play asks for a page that works without the app; the address is in the store listing.
  'delete-account': { text: 'deleteAccount', updated: '2026-12-23' },
} as const;
type Doc = keyof typeof DOCS;
const ORDER = Object.keys(DOCS) as Doc[];

interface Section {
  h: string;
  p?: string[];
  li?: string[];
}

export function LegalScreen() {
  const { doc } = useParams({ from: '/legal/$doc' });
  return Object.hasOwn(DOCS, doc) ? <LegalDoc doc={doc as Doc} /> : <NotFound />;
}

function LegalDoc({ doc }: { doc: Doc }) {
  const { t, ready } = useTranslation('legal');
  const { text, updated } = DOCS[doc];
  const { t: tc } = useTranslation('customer');
  const fmt = useFormatters();
  const navigate = useNavigate();
  const { history } = useRouter();
  // Store listings link straight here, so there may be nothing to go back to.
  const back = () => (history.canGoBack() ? history.back() : void navigate({ to: '/' }));

  if (!ready) {
    return (
      <Screen title={tc('screens.legal.title')} testId="legal-screen" onBack={back}>
        <SkeletonList rows={6} />
      </Screen>
    );
  }
  const sections = Object.entries(t(`${text}.sections`, { returnObjects: true }) as Record<string, Section>);
  return (
    <Screen title={t(`${text}.title`)} testId="legal-screen" onBack={back}>
      <article className="flex max-w-prose flex-col gap-5">
        <div className="flex flex-col gap-2">
          <p className="text-sm text-fg-muted">{t('updated', { date: fmt.date(updated) })}</p>
          <p className="text-fg">{t(`${text}.intro`)}</p>
        </div>
        {sections.map(([key, s]) => (
          <section key={key} className="flex flex-col gap-2">
            <h2 className="text-lg font-semibold text-fg">{s.h}</h2>
            {s.li && (
              <ul className="flex list-disc flex-col gap-1 pl-5 text-fg">
                {s.li.map((line) => (
                  <li key={line}>{line}</li>
                ))}
              </ul>
            )}
            {s.p?.map((line) => (
              <p key={line} className="text-fg">
                {line}
              </p>
            ))}
          </section>
        ))}
      </article>
      {doc === 'delete-account' && (
        <Button asChild variant="danger">
          <Link to="/account/privacy" data-testid="legal-delete-account">
            {t('deleteAccount.action')}
          </Link>
        </Button>
      )}
      <CompanyDetails />
      <nav aria-label={t('more')}>
        <Card>
          <ul className="flex flex-col">
          {ORDER.filter((d) => d !== doc).map((d) => (
            <RowLink key={d} to="/legal/$doc" params={{ doc: d }} testId={`legal-link-${d}`}>
              {t(`${DOCS[d].text}.title`)}
            </RowLink>
          ))}
          </ul>
        </Card>
      </nav>
    </Screen>
  );
}
