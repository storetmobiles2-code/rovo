import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { isApiError, type RiderDocType, type RiderDocument, unwrap } from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';
import {
  ImagePrepError,
  KYC_IMAGE_LIMITS,
  prepareImage,
  putWithProgress,
  sha256Hex,
} from '@rovo/ui';
import { documentsKey } from './api';

export type UploadPhase = 'idle' | 'preparing' | 'uploading' | 'saving';

export interface UploadInput {
  docType: RiderDocType;
  file: File;
}

/**
 * Why an upload failed, as a key under `onboarding.docs.errors` when it is ours to explain
 * (image preparation, the PUT, the server's UPLOAD_REJECTED reason), else null for the
 * ApiError's own message.
 */
export function uploadFailureKey(error: unknown): string | null {
  if (error instanceof ImagePrepError) return error.code;
  if (isApiError(error) && error.code === 'UPLOAD_REJECTED') {
    const reason = error.problem.reason;
    return typeof reason === 'string' ? reason : 'UPLOAD_FAILED';
  }
  if (isApiError(error) && error.isNetworkError) return 'UPLOAD_FAILED';
  if (!isApiError(error)) return 'UPLOAD_FAILED';
  return null;
}

/**
 * Document photo upload: shrink and re-encode in the browser, ask for a presigned PUT, send the
 * bytes with progress, let the server check them, then file the photo on the application.
 */
export function useDocumentUpload() {
  const { api } = useApiClient();
  const queryClient = useQueryClient();
  const [phase, setPhase] = useState<UploadPhase>('idle');
  const [progress, setProgress] = useState(0);

  const mutation = useMutation<RiderDocument, unknown, UploadInput>({
    mutationFn: async ({ docType, file }) => {
      setProgress(0);
      setPhase('preparing');
      const image = await prepareImage(file, KYC_IMAGE_LIMITS);
      const sha256 = await sha256Hex(image.blob);
      setPhase('uploading');
      const ticket = await unwrap(
        api.POST('/kyc/uploads', {
          body: { docType, contentType: image.contentType, sizeBytes: image.blob.size, sha256 },
        }),
      );
      await putWithProgress({
        url: ticket.uploadUrl,
        headers: ticket.uploadHeaders,
        body: image.blob,
        onProgress: setProgress,
      });
      setPhase('saving');
      await unwrap(api.POST('/uploads/{id}/complete', { params: { path: { id: ticket.fileId } } }));
      return unwrap(api.POST('/rider/documents', { body: { docType, fileId: ticket.fileId } }));
    },
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: documentsKey() }),
    onSettled: () => setPhase('idle'),
  });

  return { ...mutation, phase, progress };
}
