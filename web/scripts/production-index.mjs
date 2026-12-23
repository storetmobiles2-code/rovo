// SPDX-License-Identifier: Apache-2.0
// Writes index.production.html next to each built index.html: the same page with the runtime config
// of the real site (doc 17 §15.2). Caddy serves it when ROVO_WEB_INDEX says so, so one image works
// for local, CI and production. Usage: node scripts/production-index.mjs apps/*/dist
import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

for (const dist of process.argv.slice(2)) {
  const html = readFileSync(join(dist, 'index.html'), 'utf8');
  // <script id="rovo-config" …>{…}</script>, or <meta name="rovo-config" content='{…}'> in admin.
  const found = /(rovo-config"[^{]*)(\{[^}]*\})/.exec(html);
  if (!found) throw new Error(`${dist}/index.html has no rovo-config`);
  const config = { ...JSON.parse(found[2]), env: 'production' };
  if (/customer/.test(dist)) config.mapStyleUrl = '/map-style.json';
  writeFileSync(
    join(dist, 'index.production.html'),
    html.replace(found[0], () => found[1] + JSON.stringify(config)),
  );
  console.log(`${dist}/index.production.html: ${JSON.stringify(config)}`);
}
