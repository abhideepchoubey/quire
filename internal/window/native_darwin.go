package window

import (
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// Native is a Cocoa window holding a WebKit view.
type Native struct {
	app, win, view, del objc.ID
	tasks               chan func()
	quitting            bool
	full, moving, was   bool // full screen wanted by the page; a change under way; full before presenting
	// OnFiles receives documents opened from Finder or dropped on the Dock.
	OnFiles func([]string)
}

type (
	point struct{ X, Y float64 }
	rect  struct{ X, Y, W, H float64 }
)

var sel = objc.RegisterName

func class(name string) objc.ID { return objc.ID(objc.GetClass(name)) }
func alloc(name string) objc.ID { return class(name).Send(sel("alloc")) }
func nsstr(s string) objc.ID    { return class("NSString").Send(sel("stringWithUTF8String:"), s) }
func gostr(id objc.ID) string {
	if id == 0 {
		return ""
	}
	return objc.Send[string](id, sel("UTF8String"))
}
func items(a objc.ID) (out []objc.ID) {
	for i := uint(0); i < objc.Send[uint](a, sel("count")); i++ {
		out = append(out, a.Send(sel("objectAtIndex:"), i))
	}
	return
}

const (
	cmd   = 1 << 20
	shift = 1 << 17
	alt   = 1 << 19
)

// Commands the menus pass on to the page, by tag.
var commands = []string{"about", "prefs", "open", "blank", "combine", "save", "saveAs", "print", "close", "undo", "redo", "find", "zoomIn", "zoomOut", "fit", "keys", "present"}

// New prepares a window. It must be called from the main goroutine, which has
// to be locked to its thread.
func New(title string, w, h int, _ string) (*Native, error) {
	runtime.LockOSThread()
	for _, f := range []string{"AppKit", "WebKit"} {
		if _, err := purego.Dlopen("/System/Library/Frameworks/"+f+".framework/"+f, purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
			return nil, err
		}
	}
	class("NSAutoreleasePool").Send(sel("new"))
	n := &Native{tasks: make(chan func(), 64)}
	cls, err := objc.RegisterClass("QuireDelegate", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: sel("quireTask:"), Fn: func(objc.ID, objc.SEL, objc.ID) {
			select {
			case f := <-n.tasks:
				f()
			default:
			}
		}},
		{Cmd: sel("quireMenu:"), Fn: func(_ objc.ID, _ objc.SEL, it objc.ID) {
			if t := objc.Send[int](it, sel("tag")); t >= 0 && t < len(commands) {
				n.eval("window.quireMenu && window.quireMenu('" + commands[t] + "')")
			}
		}},
		// Closing asks the page first, so unsaved work is not lost.
		{Cmd: sel("windowShouldClose:"), Fn: func(objc.ID, objc.SEL, objc.ID) bool { n.ask(); return false }},
		{Cmd: sel("applicationShouldTerminate:"), Fn: func(objc.ID, objc.SEL, objc.ID) uint {
			if n.quitting {
				return 1
			}
			n.ask()
			return 0
		}},
		{Cmd: sel("applicationDidFinishLaunching:"), Fn: func(objc.ID, objc.SEL, objc.ID) {
			n.app.Send(sel("activateIgnoringOtherApps:"), true)
		}},
		{Cmd: sel("applicationSupportsSecureRestorableState:"), Fn: func(objc.ID, objc.SEL, objc.ID) bool { return true }},
		{Cmd: sel("application:openFiles:"), Fn: func(_ objc.ID, _ objc.SEL, app, files objc.ID) {
			var out []string
			for _, f := range items(files) {
				out = append(out, gostr(f))
			}
			if n.OnFiles != nil {
				n.OnFiles(out)
				n.eval("window.quireOpen && window.quireOpen()")
			}
			app.Send(sel("replyToOpenOrPrint:"), uint(0))
		}},
		// Going in and out is animated and ignores orders meanwhile, so they
		// are looked at again when it ends.
		{Cmd: sel("windowDidEnterFullScreen:"), Fn: func(objc.ID, objc.SEL, objc.ID) {
			if n.moving {
				n.moving = false
				n.settle()
			}
		}},
		{Cmd: sel("windowDidExitFullScreen:"), Fn: func(objc.ID, objc.SEL, objc.ID) {
			if n.moving {
				n.moving = false
				n.settle()
			} else if n.full {
				n.full = false
				n.eval("window.quireWindowed && window.quireWindowed()")
			}
		}},
		{Cmd: sel("webViewWebContentProcessDidTerminate:"), Fn: func(_ objc.ID, _ objc.SEL, v objc.ID) { v.Send(sel("reload")) }},
	})
	if err != nil {
		return nil, err
	}
	n.del = objc.ID(cls).Send(sel("new"))

	// Files on the command line are handled by us, not by AppKit.
	class("NSUserDefaults").Send(sel("standardUserDefaults")).Send(sel("registerDefaults:"),
		class("NSDictionary").Send(sel("dictionaryWithObject:forKey:"), nsstr("NO"), nsstr("NSTreatUnknownArgumentsAsOpen")))
	n.app = class("NSApplication").Send(sel("sharedApplication"))
	n.app.Send(sel("setActivationPolicy:"), 0)
	n.app.Send(sel("setDelegate:"), n.del)
	n.menus(title)

	frame := rect{0, 0, float64(w), float64(h)}
	const titled, closable, miniaturizable, resizable = 1, 2, 4, 8
	n.win = alloc("NSWindow").Send(sel("initWithContentRect:styleMask:backing:defer:"), frame, uint(titled|closable|miniaturizable|resizable), uint(2), false)
	n.win.Send(sel("setReleasedWhenClosed:"), false)
	n.win.Send(sel("setTitle:"), nsstr(title))
	// The title bar takes the colour of the header below it.
	n.win.Send(sel("setTitleVisibility:"), 1)
	n.win.Send(sel("setTitlebarAppearsTransparent:"), true)
	n.win.Send(sel("setBackgroundColor:"), class("NSColor").Send(sel("colorWithSRGBRed:green:blue:alpha:"), 12/255.0, 59/255.0, 46/255.0, 1.0))
	n.win.Send(sel("setContentMinSize:"), point{720, 480})
	n.win.Send(sel("setDelegate:"), n.del)
	n.view = alloc("WKWebView").Send(sel("initWithFrame:configuration:"), frame, class("WKWebViewConfiguration").Send(sel("new")))
	n.view.Send(sel("setNavigationDelegate:"), n.del)
	n.win.Send(sel("setContentView:"), n.view)
	n.win.Send(sel("center"))
	n.win.Send(sel("setFrameAutosaveName:"), nsstr("main"))
	return n, nil
}

func (n *Native) menus(name string) {
	bar := alloc("NSMenu").Send(sel("init"))
	menu := func(title string) objc.ID {
		m := alloc("NSMenu").Send(sel("initWithTitle:"), nsstr(title))
		it := bar.Send(sel("addItemWithTitle:action:keyEquivalent:"), nsstr(title), objc.SEL(0), nsstr(""))
		it.Send(sel("setSubmenu:"), m)
		return m
	}
	add := func(m objc.ID, title, action, key string, mods uint) objc.ID {
		it := m.Send(sel("addItemWithTitle:action:keyEquivalent:"), nsstr(title), sel(action), nsstr(key))
		it.Send(sel("setKeyEquivalentModifierMask:"), mods)
		return it
	}
	page := func(m objc.ID, title, command, key string, mods uint) {
		it := add(m, title, "quireMenu:", key, mods)
		it.Send(sel("setTarget:"), n.del)
		for i, c := range commands {
			if c == command {
				it.Send(sel("setTag:"), i)
			}
		}
	}
	line := func(m objc.ID) { m.Send(sel("addItem:"), class("NSMenuItem").Send(sel("separatorItem"))) }

	m := menu(name)
	page(m, "About "+name, "about", "", 0)
	line(m)
	page(m, "Settings…", "prefs", ",", cmd)
	line(m)
	add(m, "Hide "+name, "hide:", "h", cmd)
	add(m, "Hide Others", "hideOtherApplications:", "h", cmd|alt)
	add(m, "Show All", "unhideAllApplications:", "", 0)
	line(m)
	add(m, "Quit "+name, "terminate:", "q", cmd)

	m = menu("File")
	page(m, "New Blank Document", "blank", "n", cmd)
	page(m, "Open…", "open", "o", cmd)
	page(m, "Combine Files…", "combine", "", 0)
	line(m)
	page(m, "Close Document", "close", "w", cmd)
	page(m, "Save", "save", "s", cmd)
	page(m, "Save As…", "saveAs", "s", cmd|shift)
	line(m)
	page(m, "Print…", "print", "p", cmd)

	m = menu("Edit")
	page(m, "Undo", "undo", "z", cmd)
	page(m, "Redo", "redo", "z", cmd|shift)
	line(m)
	add(m, "Cut", "cut:", "x", cmd)
	add(m, "Copy", "copy:", "c", cmd)
	add(m, "Paste", "paste:", "v", cmd)
	add(m, "Select All", "selectAll:", "a", cmd)
	line(m)
	page(m, "Find…", "find", "f", cmd)

	m = menu("View")
	page(m, "Zoom In", "zoomIn", "+", cmd)
	page(m, "Zoom Out", "zoomOut", "-", cmd)
	page(m, "Fit Width", "fit", "0", cmd)
	line(m)
	page(m, "Present", "present", "p", cmd|shift)
	add(m, "Enter Full Screen", "toggleFullScreen:", "f", cmd|1<<18)

	m = menu("Window")
	add(m, "Minimize", "performMiniaturize:", "m", cmd)
	add(m, "Zoom", "performZoom:", "", 0)
	n.app.Send(sel("setWindowsMenu:"), m)

	m = menu("Help")
	page(m, "Keyboard Shortcuts", "keys", "", 0)
	n.app.Send(sel("setMainMenu:"), bar)
}

func (n *Native) ask() {
	n.eval("window.quireClose ? window.quireClose() : fetch('/api/quit',{method:'POST'})")
}

func (n *Native) eval(js string) {
	n.view.Send(sel("evaluateJavaScript:completionHandler:"), nsstr(js+";0"), objc.ID(0))
}

func (n *Native) post(f func()) {
	n.tasks <- f
	n.del.Send(sel("performSelectorOnMainThread:withObject:waitUntilDone:"), sel("quireTask:"), objc.ID(0), false)
}

// Do runs f on the main thread and waits for it.
func (n *Native) Do(f func()) {
	done := make(chan struct{})
	n.post(func() { defer close(done); f() })
	<-done
}

// Run shows url and blocks until the program ends.
func (n *Native) Run(url string) {
	u := class("NSURL").Send(sel("URLWithString:"), nsstr(url))
	n.view.Send(sel("loadRequest:"), class("NSURLRequest").Send(sel("requestWithURL:"), u))
	n.win.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
	n.win.Send(sel("makeFirstResponder:"), n.view)
	n.app.Send(sel("run"))
}

// FullScreen covers the whole screen, or goes back to the window as it was.
func (n *Native) FullScreen(on bool) {
	n.Do(func() {
		if on {
			n.was = n.isFull()
		}
		n.full = on || n.was
		if !n.moving {
			n.settle()
		}
	})
}

func (n *Native) isFull() bool {
	const fullScreen = 1 << 14
	return objc.Send[uint](n.win, sel("styleMask"))&fullScreen != 0
}

func (n *Native) settle() {
	if n.isFull() != n.full {
		n.moving = true
		n.win.Send(sel("toggleFullScreen:"), objc.ID(0))
	}
}

// Quit ends the program.
func (n *Native) Quit() {
	n.post(func() {
		n.quitting = true
		n.app.Send(sel("terminate:"), objc.ID(0))
	})
}

func types(p objc.ID, ext ...string) {
	a := class("NSMutableArray").Send(sel("array"))
	for _, e := range ext {
		a.Send(sel("addObject:"), nsstr(e))
	}
	p.Send(sel("setAllowedFileTypes:"), a)
}

func folder(p objc.ID, dir string) {
	p.Send(sel("setDirectoryURL:"), class("NSURL").Send(sel("fileURLWithPath:isDirectory:"), nsstr(dir), true))
}

func (n *Native) modal(p objc.ID) bool {
	ok := objc.Send[int](p, sel("runModal")) == 1
	n.win.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
	return ok
}

// OpenDialog asks for existing files.
func (n *Native) OpenDialog(title string, images, multiple bool) (out []string, err error) {
	n.Do(func() {
		p := class("NSOpenPanel").Send(sel("openPanel"))
		p.Send(sel("setMessage:"), nsstr(title))
		p.Send(sel("setAllowsMultipleSelection:"), multiple)
		switch {
		case strings.Contains(title, "digital ID"):
			types(p, "p12", "pfx")
		case images && strings.Contains(title, "picture"):
			types(p, "png", "jpg", "jpeg")
		case images:
			types(p, "pdf", "png", "jpg", "jpeg")
		default:
			types(p, "pdf")
		}
		if n.modal(p) {
			for _, u := range items(p.Send(sel("URLs"))) {
				out = append(out, gostr(u.Send(sel("path"))))
			}
		}
	})
	return
}

// SaveDialog asks where to write; name may include a folder.
func (n *Native) SaveDialog(title, name string) (out string, err error) {
	n.Do(func() {
		p := class("NSSavePanel").Send(sel("savePanel"))
		p.Send(sel("setMessage:"), nsstr(title))
		p.Send(sel("setCanCreateDirectories:"), true)
		if filepath.IsAbs(name) {
			folder(p, filepath.Dir(name))
		}
		if e := strings.TrimPrefix(filepath.Ext(name), "."); e != "" {
			types(p, e)
		}
		p.Send(sel("setNameFieldStringValue:"), nsstr(filepath.Base(name)))
		if n.modal(p) {
			out = gostr(p.Send(sel("URL")).Send(sel("path")))
		}
	})
	return
}
