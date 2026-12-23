#!/bin/sh
# Builds the Linux and Windows release files into dist/. The Mac ones come from
# packaging/mac/build.sh. Needs makensis for the Windows installer.
# Usage: packaging/build.sh [version] [owner/repo]
set -eu
cd "$(dirname "$0")/.."
version=${1:-$(cat VERSION)}
repo=${2:-abhideepchoubey/quire-website} # where the installers download from
rm -rf dist
mkdir -p dist
for arch in amd64 arm64; do
	d=dist/$arch/quire
	mkdir -p "$d"
	CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=${version#v}" -o "$d/quire" ./cmd/quire
	cp packaging/linux/quire.desktop web/img/quire.svg LICENSE THIRD_PARTY_LICENSES "$d/"
	tar -C "dist/$arch" --owner=0 --group=0 -czf "dist/quire-linux-$arch.tar.gz" quire
	for kind in deb rpm; do
		ARCH=$arch VERSION=${version#v} DIR=$d go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.49.2 package -f packaging/linux/nfpm.yaml -p $kind -t "dist/quire-linux-$arch.$kind"
	done
	rm -r "dist/$arch"
done
d=dist/windows/Quire
mkdir -p "$d"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui -X main.version=${version#v}" -o "$d/quire.exe" ./cmd/quire
cp LICENSE THIRD_PARTY_LICENSES "$d/"
(cd dist/windows && python3 -m zipfile -c ../quire-windows-x64.zip Quire)
number=$(printf %s "${version#v}" | grep -oE '^[0-9]+\.[0-9]+\.[0-9]+' || echo 0.0.0)
makensis -V2 -DVERSION="$number" -DSRC="$PWD/$d" -DOUT="$PWD/dist/Quire-Setup.exe" packaging/windows/setup.nsi
rm -r dist/windows
for f in packaging/install.sh packaging/windows/install.ps1; do sed "s|@REPO@|$repo|g" "$f" >"dist/$(basename "$f")"; done
packaging/sums.sh
ls -l dist
