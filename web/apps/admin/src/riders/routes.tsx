import { getRouteApi } from '@tanstack/react-router';
import { DispatchScreen } from '../dispatch/board';
import { RequireScreenRole } from '../guard';
import type { AdminScreen } from '../screens';
import { RiderDetailScreen } from './detail';
import { RidersScreen } from './list';

const detail = getRouteApi('/console/riders/$riderId');

export function RidersRoute({ screen }: { screen: AdminScreen }) {
  return (
    <RequireScreenRole roles={screen.roles}>
      <RidersScreen />
    </RequireScreenRole>
  );
}

export function RiderDetailRoute({ screen }: { screen: AdminScreen }) {
  const { riderId } = detail.useParams();
  return (
    <RequireScreenRole roles={screen.roles}>
      <RiderDetailScreen riderId={riderId} />
    </RequireScreenRole>
  );
}

export function DispatchRoute({ screen }: { screen: AdminScreen }) {
  return (
    <RequireScreenRole roles={screen.roles}>
      <DispatchScreen />
    </RequireScreenRole>
  );
}
