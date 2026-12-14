import { getRouteApi } from '@tanstack/react-router';
import { MenuItemScreen } from '../menu/item';

// Hours and menu route components, loaded as one lazy chunk. Kept apart so router.ts stays
// JSX-free.

export { HoursScreen } from '../hours/screen';
export { MenuScreen } from '../menu/screen';

const editItem = getRouteApi('/menu/items/$itemId');

export function NewItemRoute() {
  return <MenuItemScreen />;
}
export function EditItemRoute() {
  return <MenuItemScreen itemId={editItem.useParams().itemId} />;
}
