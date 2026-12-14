import { isApiError } from '@rovo/api-client';

type Translate = (key: string[]) => string;

/**
 * Maps a 422 problem's `fieldErrors` to translated messages per field (doc 17 §7). Codes are
 * translated under `<prefix>.<CODE>`; server text is never shown raw.
 */
export function fieldMessages(
  error: unknown,
  t: Translate,
  prefix: string,
): Record<string, string> {
  if (!isApiError(error)) return {};
  const out: Record<string, string> = {};
  for (const fe of error.fieldErrors) {
    out[fe.field] ??= t([`${prefix}.${fe.code}`, 'errors:VALIDATION_FAILED']);
  }
  return out;
}

/** Message for a failed mutation that has no field to point at. */
export function errorMessage(error: unknown, t: Translate): string {
  if (isApiError(error)) return t([`errors:${error.code}`, 'errors:generic']);
  return t(['errors:generic']);
}

/** `missing` items on 422 KYC_INCOMPLETE (submit and approve). */
export function missingItems(error: unknown): string[] {
  if (!isApiError(error) || error.code !== 'KYC_INCOMPLETE') return [];
  const missing = error.problem.missing;
  return Array.isArray(missing) ? missing.filter((m): m is string => typeof m === 'string') : [];
}
