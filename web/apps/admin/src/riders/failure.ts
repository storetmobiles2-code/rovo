import { isApiError } from '@rovo/api-client';
import { isStepUpCancelled } from '../step-up';

type Translate = (key: string[]) => string;

export function failure(error: unknown, t: Translate): string | null {
  if (!error || isStepUpCancelled(error)) return null;
  if (isApiError(error)) {
    const field = error.fieldErrors[0];
    if (field)
      return t([`admin:restaurantActions.fieldErrors.${field.code}`, 'errors:VALIDATION_FAILED']);
    return t([`errors:${error.code}`, 'errors:generic']);
  }
  return t(['errors:generic']);
}
