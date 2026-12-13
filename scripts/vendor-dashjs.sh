#!/bin/sh
# Run on the build workstation before Go/container builds; no install scripts.
set -eu
cd "$(dirname "$0")/.."
root=$PWD
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT HUP INT TERM
cd "$work"
npm pack dashjs@5.3.0 --registry=https://registry.npmjs.org --ignore-scripts --silent
archive=dashjs-5.3.0.tgz
bundle=package/dist/modern/umd/dash.all.min.js
tar -xzf "$archive" "$bundle"
license=''
for candidate in package/LICENSE package/LICENSE.md package/LICENSE.txt package/License.md; do
    if tar -tzf "$archive" "$candidate" >/dev/null 2>&1; then
        tar -xzf "$archive" "$candidate"
        license=$candidate
        break
    fi
done
[ -n "$license" ] || { echo 'Missing package license; review distribution manually.' >&2; exit 1; }
mkdir -p "$root/internal/api/web/youtube_assets"
cp "$bundle" "$root/internal/api/web/youtube_assets/"
cp "$license" "$root/internal/api/web/youtube_assets/dashjs-LICENSE.txt"
if tar -tzf "$archive" "$bundle.LICENSE.txt" >/dev/null 2>&1; then
    tar -xzf "$archive" "$bundle.LICENSE.txt"
    cp "$bundle.LICENSE.txt" "$root/internal/api/web/youtube_assets/"
fi
printf '%s\n' 'Vendored dash.js 5.3.0. Review and commit the bundle and notices, then rebuild Directfin.'
