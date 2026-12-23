package window

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

// Native is a Win32 window holding a WebView2 view.
type Native struct {
	hwnd  uintptr
	view  *edge.Chromium
	tasks chan func()
	was   *placement // how the window was before it filled the screen
	// OnFiles is for desktops that hand files to a running program.
	// Windows starts another copy instead.
	OnFiles func([]string)
}

// ErrUnavailable means the WebView2 runtime is missing.
var ErrUnavailable = errors.New("the WebView2 runtime is not installed")

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	comdlg32 = windows.NewLazySystemDLL("comdlg32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")
)

func call(d *windows.LazyDLL, name string, a ...uintptr) uintptr {
	r, _, _ := d.NewProc(name).Call(a...)
	return r
}

func u16(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	if err != nil {
		p, _ = windows.UTF16PtrFromString("")
	}
	return p
}

type (
	wndClass struct {
		size, style                   uint32
		proc                          uintptr
		clsExtra, wndExtra            int32
		instance, icon, cursor, brush uintptr
		menu, name                    *uint16
		iconSm                        uintptr
	}
	message struct {
		hwnd           uintptr
		id             uint32
		wparam, lparam uintptr
		time           uint32
		x, y           int32
		private        uint32
	}
	placement struct {
		size, flags, show uint32
		min, max          [2]int32
		normal            [4]int32
	}
	monitorInfo struct {
		size          uint32
		monitor, work [4]int32
		flags         uint32
	}
	minMax struct{ reserved, maxSize, maxPos, minTrack, maxTrack [2]int32 }
)

const (
	wmDestroy, wmMove, wmSize, wmSetFocus, wmClose, wmGetMinMax, wmMoving, wmApp = 0x02, 0x03, 0x05, 0x07, 0x10, 0x24, 0x216, 0x8000

	overlapped    = 0x00CF0000
	appIcon       = 2 // the manifest is 1
	captionColour = 35
	captionText   = 36
	useDark       = 20
	brandColorref = 0x2E3B0C // 0x00BBGGRR
	whiteColorref = 0xFFFFFF
	sizeMinimized = 1
	defaultDPI    = 96
	smCxScreen    = 0
	smCyScreen    = 1
	idcArrow      = 32512
	swShow        = 5
	coinitSTA     = 2
	gwlStyle      = ^uintptr(15) // -16
	nearest       = 2
	swpKeep       = 0x1 | 0x2 | 0x4 | 0x200 // size, position and order
	swpFrame      = 0x20
)

// New prepares a window. It must be called from the main goroutine, which has
// to be locked to its thread. dir is where the web view keeps its files.
func New(title string, w, h int, dir string) (*Native, error) {
	runtime.LockOSThread()
	if v, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString(""); err != nil || v == "" {
		return nil, ErrUnavailable
	}
	call(ole32, "CoInitializeEx", 0, coinitSTA)
	n := &Native{tasks: make(chan func(), 64)}
	inst := call(kernel32, "GetModuleHandleW", 0)
	icon := call(user32, "LoadIconW", inst, appIcon)
	name := u16("QuireWindow")
	wc := wndClass{proc: syscall.NewCallback(n.proc), instance: inst, icon: icon, iconSm: icon,
		cursor: call(user32, "LoadCursorW", 0, idcArrow), name: name}
	wc.size = uint32(unsafe.Sizeof(wc))
	if call(user32, "RegisterClassExW", uintptr(unsafe.Pointer(&wc))) == 0 {
		return nil, errors.New("cannot create a window")
	}
	dpi := int(call(user32, "GetDpiForSystem"))
	if dpi == 0 {
		dpi = defaultDPI
	}
	sw, sh := int(call(user32, "GetSystemMetrics", smCxScreen)), int(call(user32, "GetSystemMetrics", smCyScreen))
	w, h = min(w*dpi/defaultDPI, sw*95/100), min(h*dpi/defaultDPI, sh*90/100)
	n.hwnd = call(user32, "CreateWindowExW", 0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(u16(title))), overlapped,
		uintptr((sw-w)/2), uintptr(max(0, (sh-h)/2-20)), uintptr(w), uintptr(h), 0, 0, inst, 0)
	if n.hwnd == 0 {
		return nil, errors.New("cannot create a window")
	}
	// Windows 11 lets the title bar take the colour of the header below it;
	// Windows 10 ignores the last two.
	for _, a := range [][2]uint32{{useDark, 1}, {captionColour, brandColorref}, {captionText, whiteColorref}} {
		v := a[1]
		if dwmapi.NewProc("DwmSetWindowAttribute").Find() == nil {
			call(dwmapi, "DwmSetWindowAttribute", n.hwnd, uintptr(a[0]), uintptr(unsafe.Pointer(&v)), 4)
		}
	}
	v := edge.NewChromium()
	v.DataPath = dir
	v.NavigationCompletedCallback = func(*edge.ICoreWebView2, *edge.ICoreWebView2NavigationCompletedEventArgs) { n.redraw() }
	v.Embed(n.hwnd)
	n.view = v
	if s, err := v.GetSettings(); err == nil {
		s.PutAreDevToolsEnabled(false)
		s.PutAreDefaultContextMenusEnabled(false)
		s.PutIsStatusBarEnabled(false)
		s.PutAreBrowserAcceleratorKeysEnabled(false)
		s.PutIsZoomControlEnabled(false)
		s.PutIsSwipeNavigationEnabled(false)
	}
	v.PutIsPasswordAutosaveEnabled(false)
	v.PutIsGeneralAutofillEnabled(false)
	v.Resize()
	return n, nil
}

func (n *Native) proc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	switch msg {
	case wmApp:
		select {
		case f := <-n.tasks:
			f()
		default:
		}
		return 0
	case wmSize:
		if n.view != nil && wp != sizeMinimized {
			n.view.Resize()
		}
	case wmMove, wmMoving:
		if n.view != nil {
			n.view.NotifyParentWindowPositionChanged()
		}
	case wmSetFocus:
		if n.view != nil {
			n.view.Focus()
		}
	case wmGetMinMax:
		d := int32(call(user32, "GetDpiForWindow", hwnd))
		if d == 0 {
			d = defaultDPI
		}
		(*(**minMax)(unsafe.Pointer(&lp))).minTrack = [2]int32{740 * d / defaultDPI, 520 * d / defaultDPI}
		return 0
	case wmClose:
		// Closing asks the page first, so unsaved work is not lost.
		if n.view != nil {
			n.view.Eval("window.quireClose ? window.quireClose() : fetch('/api/quit',{method:'POST'})")
		}
		return 0
	case wmDestroy:
		call(user32, "PostQuitMessage", 0)
		return 0
	}
	return call(user32, "DefWindowProcW", hwnd, uintptr(msg), wp, lp)
}

// redraw makes the page appear. A view made while its window was hidden stays
// blank until its visibility changes (WebView2Feedback issue 1077).
func (n *Native) redraw() {
	if n.view == nil {
		return
	}
	n.view.Hide()
	n.view.Show()
	n.view.Resize()
}

func (n *Native) post(f func()) {
	n.tasks <- f
	call(user32, "PostMessageW", n.hwnd, wmApp, 0, 0)
}

// Do runs f on the window's thread and waits for it.
func (n *Native) Do(f func()) {
	done := make(chan struct{})
	n.post(func() { defer close(done); f() })
	<-done
}

// Run shows url and blocks until the window is gone.
func (n *Native) Run(url string) {
	n.view.Navigate(url)
	call(user32, "ShowWindow", n.hwnd, swShow)
	n.redraw()
	call(user32, "SetForegroundWindow", n.hwnd)
	n.view.Focus()
	var m message
	for int32(call(user32, "GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0)) > 0 {
		call(user32, "TranslateMessage", uintptr(unsafe.Pointer(&m)))
		call(user32, "DispatchMessageW", uintptr(unsafe.Pointer(&m)))
	}
}

// FullScreen covers the whole screen, or goes back to the window as it was.
func (n *Native) FullScreen(on bool) {
	n.Do(func() {
		if on == (n.was != nil) {
			return
		}
		style := call(user32, "GetWindowLongPtrW", n.hwnd, gwlStyle)
		if !on {
			call(user32, "SetWindowLongPtrW", n.hwnd, gwlStyle, style|overlapped)
			call(user32, "SetWindowPlacement", n.hwnd, uintptr(unsafe.Pointer(n.was)))
			call(user32, "SetWindowPos", n.hwnd, 0, 0, 0, 0, 0, swpKeep|swpFrame)
			n.was = nil
			return
		}
		p, m := &placement{}, monitorInfo{}
		p.size, m.size = uint32(unsafe.Sizeof(*p)), uint32(unsafe.Sizeof(m))
		if call(user32, "GetWindowPlacement", n.hwnd, uintptr(unsafe.Pointer(p))) == 0 ||
			call(user32, "GetMonitorInfoW", call(user32, "MonitorFromWindow", n.hwnd, nearest), uintptr(unsafe.Pointer(&m))) == 0 {
			return
		}
		n.was = p
		call(user32, "SetWindowLongPtrW", n.hwnd, gwlStyle, style&^overlapped)
		r := m.monitor
		call(user32, "SetWindowPos", n.hwnd, 0, uintptr(r[0]), uintptr(r[1]), uintptr(r[2]-r[0]), uintptr(r[3]-r[1]), 0x200|swpFrame)
	})
}

// Quit ends Run.
func (n *Native) Quit() {
	n.post(func() {
		n.view.ShuttingDown()
		call(user32, "DestroyWindow", n.hwnd)
	})
}

type openFileName struct {
	size                   uint32
	owner, instance        uintptr
	filter, customFilter   *uint16
	maxCustom, filterIndex uint32
	file                   *uint16
	maxFile                uint32
	fileTitle              *uint16
	maxFileTitle           uint32
	initialDir, title      *uint16
	flags                  uint32
	fileOffset, fileExt    uint16
	defExt                 *uint16
	custData, hook         uintptr
	template               *uint16
	reserved               uintptr
	reserved2, flagsEx     uint32
}

const (
	ofnOverwrite, ofnHideReadonly, ofnNoChangeDir, ofnMulti, ofnPathExists, ofnFileExists, ofnExplorer = 0x2, 0x4, 0x8, 0x200, 0x800, 0x1000, 0x80000
)

// filter joins name and pattern pairs the way the common dialogs want them.
func filter(pairs ...string) *uint16 {
	var b []uint16
	for _, p := range pairs {
		b = append(b, windows.StringToUTF16(p)...)
	}
	return &append(b, 0)[0]
}

func (n *Native) ask(proc, title, dir, name, ext string, f *uint16, flags uint32) []uint16 {
	buf := make([]uint16, 1<<16)
	copy(buf, windows.StringToUTF16(name))
	o := openFileName{owner: n.hwnd, filter: f, file: &buf[0], maxFile: uint32(len(buf)), title: u16(title),
		flags: flags | ofnExplorer | ofnNoChangeDir | ofnHideReadonly | ofnPathExists}
	o.size = uint32(unsafe.Sizeof(o))
	if dir != "" {
		o.initialDir = u16(dir)
	}
	if ext != "" {
		o.defExt = u16(ext)
	}
	ok := call(comdlg32, proc, uintptr(unsafe.Pointer(&o)))
	runtime.KeepAlive(buf)
	n.view.Focus()
	if ok == 0 {
		return nil
	}
	return buf
}

// OpenDialog asks for existing files.
func (n *Native) OpenDialog(title string, images, multiple bool) (out []string, err error) {
	const pdf, img, all = "*.pdf", "*.png;*.jpg;*.jpeg", "*.*"
	var f *uint16
	switch {
	case strings.Contains(title, "digital ID"):
		f = filter("Digital IDs", "*.p12;*.pfx", "All files", all)
	case images && strings.Contains(title, "picture"):
		f = filter("Pictures", img, "All files", all)
	case images:
		f = filter("PDFs and pictures", pdf+";"+img, "All files", all)
	default:
		f = filter("PDF documents", pdf, "All files", all)
	}
	flags := uint32(ofnFileExists)
	if multiple {
		flags |= ofnMulti
	}
	n.Do(func() { out = chosen(n.ask("GetOpenFileNameW", title, "", "", "", f, flags)) })
	return
}

// chosen splits the answer: one path, or a folder followed by names.
func chosen(b []uint16) (out []string) {
	var parts []string
	for len(b) > 0 && b[0] != 0 {
		s := windows.UTF16ToString(b)
		parts = append(parts, s)
		b = b[len(windows.StringToUTF16(s)):]
	}
	if len(parts) < 2 {
		return parts
	}
	for _, p := range parts[1:] {
		out = append(out, filepath.Join(parts[0], p))
	}
	return
}

// SaveDialog asks where to write; name may include a folder.
func (n *Native) SaveDialog(title, name string) (out string, err error) {
	name = filepath.FromSlash(name)
	dir, ext := "", strings.TrimPrefix(filepath.Ext(name), ".")
	if filepath.IsAbs(name) {
		dir = filepath.Dir(name)
	}
	f := filter("All files", "*.*")
	if ext != "" {
		f = filter(strings.ToUpper(ext)+" file", "*."+ext, "All files", "*.*")
	}
	n.Do(func() {
		if b := n.ask("GetSaveFileNameW", title, dir, filepath.Base(name), ext, f, ofnOverwrite); b != nil {
			out = windows.UTF16ToString(b)
		}
	})
	return
}
