#!/bin/sh
# Builds Quire.dmg and quire-macos.tar.gz into dist/. Runs on a Mac.
# Usage: packaging/mac/build.sh [version]
#
# With a Developer ID certificate, Apple checks the app and Macs open it without
# a warning. That needs all of these; without them the app is signed for itself only:
#   MAC_CERT           the certificate and its key, a .p12 in base64
#   MAC_CERT_PASSWORD  the password of that .p12
#   MAC_API_KEY        an App Store Connect API key, the text of the .p8
#   MAC_API_KEY_ID, MAC_API_ISSUER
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
sign=- tmp=$(mktemp -d)
trap 'security delete-keychain "$tmp/k.keychain-db" 2>/dev/null || :; rm -rf "$tmp"' EXIT
if [ -n "${MAC_CERT:-}" ]; then
	k=$tmp/k.keychain-db
	security create-keychain -p quire "$k"
	security unlock-keychain -p quire "$k"
	printf %s "$MAC_CERT" | base64 -D >"$tmp/c.p12"
	security import "$tmp/c.p12" -k "$k" -P "$MAC_CERT_PASSWORD" -T /usr/bin/codesign >/dev/null
	security set-key-partition-list -S apple-tool:,apple: -s -k quire "$k" >/dev/null
	security list-keychains -d user -s "$k" login.keychain-db
	sign=$(security find-identity -v -p codesigning "$k" | sed -n 's/.*"\(Developer ID Application[^"]*\)".*/\1/p' | head -1)
	[ -n "$sign" ] || { echo "MAC_CERT holds no Developer ID Application certificate" >&2; exit 1; }
	printf '%s\n' "$MAC_API_KEY" >"$tmp/key.p8"
fi
stamp=--timestamp
[ "$sign" != - ] || stamp=--timestamp=none
codesign --force --options runtime $stamp --entitlements packaging/mac/entitlements.plist --sign "$sign" "$app"
codesign --verify --strict "$app"
check() { # has Apple check a file, and fails with its reasons if it refuses
	xcrun notarytool submit "$1" --key "$tmp/key.p8" --key-id "$MAC_API_KEY_ID" --issuer "$MAC_API_ISSUER" --wait --timeout 30m | tee "$tmp/log"
	grep -q 'status: Accepted' "$tmp/log" && return
	xcrun notarytool log "$(sed -n 's/^ *id: //p' "$tmp/log" | head -1)" --key "$tmp/key.p8" --key-id "$MAC_API_KEY_ID" --issuer "$MAC_API_ISSUER"
	exit 1
}
if [ "$sign" != - ]; then
	ditto -c -k --keepParent "$app" "$tmp/app.zip"
	check "$tmp/app.zip"
	xcrun stapler staple "$app"
fi
tar -C dist/mac -czf dist/quire-macos.tar.gz Quire.app
ln -s /Applications dist/mac/Applications
rm -f dist/Quire.dmg
hdiutil create -quiet -volname Quire -srcfolder dist/mac -format UDZO dist/Quire.dmg
if [ "$sign" != - ]; then
	codesign --timestamp --sign "$sign" dist/Quire.dmg
	check dist/Quire.dmg
	xcrun stapler staple dist/Quire.dmg
	spctl --assess --type execute --verbose "$app"
fi
ls -l dist
