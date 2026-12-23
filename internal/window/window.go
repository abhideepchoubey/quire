// Package window shows the editor in a native window, or in a browser window
// where the system has none to offer.
package window

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Open hands an address to the program the user chose for it.
func Open(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	}
	return exec.Command("xdg-open", url).Start()
}

// Browser opens url in a chrome-less Chromium window if one is installed and
// returns a function that waits for it to close; otherwise it uses the default
// browser and returns nil.
func Browser(url, profile string) (wait func() error, err error) {
	names := []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "brave-browser", "microsoft-edge", "vivaldi"}
	for _, v := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if d := os.Getenv(v); runtime.GOOS == "windows" && d != "" {
			names = append(names, filepath.Join(d, `Microsoft\Edge\Application\msedge.exe`), filepath.Join(d, `Google\Chrome\Application\chrome.exe`))
		}
	}
	for _, b := range names {
		p, err := exec.LookPath(b)
		if err != nil {
			continue
		}
		if r, err := filepath.EvalSymlinks(p); err == nil && strings.Contains(r, "snap") {
			continue // confined browsers cannot use our profile folder
		}
		c := exec.Command(p, "--app="+url, "--user-data-dir="+profile, "--class=quire", "--no-first-run", "--no-default-browser-check", "--window-size=1360,880")
		if err := c.Start(); err == nil {
			return c.Wait, nil
		}
	}
	return nil, Open(url)
}
