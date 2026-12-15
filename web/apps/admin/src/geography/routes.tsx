import { RequireScreenRole } from '../guard';
import type { AdminScreen } from '../screens';
import { GeographyScreen } from './screen';

export function ZonesRoute({ screen }: { screen: AdminScreen }) {
  return (
    <RequireScreenRole roles={screen.roles}>
      <GeographyScreen />
    </RequireScreenRole>
  );
}
