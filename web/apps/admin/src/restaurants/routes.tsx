import { getRouteApi } from '@tanstack/react-router';
import { RequireScreenRole } from '../guard';
import type { AdminScreen } from '../screens';
import { RestaurantDetailScreen } from './detail';
import { RestaurantsScreen } from './list';

const detail = getRouteApi('/console/restaurants/$restaurantId');

export function RestaurantsRoute({ screen }: { screen: AdminScreen }) {
  return (
    <RequireScreenRole roles={screen.roles}>
      <RestaurantsScreen />
    </RequireScreenRole>
  );
}

export function RestaurantDetailRoute({ screen }: { screen: AdminScreen }) {
  const { restaurantId } = detail.useParams();
  return (
    <RequireScreenRole roles={screen.roles}>
      <RestaurantDetailScreen restaurantId={restaurantId} />
    </RequireScreenRole>
  );
}
