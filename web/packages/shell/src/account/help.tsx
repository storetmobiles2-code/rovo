import { useTranslation } from '@rovo/i18n';
import { Card, SkeletonList } from '@rovo/ui';
import { SupportContact } from './contact';

export type HelpTopic = 'order' | 'customer' | 'restaurant' | 'rider';

export interface HelpPanelProps {
  /** Which set of common answers to show. */
  topic: HelpTopic;
  /** Text already typed into the WhatsApp chat or email subject. */
  message?: string;
}

/** Common answers plus a way to reach a person. There is no ticket system at launch. */
export function HelpPanel({ topic, message }: HelpPanelProps) {
  const { t, ready } = useTranslation('account');
  if (!ready) return <SkeletonList rows={4} />;
  const answers = Object.entries(
    t(`faq.${topic}`, { returnObjects: true }) as Record<string, { q: string; a: string }>,
  );
  return (
    <>
      <SupportContact message={message ?? t('support.message')} />
      <Card as="section" aria-labelledby="faq-heading" className="flex flex-col gap-1" data-testid="help-faq">
        <h2 id="faq-heading" className="text-lg font-semibold text-fg">
          {t('faq.title')}
        </h2>
        {answers.map(([key, { q, a }]) => (
          <details key={key} className="border-b border-border last:border-b-0">
            <summary className="flex min-h-11 cursor-pointer items-center py-2 font-semibold text-fg">{q}</summary>
            <p className="pb-3 text-sm text-fg-muted">{a}</p>
          </details>
        ))}
      </Card>
    </>
  );
}
