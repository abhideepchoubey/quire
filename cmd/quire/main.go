// Quire is a PDF editor for Linux, macOS and Windows.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"time"

	"quire/internal/engine"
	"quire/internal/server"
	"quire/internal/window"
	"quire/web"
)

var version = "dev"

func init() { runtime.LockOSThread() } // the window must own the main thread

func xdg(env, fallback string) string {
	if d := os.Getenv(env); filepath.IsAbs(d) {
		return filepath.Join(d, "quire")
	}
	h, err := os.UserHomeDir()
	if err != nil {
		h = os.TempDir()
	}
	return filepath.Join(h, fallback, "quire")
}

func folders() server.Dirs {
	if d := os.Getenv("LOCALAPPDATA"); runtime.GOOS == "windows" && filepath.IsAbs(d) {
		os.Setenv("PATH", os.Getenv("PATH")+";"+filepath.Join(os.Getenv("ProgramFiles"), "Tesseract-OCR"))
		d = filepath.Join(d, "Quire")
		c := filepath.Join(d, "Data")
		return server.Dirs{Config: c, Data: c, State: c, Cache: filepath.Join(d, "Cache")}
	}
	if h, err := os.UserHomeDir(); err == nil && runtime.GOOS == "darwin" {
		// Programs started from the Dock do not see the shell's PATH, and
		// Tesseract usually comes from Homebrew or MacPorts.
		os.Setenv("PATH", os.Getenv("PATH")+":/opt/homebrew/bin:/usr/local/bin:/opt/local/bin")
		d := filepath.Join(h, "Library", "Application Support", "Quire")
		return server.Dirs{Config: d, Data: d, State: d, Cache: filepath.Join(h, "Library", "Caches", "Quire")}
	}
	return server.Dirs{Config: xdg("XDG_CONFIG_HOME", ".config"), Data: xdg("XDG_DATA_HOME", ".local/share"),
		Cache: xdg("XDG_CACHE_HOME", ".cache"), State: xdg("XDG_STATE_HOME", ".local/state")}
}

func main() {
	log.SetFlags(0)
	log.SetPrefix("quire: ")
	showVersion := flag.Bool("version", false, "print the version and exit")
	browser := flag.Bool("browser", false, "use a browser window instead of the native one")
	serve := flag.Bool("serve", false, "only print the address; do not open a window")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "Quire %s, a PDF editor.\n\nUsage: quire [options] [file.pdf ...]\n\nOptions:\n", version)
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVersion {
		fmt.Println("quire", version)
		return
	}
	var files []string
	for _, f := range flag.Args() {
		if p, err := filepath.Abs(f); err == nil {
			files = append(files, p)
		}
	}
	debug.SetGCPercent(50) // documents are big; prefer less memory over less work
	dirs := folders()
	eng, err := engine.New(dirs.Cache)
	if err != nil {
		log.Fatal(err)
	}
	s := server.New(eng, dirs, web.Files, files)
	s.Version = version
	defer s.Close()

	if *serve {
		url, err := s.Listen()
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(url)
		c := make(chan os.Signal, 1)
		signal.Notify(c, os.Interrupt)
		<-c
		return
	}
	if !*browser {
		w, err := window.New("Quire", 1360, 880, filepath.Join(dirs.Cache, "webview"))
		if err == nil {
			s.Host = server.Host{OpenDialog: w.OpenDialog, SaveDialog: w.SaveDialog, Quit: w.Quit, FullScreen: w.FullScreen}
			w.OnFiles = s.Queue
			url, err := s.Listen()
			if err != nil {
				log.Fatal(err)
			}
			w.Run(url)
			return
		}
		log.Printf("%v; using a browser window instead", err)
	}
	done := make(chan struct{}, 1)
	s.Host.Quit = func() { time.AfterFunc(300*time.Millisecond, func() { done <- struct{}{} }) }
	url, err := s.Listen()
	if err != nil {
		log.Fatal(err)
	}
	wait, err := window.Browser(url, filepath.Join(dirs.Cache, "browser"))
	if err != nil {
		fmt.Println("Open this address in a browser:", url)
	}
	go func() {
		if wait != nil {
			wait()
		}
		// The page keeps a connection open; leave once it has been gone.
		for !s.Idle(8 * time.Second) {
			time.Sleep(time.Second)
		}
		done <- struct{}{}
	}()
	<-done
}
