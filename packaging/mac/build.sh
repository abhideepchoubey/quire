#!/bin/sh
# Builds Quire.dmg and quire-macos.tar.gz into dist/. Runs on a Mac.
# Usage: packaging/mac/build.sh [version]
set -eu
cd "$(dirname "$0")/../.."
version=${1:-$(cat VERSION)}
version=${version#v}
app=dist/mac/Quire.app
rm -rf dist/mac
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
for arch in amd64 arm64; do
	CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$version" -o "dist/mac/$arch" ./cmd/quire
done
lipo -create -output "$app/Contents/MacOS/quire" dist/mac/amd64 dist/mac/arm64
rm dist/mac/amd64 dist/mac/arm64
sed "s/@VERSION@/$version/g" packaging/mac/Info.plist >"$app/Contents/Info.plist"
cp packaging/mac/quire.icns LICENSE THIRD_PARTY_LICENSES "$app/Contents/Resources/"
# Signed for this bundle only; Apple has not checked it.
codesign --force --sign - "$app"
codesign --verify --strict "$app"
tar -C dist/mac -czf dist/quire-macos.tar.gz Quire.app
ln -s /Applications dist/mac/Applications
rm -f dist/Quire.dmg
hdiutil create -quiet -volname Quire -srcfolder dist/mac -format UDZO dist/Quire.dmg
ls -l dist
