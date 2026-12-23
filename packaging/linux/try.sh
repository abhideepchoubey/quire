#!/bin/sh
# Checks a .deb or .rpm the way people use it: install, open a document in the
# app window, close, remove. Run as root on a machine or container.
# Usage: packaging/linux/try.sh dist/quire-linux-amd64.deb
set -eu
pkg=$(readlink -f "$1")
case $pkg in
*.deb)
	apt-get update -q >/dev/null
	apt-get install -yq "$pkg" xvfb imagemagick xdotool desktop-file-utils appstream >/dev/null
	remove="apt-get remove -yq quire" ;;
*.rpm)
	dnf install -yq "$pkg" xorg-x11-server-Xvfb ImageMagick xdotool desktop-file-utils appstream procps-ng >/dev/null
	remove="dnf remove -yq quire" ;;
esac
desktop-file-validate /usr/share/applications/quire.desktop
appstreamcli validate --no-net /usr/share/metainfo/quire.metainfo.xml || :
quire --version
home=$(mktemp -d)
cp testdata/contract.pdf "$home/"
export HOME="$home" DISPLAY=:98 GDK_BACKEND=x11 LIBGL_ALWAYS_SOFTWARE=1
unset XDG_CONFIG_HOME XDG_CACHE_HOME XDG_DATA_HOME XDG_STATE_HOME
Xvfb :98 -screen 0 1400x900x24 >/dev/null 2>&1 &
x=$!
sleep 2
quire "$home/contract.pdf" >"$home/log" 2>&1 &
q=$!
trap 'kill $q $x 2>/dev/null || :' EXIT
for _ in $(seq 40); do grep -q contract.pdf "$home/.config/quire/settings.json" 2>/dev/null && break; sleep 1; done
out=linux-${pkg##*.}.png
# A blank or missing page has none of the yellow of the selected tab. Slow
# machines take a while to draw it.
yellow=0
for _ in $(seq 45); do
	import -window root "$out"
	yellow=$(convert "$out" -fuzz 8% -fill black +opaque '#ffd84d' -fill white -opaque '#ffd84d' -format '%[fx:int(mean*w*h)]' info:)
	[ "$yellow" -gt 200 ] && break
	sleep 1
done
cat "$home/log"
echo "yellow $yellow"
xdotool search --name Quire >/dev/null || { echo "no app window"; exit 1; }
[ "$yellow" -gt 200 ] || {
	echo "the window is blank"
	echo "PICTURE $(convert "$out" -resize 700x -quality 50 jpg:- | base64 -w0)"
	exit 1
}
kill $q
$remove >/dev/null
[ ! -e /usr/bin/quire ] && [ ! -e /usr/share/applications/quire.desktop ]
echo "all good"
