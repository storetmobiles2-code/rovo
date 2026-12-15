import { isApiError } from '@rovo/api-client';
import { isStepUpCancelled } from '../step-up';

type Translate = (key: string[]) => string;

/** A translated message for a failed write, or null when there is nothing to show. */
export function failure(error: unknown, t: Translate): string | null {
  if (!error || isStepUpCancelled(error)) return null;
  if (isApiError(error)) {
    const field = error.fieldErrors[0];
    if (field) {
      const label = t([`admin:geography.fields.${field.field}`, 'admin:geography.fields.other']);
      const problem = t([
        `admin:geography.fieldErrors.${field.code}`,
        'admin:geography.fieldErrors.INVALID',
      ]);
      return `${label}: ${problem}`;
    }
    return t([`errors:${error.code}`, 'errors:generic']);
  }
  return t(['errors:generic']);
}

/** The `missing` list of a 422 LIVE or activation gate, e.g. ['ACTIVE_ZONE', 'FEE_CONFIG']. */
export function missingOf(error: unknown): string[] {
  return isApiError(error) && Array.isArray(error.problem.missing)
    ? (error.problem.missing as string[])
    : [];
}

/** Splits a comma or newline separated list, dropping blanks. */
export function splitList(text: string): string[] {
  return text
    .split(/[,\n]/)
    .map((s) => s.trim())
    .filter(Boolean);
}
