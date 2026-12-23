import { createHmac } from 'node:crypto';

const STEP_MS = 30_000;

function base32(s: string): Buffer {
  let bits = '';
  for (const c of s.replace(/=+$/, '').toUpperCase()) {
    const v = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'.indexOf(c);
    if (v < 0) throw new Error('not base32');
    bits += v.toString(2).padStart(5, '0');
  }
  return Buffer.from((bits.match(/.{8}/g) ?? []).map((b) => parseInt(b, 2)));
}

/** RFC 6238 code (SHA-1, 30 s, 6 digits) for one time step. */
export function totpAt(secret: string, step: number): string {
  const counter = Buffer.alloc(8);
  counter.writeBigUInt64BE(BigInt(step));
  const mac = createHmac('sha1', base32(secret)).update(counter).digest();
  const at = mac[mac.length - 1]! & 0x0f;
  return String((mac.readUInt32BE(at) & 0x7fffffff) % 1_000_000).padStart(6, '0');
}

/**
 * A code the server has not seen yet. The API refuses a time step twice, so after `usedStep` this
 * waits for the next one, like a person waiting for the authenticator to change.
 */
export async function freshTotp(
  secret: string,
  usedStep: number,
): Promise<{ code: string; step: number }> {
  let step = Math.floor(Date.now() / STEP_MS);
  if (step <= usedStep) {
    await new Promise((r) => setTimeout(r, (usedStep + 1) * STEP_MS - Date.now() + 500));
    step = Math.floor(Date.now() / STEP_MS);
  }
  return { code: totpAt(secret, step), step };
}
