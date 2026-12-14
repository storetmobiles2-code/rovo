import { getRouteApi } from '@tanstack/react-router';
import { ApplicationScreen } from './application';
import { DocumentsScreen } from './documents';
import { EditApplicationScreen } from './form';

export { ApplicationsScreen } from './list';
export { NewApplicationScreen } from './form';
import { SubmitScreen } from './submit';

// Onboarding route components, loaded as one lazy chunk (applicants only; keeps the outlet
// app's first load small). Kept apart so router.ts stays JSX-free.

const application = getRouteApi('/onboarding/$restaurantId');
const details = getRouteApi('/onboarding/$restaurantId/details');
const documents = getRouteApi('/onboarding/$restaurantId/documents');
const submit = getRouteApi('/onboarding/$restaurantId/submit');

export function ApplicationRoute() {
  return <ApplicationScreen restaurantId={application.useParams().restaurantId} />;
}
export function DetailsRoute() {
  return <EditApplicationScreen restaurantId={details.useParams().restaurantId} />;
}
export function DocumentsRoute() {
  return <DocumentsScreen restaurantId={documents.useParams().restaurantId} />;
}
export function SubmitRoute() {
  return <SubmitScreen restaurantId={submit.useParams().restaurantId} />;
}
