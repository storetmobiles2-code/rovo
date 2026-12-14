import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { isApiError, type KycDocType, type KycDocument, qk, unwrap } from '@rovo/api-client';
import { useApiClient } from '@rovo/api-client/react';
import {
  ImagePrepError,
  KYC_IMAGE_LIMITS,
  prepareImage,
  putWithProgress,
  sha256Hex,
} from '@rovo/ui';

export type UploadPhase = 'idle' | 'preparing' | 'uploading' | 'saving';

export interface UploadInput {
  docType: KycDocType;
  file: File;
  docNumber?: string;
}

/**
 * Why an upload failed, as a key under `onboarding.docs.errors` when it is ours to explain
 * (image preparation, the PUT, the server's UPLOAD_REJECTED reason), else the ApiError itself.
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
 * KYC photo upload (doc 05 §3.3, doc 08 §6): shrink and re-encode in the browser, ask for a
 * presigned PUT, send the bytes with progress, let the server verify them, then attach the
 * file to the application. One document at a time; the phase and progress drive the UI.
 */
export function useKycUpload(restaurantId: string) {
  const { api } = useApiClient();
  const queryClient = useQueryClient();
  const [phase, setPhase] = useState<UploadPhase>('idle');
  const [progress, setProgress] = useState(0);

  const mutation = useMutation<KycDocument, unknown, UploadInput>({
    mutationFn: async ({ docType, file, docNumber }) => {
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
      // A failed PUT throws UploadPutError, which uploadFailureKey reports as UPLOAD_FAILED.
      await putWithProgress({
        url: ticket.uploadUrl,
        headers: ticket.uploadHeaders,
        body: image.blob,
        onProgress: setProgress,
      });
      setPhase('saving');
      await unwrap(api.POST('/uploads/{id}/complete', { params: { path: { id: ticket.fileId } } }));
      return unwrap(
        api.POST('/partner/restaurant-applications/{restaurantId}/documents', {
          params: { path: { restaurantId } },
          body: { docType, fileId: ticket.fileId, ...(docNumber ? { docNumber } : {}) },
        }),
      );
    },
    onSuccess: (doc) => {
      queryClient.setQueryData<KycDocument[]>(qk.partner.documents(restaurantId), (prev) => [
        doc,
        ...(prev ?? []).map((d) =>
          d.docType === doc.docType && doc.docType !== 'OUTLET_PHOTO' && d.status !== 'SUPERSEDED'
            ? { ...d, status: 'SUPERSEDED' as const }
            : d,
        ),
      ]);
      void queryClient.invalidateQueries({ queryKey: qk.partner.documents(restaurantId) });
    },
    onSettled: () => setPhase('idle'),
  });

  return { ...mutation, phase, progress };
}
