// Package window shows the editor in a native window.
//
// GTK and WebKitGTK are loaded at run time, so the program starts even where
// they are missing and can fall back to a browser window.
package window

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
)

// ErrUnavailable means no usable WebKitGTK was found.
var ErrUnavailable = errors.New("WebKitGTK is not installed")

// Native is a GTK window holding a WebKit view.
type Native struct {
	win, view uintptr
	tasks     chan func()
	idle      uintptr
}

var (
	gtkInitCheck       func(uintptr, uintptr) bool
	gtkWindowNew       func(int32) uintptr
	gtkSetTitle        func(uintptr, string)
	gtkSetSize         func(uintptr, int32, int32)
	gtkSetIconName     func(uintptr, string)
	gtkAdd             func(uintptr, uintptr)
	gtkShowAll         func(uintptr)
	gtkMain            func()
	gtkMainQuit        func()
	gtkMaximize        func(uintptr)
	gtkChooserNew      func(string, uintptr, int32, string, string) uintptr
	gtkDialogRun       func(uintptr) int32
	gtkChooserMultiple func(uintptr, bool)
	gtkChooserName     func(uintptr, string)
	gtkChooserFolder   func(uintptr, string) bool
	gtkChooserConfirm  func(uintptr, bool)
	gtkChooserFiles    func(uintptr) uintptr
	gtkChooserFile     func(uintptr) uintptr
	gtkFilterNew       func() uintptr
	gtkFilterName      func(uintptr, string)
	gtkFilterPattern   func(uintptr, string)
	gtkChooserFilter   func(uintptr, uintptr)
	gSignal            func(uintptr, string, uintptr, uintptr, uintptr, int32) uint64
	gIdleAdd           func(uintptr, uintptr) uint32
	gFree              func(uintptr)
	gUnref             func(uintptr)
	gSetPrgname        func(string)
	wkNew              func() uintptr
	wkLoad             func(uintptr, string)
	wkEval             func(uintptr, string, int64, uintptr, uintptr, uintptr, uintptr, uintptr)
	wkRun              func(uintptr, string, uintptr, uintptr, uintptr)
)

func open(names ...string) uintptr {
	for _, n := range names {
		if h, err := purego.Dlopen(n, purego.RTLD_NOW|purego.RTLD_GLOBAL); err == nil {
			return h
		}
	}
	return 0
}

// New prepares a window. It must be called from the main goroutine, which has
// to be locked to its thread.
func New(title string, w, h int) (*Native, error) {
	runtime.LockOSThread()
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return nil, errors.New("no graphical session")
	}
	if c := open("libc.so.6"); c != 0 {
		var setenv func(string, string, int32) int32
		purego.RegisterLibFunc(&setenv, c, "setenv")
		if _, err := os.Stat("/proc/driver/nvidia/version"); err == nil {
			// WebKit's DMA-BUF renderer shows blank windows on this driver.
			setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1", 0)
		}
	}
	wk := open("libwebkit2gtk-4.1.so.0", "libwebkit2gtk-4.0.so.37")
	gtk := open("libgtk-3.so.0")
	gobj := open("libgobject-2.0.so.0")
	glib := open("libglib-2.0.so.0")
	if wk == 0 || gtk == 0 || gobj == 0 || glib == 0 {
		return nil, ErrUnavailable
	}
	for _, f := range []struct {
		p    any
		lib  uintptr
		name string
	}{
		{&gtkInitCheck, gtk, "gtk_init_check"}, {&gtkWindowNew, gtk, "gtk_window_new"}, {&gtkSetTitle, gtk, "gtk_window_set_title"},
		{&gtkSetSize, gtk, "gtk_window_set_default_size"}, {&gtkSetIconName, gtk, "gtk_window_set_icon_name"}, {&gtkAdd, gtk, "gtk_container_add"},
		{&gtkShowAll, gtk, "gtk_widget_show_all"}, {&gtkMain, gtk, "gtk_main"}, {&gtkMainQuit, gtk, "gtk_main_quit"}, {&gtkMaximize, gtk, "gtk_window_maximize"},
		{&gtkChooserNew, gtk, "gtk_file_chooser_native_new"}, {&gtkDialogRun, gtk, "gtk_native_dialog_run"},
		{&gtkChooserMultiple, gtk, "gtk_file_chooser_set_select_multiple"}, {&gtkChooserName, gtk, "gtk_file_chooser_set_current_name"},
		{&gtkChooserFolder, gtk, "gtk_file_chooser_set_current_folder"}, {&gtkChooserConfirm, gtk, "gtk_file_chooser_set_do_overwrite_confirmation"},
		{&gtkChooserFiles, gtk, "gtk_file_chooser_get_filenames"}, {&gtkChooserFile, gtk, "gtk_file_chooser_get_filename"},
		{&gtkFilterNew, gtk, "gtk_file_filter_new"}, {&gtkFilterName, gtk, "gtk_file_filter_set_name"}, {&gtkFilterPattern, gtk, "gtk_file_filter_add_pattern"},
		{&gtkChooserFilter, gtk, "gtk_file_chooser_add_filter"},
		{&gSignal, gobj, "g_signal_connect_data"}, {&gUnref, gobj, "g_object_unref"}, {&gIdleAdd, glib, "g_idle_add"}, {&gFree, glib, "g_free"}, {&gSetPrgname, glib, "g_set_prgname"},
		{&wkNew, wk, "webkit_web_view_new"}, {&wkLoad, wk, "webkit_web_view_load_uri"},
	} {
		if _, err := purego.Dlsym(f.lib, f.name); err != nil {
			return nil, ErrUnavailable
		}
		purego.RegisterLibFunc(f.p, f.lib, f.name)
	}
	if _, err := purego.Dlsym(wk, "webkit_web_view_evaluate_javascript"); err == nil {
		purego.RegisterLibFunc(&wkEval, wk, "webkit_web_view_evaluate_javascript")
	} else if _, err := purego.Dlsym(wk, "webkit_web_view_run_javascript"); err == nil {
		purego.RegisterLibFunc(&wkRun, wk, "webkit_web_view_run_javascript")
	} else {
		return nil, ErrUnavailable
	}
	gSetPrgname("quire")
	if !gtkInitCheck(0, 0) {
		return nil, errors.New("cannot open the display")
	}
	n := &Native{win: gtkWindowNew(0), view: wkNew(), tasks: make(chan func(), 64)}
	gtkSetTitle(n.win, title)
	gtkSetSize(n.win, int32(w), int32(h))
	gtkSetIconName(n.win, "quire")
	gtkAdd(n.win, n.view)
	n.idle = purego.NewCallback(func(uintptr) uintptr {
		select {
		case f := <-n.tasks:
			f()
		default:
		}
		return 0 // run once
	})
	// Closing the window asks the page first, so unsaved work is not lost.
	gSignal(n.win, "delete-event", purego.NewCallback(func(_, _, _ uintptr) uintptr {
		n.eval("window.quireClose ? window.quireClose() : fetch('/api/quit',{method:'POST'})")
		return 1
	}), 0, 0, 0)
	gSignal(n.win, "destroy", purego.NewCallback(func(_, _ uintptr) uintptr { gtkMainQuit(); return 0 }), 0, 0, 0)
	return n, nil
}

func (n *Native) eval(js string) {
	if wkEval != nil {
		wkEval(n.view, js, -1, 0, 0, 0, 0, 0)
	} else {
		wkRun(n.view, js, 0, 0, 0)
	}
}

// Do runs f on the GTK thread and waits for it.
func (n *Native) Do(f func()) {
	done := make(chan struct{})
	n.tasks <- func() { defer close(done); f() }
	gIdleAdd(n.idle, 0)
	<-done
}

// Run shows url and blocks until the window is gone.
func (n *Native) Run(url string) {
	wkLoad(n.view, url)
	gtkShowAll(n.win)
	gtkMain()
}

// Quit ends Run.
func (n *Native) Quit() {
	n.tasks <- func() { gtkMainQuit() }
	gIdleAdd(n.idle, 0)
}

func gostr(p uintptr) string {
	if p == 0 {
		return ""
	}
	base := *(*unsafe.Pointer)(unsafe.Pointer(&p))
	k := 0
	for *(*byte)(unsafe.Add(base, k)) != 0 {
		k++
	}
	return string(unsafe.Slice((*byte)(base), k))
}

const (
	actionOpen, actionSave = 0, 1
	responseAccept         = -3
)

// OpenDialog asks for existing files.
func (n *Native) OpenDialog(title string, images, multiple bool) (out []string, err error) {
	n.Do(func() {
		c := gtkChooserNew(title, n.win, actionOpen, "_Open", "_Cancel")
		defer gUnref(c)
		gtkChooserMultiple(c, multiple)
		add := func(name string, pats ...string) {
			f := gtkFilterNew()
			gtkFilterName(f, name)
			for _, p := range pats {
				gtkFilterPattern(f, p)
			}
			gtkChooserFilter(c, f)
		}
		pdf := []string{"*.pdf", "*.PDF"}
		img := []string{"*.png", "*.jpg", "*.jpeg", "*.PNG", "*.JPG", "*.JPEG"}
		switch {
		case strings.Contains(title, "digital ID"):
			add("Digital IDs", "*.p12", "*.pfx", "*.P12", "*.PFX")
		case images && strings.Contains(title, "picture"):
			add("Pictures", img...)
		case images:
			add("PDFs and pictures", append(pdf, img...)...)
		default:
			add("PDF documents", pdf...)
		}
		add("All files", "*")
		if gtkDialogRun(c) != responseAccept {
			return
		}
		type gslist struct {
			data, next uintptr
		}
		for l := gtkChooserFiles(c); l != 0; {
			node := *(*gslist)(*(*unsafe.Pointer)(unsafe.Pointer(&l)))
			out = append(out, gostr(node.data))
			gFree(node.data)
			l = node.next
		}
	})
	return
}

// SaveDialog asks where to write; name may include a folder.
func (n *Native) SaveDialog(title, name string) (out string, err error) {
	n.Do(func() {
		c := gtkChooserNew(title, n.win, actionSave, "_Save", "_Cancel")
		defer gUnref(c)
		gtkChooserConfirm(c, true)
		if d := filepath.Dir(name); filepath.IsAbs(name) {
			gtkChooserFolder(c, d)
		}
		gtkChooserName(c, filepath.Base(name))
		if gtkDialogRun(c) == responseAccept {
			p := gtkChooserFile(c)
			out = gostr(p)
			gFree(p)
		}
	})
	return
}

// Browser opens url in a chrome-less Chromium window if one is installed and
// returns a function that waits for it to close; otherwise it uses the default
// browser and returns nil.
func Browser(url, profile string) (wait func() error, err error) {
	for _, b := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "brave-browser", "microsoft-edge", "vivaldi"} {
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
	return nil, exec.Command("xdg-open", url).Start()
}
