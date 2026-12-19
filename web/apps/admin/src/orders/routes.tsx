import { getRouteApi } from '@tanstack/react-router';
import { RequireScreenRole } from '../guard';
import { ReportsScreen } from '../reports/cash';
import type { AdminScreen } from '../screens';
import { OrdersScreen } from './board';
import { OrderDetailScreen } from './detail';

const detail = getRouteApi('/console/orders/$orderId');

export function OrdersRoute({ screen }: { screen: AdminScreen }) {
  return (
    <RequireScreenRole roles={screen.roles}>
      <OrdersScreen />
    </RequireScreenRole>
  );
}

export function OrderDetailRoute({ screen }: { screen: AdminScreen }) {
  const { orderId } = detail.useParams();
  return (
    <RequireScreenRole roles={screen.roles}>
      <OrderDetailScreen orderId={orderId} />
    </RequireScreenRole>
  );
}

export function ReportsRoute({ screen }: { screen: AdminScreen }) {
  return (
    <RequireScreenRole roles={screen.roles}>
      <ReportsScreen />
    </RequireScreenRole>
  );
}
