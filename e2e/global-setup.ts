import { ensureAdmin } from './lib/admin-account';
import { hooksReachable, rovo } from './lib/stack';

/** Prepares a running stack: the first admin, then the demo city, outlets and riders. */
export default async function globalSetup() {
  await hooksReachable();
  // Before the seed: the seed adds its own super admin, after which bootstrap is refused.
  await ensureAdmin();
  rovo('seed');
}
