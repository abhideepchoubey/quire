#!/bin/sh
# Lists the checksums of everything in dist/ that the installers download.
set -eu
cd "$(dirname "$0")/../dist"
rm -f SHA256SUMS
sum=sha256sum
command -v sha256sum >/dev/null || sum="shasum -a 256"
for f in *.tar.gz *.deb *.rpm *.zip *.exe *.dmg; do [ -f "$f" ] && $sum "$f" >>SHA256SUMS; done
exit 0
