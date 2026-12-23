package server

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ours reports whether pid is a running copy of this program.
func ours(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	b := make([]uint16, 1024)
	n := uint32(len(b))
	if windows.QueryFullProcessImageName(h, 0, &b[0], &n) != nil {
		return false
	}
	return strings.HasPrefix(strings.ToLower(filepath.Base(windows.UTF16ToString(b[:n]))), "quire")
}

var (
	winspool = windows.NewLazySystemDLL("winspool.drv")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
)

func call(d *windows.LazyDLL, name string, a ...uintptr) uintptr {
	r, _, _ := d.NewProc(name).Call(a...)
	return r
}

func u16(s string) *uint16 {
	p, _ := windows.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	return p
}

func listPrinters() (out []printer, ok bool) {
	type info4 struct {
		name, server *uint16
		attributes   uint32
	}
	const local, connected = 2, 4
	var need, count uint32
	call(winspool, "EnumPrintersW", local|connected, 0, 4, 0, 0, uintptr(unsafe.Pointer(&need)), uintptr(unsafe.Pointer(&count)))
	if need == 0 {
		return nil, true
	}
	b := make([]byte, need)
	if call(winspool, "EnumPrintersW", local|connected, 0, 4, uintptr(unsafe.Pointer(&b[0])), uintptr(need), uintptr(unsafe.Pointer(&need)), uintptr(unsafe.Pointer(&count))) == 0 {
		return nil, true
	}
	def := make([]uint16, 512)
	n := uint32(len(def))
	call(winspool, "GetDefaultPrinterW", uintptr(unsafe.Pointer(&def[0])), uintptr(unsafe.Pointer(&n)))
	for _, p := range unsafe.Slice((*info4)(unsafe.Pointer(&b[0])), count) {
		s := windows.UTF16PtrToString(p.name)
		out = append(out, printer{s, s == windows.UTF16ToString(def)})
	}
	runtime.KeepAlive(b)
	return out, true
}

type docInfo struct {
	size                   int32
	name, output, datatype *uint16
	kind                   uint32
}

type bitmapInfo struct {
	size                   uint32
	w, h                   int32
	planes, bits           uint16
	compression, imageSize uint32
	xppm, yppm             int32
	used, important        uint32
}

// Offsets in DEVMODEW.
const dmFields, dmCopies, dmDuplex, dmCollate = 72, 86, 94, 100

func (s *Server) sendToPrinter(pdf []byte, title, name string, copies int, duplex bool) error {
	return s.printGDI(pdf, title, name, "", copies, duplex)
}

// printGDI draws every page on the printer. output, if set, is the file that
// a printer such as Microsoft Print to PDF writes to.
func (s *Server) printGDI(pdf []byte, title, name, output string, copies int, duplex bool) error {
	if name == "" {
		l, _ := listPrinters()
		for _, p := range l {
			if p.Default || name == "" {
				name = p.Name
			}
		}
	}
	failed := func(what string) error { return fmt.Errorf("printing failed: %s", what) }
	var hp uintptr
	if call(winspool, "OpenPrinterW", uintptr(unsafe.Pointer(u16(name))), uintptr(unsafe.Pointer(&hp)), 0) == 0 {
		return failed("the printer cannot be reached")
	}
	defer call(winspool, "ClosePrinter", hp)
	var mode []byte
	pn := uintptr(unsafe.Pointer(u16(name)))
	if n := int32(call(winspool, "DocumentPropertiesW", 0, hp, pn, 0, 0, 0)); n > dmCollate+2 {
		mode = make([]byte, n)
		mp := uintptr(unsafe.Pointer(&mode[0]))
		const out, in = 2, 8
		call(winspool, "DocumentPropertiesW", 0, hp, pn, mp, 0, out)
		put := func(at int, v int16) { *(*int16)(unsafe.Pointer(&mode[at])) = v }
		fields := (*uint32)(unsafe.Pointer(&mode[dmFields]))
		const dcCopies = 18
		if most := int32(call(winspool, "DeviceCapabilitiesW", pn, 0, dcCopies, 0, mp)); int(most) >= copies {
			put(dmCopies, int16(copies))
			put(dmCollate, 1)
			*fields |= 0x100 | 0x8000
			copies = 1
		}
		put(dmDuplex, 1)
		if duplex {
			put(dmDuplex, 2)
		}
		*fields |= 0x1000
		call(winspool, "DocumentPropertiesW", 0, hp, pn, mp, mp, in|out)
	}
	var mp uintptr
	if mode != nil {
		mp = uintptr(unsafe.Pointer(&mode[0]))
	}
	dc := call(gdi32, "CreateDCW", uintptr(unsafe.Pointer(u16("WINSPOOL"))), pn, 0, mp)
	if dc == 0 {
		return failed("the printer cannot be opened")
	}
	defer call(gdi32, "DeleteDC", dc)
	caps := func(i uintptr) float64 { return float64(int32(call(gdi32, "GetDeviceCaps", dc, i))) }
	pw, ph, dx, dy := caps(8), caps(10), caps(88), caps(90) // printable size, dots per inch
	if pw <= 0 || ph <= 0 || dx <= 0 || dy <= 0 {
		return failed("the printer does not say what paper it has")
	}
	key := "print" + newID()
	pages, err := s.eng.Pages(key, pdf)
	if err != nil {
		return err
	}
	di := docInfo{name: u16(title)}
	di.size = int32(unsafe.Sizeof(di))
	if output != "" {
		di.output = u16(output)
	}
	if int32(call(gdi32, "StartDocW", dc, uintptr(unsafe.Pointer(&di)))) <= 0 {
		return failed("the printer did not accept the document")
	}
	for range copies {
		for i, p := range pages {
			w, h := p.W/72*dx, p.H/72*dy
			turn := (w > h) != (pw > ph) && w != h
			if turn {
				w, h = p.H/72*dx, p.W/72*dy
			}
			k := min(1, pw/w, ph/h)
			w, h = w*k, h*k
			px := w
			if turn {
				px = h
			}
			b, err := s.eng.Render(key, pdf, i, int(math.Min(px*math.Min(1, 300/dx), 5000)))
			if err != nil {
				call(gdi32, "AbortDoc", dc)
				return err
			}
			img, err := png.Decode(bytes.NewReader(b))
			if err != nil {
				call(gdi32, "AbortDoc", dc)
				return err
			}
			pix, iw, ih := dib(img, turn)
			bi := bitmapInfo{w: int32(iw), h: -int32(ih), planes: 1, bits: 32}
			bi.size = uint32(unsafe.Sizeof(bi))
			ok := int32(call(gdi32, "StartPage", dc)) > 0
			if ok {
				call(gdi32, "SetStretchBltMode", dc, 4)
				n := call(gdi32, "StretchDIBits", dc, uintptr(int((pw-w)/2)), uintptr(int((ph-h)/2)), uintptr(int(w)), uintptr(int(h)), 0, 0, uintptr(iw), uintptr(ih),
					uintptr(unsafe.Pointer(&pix[0])), uintptr(unsafe.Pointer(&bi)), 0, 0xCC0020)
				ok = int32(n) > 0 && int32(call(gdi32, "EndPage", dc)) > 0
			}
			if !ok {
				call(gdi32, "AbortDoc", dc)
				return errors.New("printing failed: the printer stopped responding")
			}
		}
	}
	if int32(call(gdi32, "EndDoc", dc)) <= 0 {
		return failed("the printer did not finish")
	}
	return nil
}

// dib turns a picture into the pixel layout GDI wants, on its side if asked.
func dib(m image.Image, turn bool) (b []byte, w, h int) {
	r := m.Bounds()
	w, h = r.Dx(), r.Dy()
	if turn {
		w, h = h, w
	}
	b = make([]byte, w*h*4)
	for y := range r.Dy() {
		for x := range r.Dx() {
			cr, cg, cb, _ := m.At(r.Min.X+x, r.Min.Y+y).RGBA()
			o := (y*w + x) * 4
			if turn {
				o = (x*w + (w - 1 - y)) * 4
			}
			b[o], b[o+1], b[o+2], b[o+3] = byte(cb>>8), byte(cg>>8), byte(cr>>8), 255
		}
	}
	return
}
