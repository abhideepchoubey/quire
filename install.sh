#!/bin/sh
# Installs Quire for the current user. No root needed.
#
#   curl -fsSL https://github.com/abhideepchoubey/quire-website/releases/latest/download/install.sh | sh
#   curl -fsSL .../install.sh | sh -s -- --uninstall
#
# QUIRE_URL     where to download from (default: the latest GitHub release)
# QUIRE_PREFIX  where to install on Linux (default: ~/.local)
set -eu

main() {
	url=${QUIRE_URL:-https://github.com/abhideepchoubey/quire-website/releases/latest/download}
	if [ "$(uname -s)" = Darwin ]; then mac "$@"; exit; fi
	prefix=${QUIRE_PREFIX:-$HOME/.local}
	bin=$prefix/bin apps=$prefix/share/applications
	icons=$prefix/share/icons/hicolor/scalable/apps docs=$prefix/share/doc/quire

	case ${1:-} in
	--uninstall)
		rm -f "$bin/quire" "$apps/quire.desktop" "$icons/quire.svg"
		rm -rf "$docs" "${XDG_CACHE_HOME:-$HOME/.cache}/quire"
		refresh
		say "Quire is removed."
		say "Your settings, signatures and digital IDs are still in ~/.config/quire and ~/.local/share/quire."
		exit ;;
	'') ;;
	*) die "unknown option $1" ;;
	esac

	[ "$(uname -s)" = Linux ] || die "this script is for Linux and macOS"
	case $(uname -m) in
	x86_64 | amd64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	*) die "there is no build for $(uname -m) yet" ;;
	esac
	if ldd --version 2>&1 | grep -qi musl; then die "Quire needs a glibc based distribution"; fi
	for t in tar sha256sum; do command -v $t >/dev/null || die "please install $t first"; done

	fetch "quire-linux-$arch.tar.gz"
	tar -xzf "$tmp/$file" -C "$tmp"

	mkdir -p "$bin" "$apps" "$icons" "$docs"
	# Replace in one step, so a running copy is not disturbed.
	cp "$tmp/quire/quire" "$bin/.quire.new"
	chmod 755 "$bin/.quire.new"
	mv -f "$bin/.quire.new" "$bin/quire"
	sed "s|^Exec=quire|Exec=\"$bin/quire\"|" "$tmp/quire/quire.desktop" >"$apps/quire.desktop"
	cp "$tmp/quire/quire.svg" "$icons/quire.svg"
	cp "$tmp/quire/LICENSE" "$tmp/quire/THIRD_PARTY_LICENSES" "$docs/"
	refresh

	say "Installed $("$bin/quire" --version)."
	say "Open it from your applications menu, or run: quire file.pdf"
	case :$PATH: in
	*":$bin:"*) ;;
	*) say "To use the quire command, add $bin to your PATH or log in again." ;;
	esac
	if ! webkit; then
		say ""
		say "For a native window, install WebKitGTK. Without it Quire opens in a browser window."
		if command -v apt-get >/dev/null; then say "  sudo apt install libwebkit2gtk-4.1-0"
		elif command -v dnf >/dev/null; then say "  sudo dnf install webkit2gtk4.1"
		elif command -v pacman >/dev/null; then say "  sudo pacman -S webkit2gtk-4.1"
		elif command -v zypper >/dev/null; then say "  sudo zypper install libwebkit2gtk-4_1-0"; fi
	fi
	command -v tesseract >/dev/null || say "To recognise text in scans, also install tesseract from your distribution."
}

# fetch puts a checked download into $tmp/$file.
fetch() {
	file=$1
	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT
	trap 'exit 1' INT TERM
	say "Downloading Quire..."
	get "$url/$file" "$tmp/$file"
	get "$url/SHA256SUMS" "$tmp/SHA256SUMS"
	(cd "$tmp" && grep " $file\$" SHA256SUMS >sum && $sum -c sum >/dev/null 2>&1) || die "the download is damaged, nothing was installed"
}
sum=sha256sum

mac() {
	sum="shasum -a 256"
	apps=/Applications
	[ -w "$apps" ] || apps=$HOME/Applications
	app=$apps/Quire.app link=$HOME/.local/bin/quire
	case ${1:-} in
	--uninstall)
		rm -rf "$app" "$HOME/Library/Caches/Quire"
		rm -f "$link"
		say "Quire is removed."
		say "Your settings, signatures and digital IDs are still in ~/Library/Application Support/Quire."
		return ;;
	'') ;;
	*) die "unknown option $1" ;;
	esac
	[ "$(sw_vers -productVersion | cut -d. -f1)" -ge 13 ] || die "Quire needs macOS 13 or later"
	fetch quire-macos.tar.gz
	tar -xzf "$tmp/$file" -C "$tmp"
	mkdir -p "$apps" "$(dirname "$link")"
	rm -rf "$app"
	mv "$tmp/Quire.app" "$app"
	# The quire command opens files in the app.
	cat >"$link" <<-END
		#!/bin/sh
		case \${1:-} in -*) exec "$app/Contents/MacOS/quire" "\$@" ;; esac
		exec open -a "$app" "\$@"
	END
	chmod 755 "$link"
	say "Installed $("$link" --version) in $apps."
	say "Open it from Launchpad or Spotlight."
}

say() { printf '%s\n' "$*"; }
die() { printf 'Quire: %s\n' "$*" >&2; exit 1; }
get() {
	if command -v curl >/dev/null; then curl -fsSL --retry 3 -o "$2" "$1" || die "could not download $1"
	elif command -v wget >/dev/null; then wget -q -O "$2" "$1" || die "could not download $1"
	else die "please install curl first"; fi
}
webkit() {
	for d in /usr/lib /usr/lib64 /lib /usr/local/lib; do
		for f in "$d"/libwebkit2gtk-4.[01].so.* "$d"/*-linux-gnu/libwebkit2gtk-4.[01].so.*; do [ -e "$f" ] && return 0; done
	done
	return 1
}
refresh() {
	if command -v update-desktop-database >/dev/null; then update-desktop-database -q "$apps" 2>/dev/null || :; fi
	if command -v gtk-update-icon-cache >/dev/null; then gtk-update-icon-cache -qtf "$prefix/share/icons/hicolor" 2>/dev/null || :; fi
}

# The whole script is read before anything runs, so a cut-off download is harmless.
main "$@"
