#!/bin/sh
# Checks the packages in dist/ on a Mac: install, open, hand over a second
# file, quit, uninstall.
set -eu
cp testdata/contract.pdf testdata/form.pdf "$HOME/"
QUIRE_URL="file://$PWD/dist" sh dist/install.sh
quire=$HOME/.local/bin/quire
"$quire" --version
set=$HOME/Library/Application\ Support/Quire/settings.json
wait_for() { # a file listed as recently opened proves the page ran in the window
	for _ in $(seq 60); do
		if grep -q "$1" "$set" 2>/dev/null; then return 0; fi
		sleep 1
	done
	screencapture -x failed.png || :
	echo "$1 did not open"; ls -la "$HOME/Library/Application Support/Quire" || :
	pgrep -l quire || :
	log show --last 3m --predicate 'process == "quire"' --style compact | tail -40
	exit 1
}
"$quire" "$HOME/contract.pdf"
wait_for contract.pdf
"$quire" "$HOME/form.pdf"
wait_for form.pdf
[ "$(pgrep -x quire | wc -l)" -eq 1 ]
sleep 4
screencapture -x mac.png || :
# A small copy in the log, for a quick look.
if sips -Z 1200 -s format jpeg -s formatOptions 60 mac.png --out small.jpg >/dev/null 2>&1; then echo "PICTURE $(base64 <small.jpg | tr -d "\n")"; fi
# Presenting, where this machine lets scripts use the menus.
full() { osascript -e 'tell application "System Events" to tell process "quire" to get value of attribute "AXFullScreen" of window 1'; }
if osascript -e 'tell application "System Events" to tell process "quire" to click menu item "Present" of menu "View" of menu bar 1' >/dev/null; then
	sleep 5
	during=$(full) || during=unknown
	screencapture -x present.png || :
	if sips -Z 1200 -s format jpeg -s formatOptions 60 present.png --out small.jpg >/dev/null 2>&1; then echo "PRESENT $(base64 <small.jpg | tr -d "\n")"; fi
	osascript -e 'tell application "System Events" to key code 53'
	sleep 5
	after=$(full) || after=unknown
	echo "full screen while presenting: $during, after: $after"
	[ "$during" = true ] && [ "$after" = false ]
else
	echo "menus not allowed here, presenting not tried"
fi
osascript -e 'quit app "Quire"' || :
for _ in $(seq 20); do pgrep -x quire >/dev/null || break; sleep 1; done
if pgrep -x quire; then echo "did not quit"; screencapture -x failed.png; exit 1; fi
hdiutil attach -quiet -nobrowse -mountpoint /tmp/quire-dmg dist/Quire.dmg
codesign --verify --strict /tmp/quire-dmg/Quire.app
/tmp/quire-dmg/Quire.app/Contents/MacOS/quire --version
hdiutil detach -quiet /tmp/quire-dmg
sh dist/install.sh --uninstall
[ ! -e /Applications/Quire.app ]
echo "all good"
