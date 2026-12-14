/**
 * Client-side image preparation and upload for partner documents and photos (doc 05 §3.3,
 * R38/C5; doc 17 §11). Uses the browser only: `createImageBitmap` + `<canvas>` to downscale and
 * re-encode as JPEG, `crypto.subtle` for the sha256 the server checks, and XHR for the
 * presigned PUT because fetch reports no upload progress. The server re-encodes KYC images
 * again (strips EXIF/GPS), so this step is about data cost on 4G, not about trust.
 */

export interface ImageLimits {
  /** Longest side in px after downscaling (doc 05 §3.3: 1600). */
  maxSide: number;
  /** Target encoded size; quality and then size step down until it fits. */
  targetBytes: number;
  /** Hard cap the server accepts (`/kyc/uploads`: 5 MB). */
  maxBytes: number;
}

export const KYC_IMAGE_LIMITS: ImageLimits = {
  maxSide: 1600,
  targetBytes: 500 * 1024,
  maxBytes: 5 * 1024 * 1024,
};

/** Why an image could not be prepared; the UI translates `code`. */
export class ImagePrepError extends Error {
  override name = 'ImagePrepError';
  constructor(readonly code: 'NOT_AN_IMAGE' | 'UNREADABLE_IMAGE' | 'TOO_LARGE' | 'UNSUPPORTED') {
    super(code);
  }
}

export interface PreparedImage {
  blob: Blob;
  contentType: 'image/jpeg';
  width: number;
  height: number;
}

/** Scales `width × height` down (never up) so the longest side is at most `maxSide`. */
export function fitWithin(
  width: number,
  height: number,
  maxSide: number,
): { width: number; height: number } {
  const longest = Math.max(width, height);
  if (longest <= maxSide || longest === 0) return { width, height };
  const scale = maxSide / longest;
  return {
    width: Math.max(1, Math.round(width * scale)),
    height: Math.max(1, Math.round(height * scale)),
  };
}

const QUALITIES = [0.85, 0.75, 0.65, 0.55];
const SHRINK_STEPS = 3;

function toBlob(canvas: HTMLCanvasElement, quality: number): Promise<Blob | null> {
  return new Promise((resolve) => canvas.toBlob(resolve, 'image/jpeg', quality));
}

/**
 * Downscales and re-encodes a photo or scan as JPEG within `limits`. Transparent areas (PNG)
 * are painted white so a scanned document stays readable.
 */
export async function prepareImage(
  file: Blob,
  limits: ImageLimits = KYC_IMAGE_LIMITS,
): Promise<PreparedImage> {
  if (!file.type.startsWith('image/')) throw new ImagePrepError('NOT_AN_IMAGE');
  if (typeof createImageBitmap !== 'function' || typeof document === 'undefined')
    throw new ImagePrepError('UNSUPPORTED');
  let bitmap: ImageBitmap;
  try {
    bitmap = await createImageBitmap(file);
  } catch {
    throw new ImagePrepError('UNREADABLE_IMAGE');
  }
  try {
    let { width, height } = fitWithin(bitmap.width, bitmap.height, limits.maxSide);
    let best: Blob | null = null;
    for (let step = 0; step <= SHRINK_STEPS; step++) {
      const canvas = document.createElement('canvas');
      canvas.width = width;
      canvas.height = height;
      const ctx = canvas.getContext('2d');
      if (!ctx) throw new ImagePrepError('UNSUPPORTED');
      ctx.fillStyle = '#ffffff';
      ctx.fillRect(0, 0, width, height);
      ctx.drawImage(bitmap, 0, 0, width, height);
      for (const q of QUALITIES) {
        const blob = await toBlob(canvas, q);
        if (!blob) throw new ImagePrepError('UNREADABLE_IMAGE');
        best = blob;
        if (blob.size <= limits.targetBytes)
          return { blob, contentType: 'image/jpeg', width, height };
      }
      ({ width, height } = fitWithin(width, height, Math.round(Math.max(width, height) * 0.8)));
    }
    // Still over the target after every step: send it if the server will take it.
    if (best && best.size <= limits.maxBytes)
      return { blob: best, contentType: 'image/jpeg', width, height };
    throw new ImagePrepError('TOO_LARGE');
  } finally {
    bitmap.close?.();
  }
}

/** Lower-case hex sha256 of the bytes, or null where Web Crypto is unavailable (non-secure context). */
export async function sha256Hex(blob: Blob): Promise<string | null> {
  const subtle = globalThis.crypto?.subtle;
  if (!subtle) return null;
  try {
    const digest = await subtle.digest('SHA-256', await blob.arrayBuffer());
    return Array.from(new Uint8Array(digest), (b) => b.toString(16).padStart(2, '0')).join('');
  } catch {
    return null;
  }
}

export interface PutOptions {
  url: string;
  headers: Record<string, string>;
  body: Blob;
  /** 0–1 as bytes go out. */
  onProgress?: (fraction: number) => void;
  signal?: AbortSignal;
}

/** Thrown when the storage PUT fails; `status` 0 means network or abort. */
export class UploadPutError extends Error {
  override name = 'UploadPutError';
  constructor(readonly status: number) {
    super(`upload failed (${status})`);
  }
}

/**
 * PUTs the bytes to a presigned URL with upload progress. No cookies are sent (the URL carries
 * its own signature) and only the headers the server signed are set.
 */
export function putWithProgress({
  url,
  headers,
  body,
  onProgress,
  signal,
}: PutOptions): Promise<void> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open('PUT', url);
    xhr.withCredentials = false;
    // The browser sets Content-Length and Host itself and refuses to have them set.
    for (const [k, v] of Object.entries(headers))
      if (!/^(content-length|host)$/i.test(k)) xhr.setRequestHeader(k, v);
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable && e.total > 0) onProgress?.(e.loaded / e.total);
    };
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        onProgress?.(1);
        resolve();
      } else reject(new UploadPutError(xhr.status));
    };
    xhr.onerror = () => reject(new UploadPutError(0));
    xhr.onabort = () => reject(new UploadPutError(0));
    if (signal) {
      if (signal.aborted) {
        reject(new UploadPutError(0));
        return;
      }
      signal.addEventListener('abort', () => xhr.abort(), { once: true });
    }
    xhr.send(body);
  });
}
