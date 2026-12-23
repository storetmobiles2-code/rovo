import { useNavigate, useParams } from '@tanstack/react-router';
import { useTranslation } from '@rovo/i18n';
import { HelpPanel } from '@rovo/shell/account';
import { Card } from '@rovo/ui';
import { Protected } from '../guard';
import { QueryState, Screen } from '../lib/screen';
import { useOrder } from '../orders/api';

/** General help. Public, so someone who cannot log in can still reach customer care. */
export function HelpScreen() {
  const { t } = useTranslation('customer');
  const navigate = useNavigate();
  return (
    <Screen title={t('screens.help.title')} testId="help-screen" onBack={() => void navigate({ to: '/account' })}>
      <HelpPanel topic="customer" />
    </Screen>
  );
}

/** Help for one order: the order code is shown and already typed into the message. */
export function OrderHelpScreen() {
  return (
    <Protected>
      <OrderHelpBody />
    </Protected>
  );
}

function OrderHelpBody() {
  const { t } = useTranslation(['customer', 'account']);
  const navigate = useNavigate();
  const { orderId } = useParams({ from: '/orders/$orderId/help' });
  const order = useOrder(orderId);
  return (
    <Screen
      title={t('customer:screens.orderHelp.title')}
      testId="order-help-screen"
      onBack={() => void navigate({ to: '/orders/$orderId', params: { orderId } })}
    >
      {order.data ? (
        <>
          <Card className="flex flex-col" data-testid="order-help-code">
            <span className="text-sm text-fg-muted">{t('account:help.orderCode')}</span>
            <span className="text-xl font-semibold text-fg">{order.data.code}</span>
            <span className="text-sm text-fg-muted">{t('account:help.orderCodeHint')}</span>
          </Card>
          <HelpPanel topic="order" message={t('account:support.orderMessage', { code: order.data.code })} />
        </>
      ) : (
        <QueryState isPending={order.isPending} error={order.error} onRetry={() => void order.refetch()} />
      )}
    </Screen>
  );
}
