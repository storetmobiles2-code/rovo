import { createElement, useCallback, useRef, useState } from 'react';
import { isApiError } from '@rovo/api-client';
import { StepUpDialog } from './step-up-dialog';

/** Thrown by `run` when the admin closes the step-up prompt instead of confirming. */
export class StepUpCancelled extends Error {
  override name = 'StepUpCancelled';
}

export function isStepUpCancelled(error: unknown): boolean {
  return error instanceof StepUpCancelled;
}

interface Pending {
  resolve: () => void;
  reject: (error: unknown) => void;
}

/**
 * Step-up for sensitive admin actions (doc 12 §4): `run(fn)` calls `fn`; when the API answers
 * 401 STEP_UP_REQUIRED it shows the TOTP prompt, confirms the code with POST
 * /auth/admin/step-up and calls `fn` once more. Render `dialog` once in the screen.
 */
export function useStepUp() {
  const [pending, setPending] = useState<Pending | null>(null);
  const pendingRef = useRef<Pending | null>(null);

  const run = useCallback(async <T>(fn: () => Promise<T>): Promise<T> => {
    try {
      return await fn();
    } catch (error) {
      if (!isApiError(error) || error.code !== 'STEP_UP_REQUIRED') throw error;
      await new Promise<void>((resolve, reject) => {
        pendingRef.current = { resolve, reject };
        setPending(pendingRef.current);
      });
      return fn();
    }
  }, []);

  const finish = (ok: boolean) => {
    const p = pendingRef.current;
    pendingRef.current = null;
    setPending(null);
    if (ok) p?.resolve();
    else p?.reject(new StepUpCancelled());
  };

  const dialog = pending
    ? createElement(StepUpDialog, {
        onConfirmed: () => finish(true),
        onCancel: () => finish(false),
      })
    : null;
  return { run, dialog };
}
