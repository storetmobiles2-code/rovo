import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  fitWithin,
  ImagePrepError,
  KYC_IMAGE_LIMITS,
  prepareImage,
  putWithProgress,
  sha256Hex,
  UploadPutError,
} from '../index';

/** Stubs createImageBitmap + canvas.toBlob: each encode returns a blob of `sizes[i]` bytes. */
function stubCanvas(bitmap: { width: number; height: number }, sizes: number[]) {
  const drawn: Array<{ width: number; height: number; quality: number }> = [];
  let call = 0;
  vi.stubGlobal(
    'createImageBitmap',
    vi.fn(async () => ({ ...bitmap, close: vi.fn() })),
  );
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation(
    () =>
      ({
        fillRect: vi.fn(),
        drawImage: vi.fn(),
        fillStyle: '',
      }) as unknown as CanvasRenderingContext2D,
  );
  vi.spyOn(HTMLCanvasElement.prototype, 'toBlob').mockImplementation(function (
    this: HTMLCanvasElement,
    cb,
    _type,
    quality,
  ) {
    drawn.push({ width: this.width, height: this.height, quality: quality as number });
    const size = sizes[Math.min(call++, sizes.length - 1)]!;
    cb(new Blob([new Uint8Array(size)], { type: 'image/jpeg' }));
  });
  return drawn;
}

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('fitWithin', () => {
  it('scales the longest side down and never up', () => {
    expect(fitWithin(4000, 3000, 1600)).toEqual({ width: 1600, height: 1200 });
    expect(fitWithin(900, 2400, 1600)).toEqual({ width: 600, height: 1600 });
    expect(fitWithin(800, 600, 1600)).toEqual({ width: 800, height: 600 });
  });
});

describe('prepareImage', () => {
  it('downscales a phone photo to 1600 px and keeps the first quality that fits 500 KB', async () => {
    const drawn = stubCanvas({ width: 4000, height: 3000 }, [900_000, 400_000]);
    const out = await prepareImage(new File(['x'], 'fssai.png', { type: 'image/png' }));
    expect(out).toMatchObject({ contentType: 'image/jpeg', width: 1600, height: 1200 });
    expect(out.blob.size).toBe(400_000);
    expect(drawn.map((d) => d.quality)).toEqual([0.85, 0.75]);
  });

  it('shrinks further when no quality fits, and gives up past the server cap', async () => {
    const drawn = stubCanvas({ width: 1600, height: 1600 }, [KYC_IMAGE_LIMITS.maxBytes + 1]);
    await expect(
      prepareImage(new File(['x'], 'a.jpg', { type: 'image/jpeg' })),
    ).rejects.toMatchObject({ code: 'TOO_LARGE' });
    expect(new Set(drawn.map((d) => d.width)).size).toBeGreaterThan(1);
  });

  it('sends an over-target image that the server still accepts', async () => {
    stubCanvas({ width: 1000, height: 1000 }, [600_000]);
    const out = await prepareImage(new File(['x'], 'a.jpg', { type: 'image/jpeg' }));
    expect(out.blob.size).toBe(600_000);
  });

  it('refuses files that are not images, or that the browser cannot decode', async () => {
    await expect(
      prepareImage(new File(['%PDF'], 'a.pdf', { type: 'application/pdf' })),
    ).rejects.toBeInstanceOf(ImagePrepError);
    vi.stubGlobal(
      'createImageBitmap',
      vi.fn(async () => Promise.reject(new Error('bad'))),
    );
    await expect(
      prepareImage(new File(['x'], 'a.jpg', { type: 'image/jpeg' })),
    ).rejects.toMatchObject({ code: 'UNREADABLE_IMAGE' });
  });
});

describe('sha256Hex', () => {
  it('hashes the bytes as lower-case hex', async () => {
    expect(await sha256Hex(new Blob(['abc']))).toBe(
      'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad',
    );
  });
});

describe('putWithProgress', () => {
  class FakeXhr {
    static last: FakeXhr;
    status = 0;
    method = '';
    url = '';
    headers: Record<string, string> = {};
    withCredentials = true;
    upload: {
      onprogress?: (e: { lengthComputable: boolean; loaded: number; total: number }) => void;
    } = {};
    onload?: () => void;
    onerror?: () => void;
    onabort?: () => void;
    constructor() {
      FakeXhr.last = this;
    }
    open(method: string, url: string) {
      this.method = method;
      this.url = url;
    }
    setRequestHeader(k: string, v: string) {
      this.headers[k] = v;
    }
    send() {
      this.upload.onprogress?.({ lengthComputable: true, loaded: 50, total: 100 });
    }
    abort() {
      this.onabort?.();
    }
  }

  it('PUTs with the signed headers, reports progress and resolves on 2xx', async () => {
    vi.stubGlobal('XMLHttpRequest', FakeXhr);
    const progress: number[] = [];
    const done = putWithProgress({
      url: 'https://store.example/kyc/1',
      headers: { 'Content-Type': 'image/jpeg', 'Content-Length': '3' },
      body: new Blob(['abc']),
      onProgress: (f) => progress.push(f),
    });
    const xhr = FakeXhr.last;
    expect(xhr).toMatchObject({
      method: 'PUT',
      url: 'https://store.example/kyc/1',
      withCredentials: false,
      headers: { 'Content-Type': 'image/jpeg' },
    });
    xhr.status = 200;
    xhr.onload?.();
    await done;
    expect(progress).toEqual([0.5, 1]);
  });

  it('rejects with the storage status on failure', async () => {
    vi.stubGlobal('XMLHttpRequest', FakeXhr);
    const done = putWithProgress({
      url: 'https://store.example/x',
      headers: {},
      body: new Blob(['a']),
    });
    FakeXhr.last.status = 403;
    FakeXhr.last.onload?.();
    await expect(done).rejects.toEqual(new UploadPutError(403));
  });
});
