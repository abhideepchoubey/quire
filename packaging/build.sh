#!/bin/sh
# Builds release files into dist/. Usage: packaging/build.sh [version] [owner/repo]
set -eu
cd "$(dirname "$0")/.."
version=${1:-$(git describe --tags --always 2>/dev/null || echo dev)}
repo=${2:-abhideepchoubey/quire}
rm -rf dist
mkdir -p dist
for arch in amd64 arm64; do
	d=dist/$arch/quire
	mkdir -p "$d"
	CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=${version#v}" -o "$d/quire" ./cmd/quire
	cp packaging/quire.desktop web/img/quire.svg LICENSE THIRD_PARTY_LICENSES "$d/"
	tar -C "dist/$arch" --owner=0 --group=0 -czf "dist/quire-linux-$arch.tar.gz" quire
	rm -r "dist/$arch"
done
sed "s|@REPO@|$repo|g" packaging/install.sh >dist/install.sh
(cd dist && sha256sum quire-linux-*.tar.gz >SHA256SUMS)
ls -l dist
