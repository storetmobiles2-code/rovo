#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Downloads the city map for the address screen (`rovo map-tiles`): cuts the area in ROVO_MAP_BBOX
# out of the newest free Protomaps world map (OpenStreetMap data) and puts it where Caddy serves it.
# Only the area is downloaded, about 4 MB. Run it at the first set-up and every few months for new
# roads; the site keeps running.
set -euo pipefail
export SCRIPT_NAME=map-tiles
# shellcheck source=scripts/server-lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/server-lib.sh"

PMTILES_IMAGE="protomaps/go-pmtiles:v1.31.2@sha256:06574f01f55a78f78f887bc7ebf729a5c093c0d6e17d9876300cfcb0758b59d3"
SOURCE="https://build.protomaps.com"

need_root
need docker curl
box="$(env_get ROVO_MAP_BBOX 77.80,16.55,78.20,16.95)"
number='-?[0-9]+(\.[0-9]+)?'
[[ "$box" =~ ^$number,$number,$number,$number$ ]] || die "ROVO_MAP_BBOX must be west,south,east,north in degrees"
awk -F, '{exit !($3 > $1 && $4 > $2 && $3 - $1 <= 2 && $4 - $2 <= 2)}' <<<"$box" ||
  die "ROVO_MAP_BBOX must be west,south,east,north, and at most 2 degrees wide and high"

# A new world map appears every day, and each is kept for about a week.
day=""
for ago in 0 1 2 3 4 5 6; do
  try="$(date -u -d "-$ago days" +%Y%m%d)"
  if curl -sSI --fail -o /dev/null --max-time 20 "$SOURCE/$try.pmtiles" 2>/dev/null; then
    day="$try"
    break
  fi
done
[[ -n "$day" ]] || die "no map found at $SOURCE; try again later"

dir="$STATE_DIR/tiles"
install -d -m 755 "$STATE_DIR" "$dir"
new="$dir/new.pmtiles"
rm -f "$new"
trap 'rm -f "$new"' EXIT
pmtiles() {
  docker run --rm --memory 512m --security-opt no-new-privileges:true --cap-drop ALL -v "$dir:/data" "$PMTILES_IMAGE" "$@"
}
log "cutting $box out of the map of $day"
pmtiles extract "$SOURCE/$day.pmtiles" /data/new.pmtiles --bbox="$box" --maxzoom=15 >/dev/null 2>&1 ||
  die "the download failed; run it again"
pmtiles verify /data/new.pmtiles >/dev/null || die "the downloaded map is damaged; run it again"
size="$(file_size "$new")"
[[ "$size" -ge 50000 ]] || die "the map is almost empty ($size bytes); check ROVO_MAP_BBOX"
chmod 644 "$new"
mv "$new" "$dir/city.pmtiles"
ok "city map of $day installed ($((size / 1024)) KB)"
