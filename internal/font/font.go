// Package font provides the embedded text faces and a glyph subsetter.
//
// Liberation is metric-compatible with Helvetica, Times and Courier, so text
// typed in the editor lines up exactly with what other PDF readers show.
package font

import (
	"embed"
	"encoding/binary"
	"errors"
	"sort"
	"sync"

	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

//go:embed ttf/*.ttf
var files embed.FS

// Face is a parsed TrueType font.
type Face struct {
	Name       string
	Data       []byte
	UnitsPerEm int
	Ascent     int // 1000-unit em
	Descent    int // 1000-unit em, negative
	f          *sfnt.Font
	mu         sync.Mutex
	buf        sfnt.Buffer
}

var (
	cacheMu sync.Mutex
	cache   = map[string]*Face{}
)

// Families the editor offers.
const (
	Sans  = "sans"
	Serif = "serif"
	Mono  = "mono"
)

// Get returns an embedded face.
func Get(family string, bold, italic bool) *Face {
	n := "LiberationSans-"
	switch family {
	case Serif:
		n = "LiberationSerif-"
	case Mono:
		n = "LiberationMono-"
	}
	switch {
	case bold && italic:
		n += "BoldItalic"
	case bold:
		n += "Bold"
	case italic:
		n += "Italic"
	default:
		n += "Regular"
	}
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if f := cache[n]; f != nil {
		return f
	}
	b, err := files.ReadFile("ttf/" + n + ".ttf")
	if err != nil {
		panic(err)
	}
	f, err := Parse(n, b)
	if err != nil {
		panic(err)
	}
	cache[n] = f
	return f
}

// File exposes a raw font file, for the web UI.
func File(name string) ([]byte, error) { return files.ReadFile("ttf/" + name) }

// Parse reads a TrueType font.
func Parse(name string, b []byte) (*Face, error) {
	f, err := sfnt.Parse(b)
	if err != nil {
		return nil, err
	}
	fc := &Face{Name: name, Data: b, f: f, UnitsPerEm: int(f.UnitsPerEm())}
	h := table(b, "hhea")
	if len(h) < 8 {
		return nil, errors.New("font has no hhea table")
	}
	fc.Ascent = int(int16(binary.BigEndian.Uint16(h[4:]))) * 1000 / fc.UnitsPerEm
	fc.Descent = int(int16(binary.BigEndian.Uint16(h[6:]))) * 1000 / fc.UnitsPerEm
	return fc, nil
}

// Glyph maps a rune to its glyph index; 0 means missing.
func (f *Face) Glyph(r rune) uint16 {
	f.mu.Lock()
	defer f.mu.Unlock()
	g, _ := f.f.GlyphIndex(&f.buf, r)
	return uint16(g)
}

// Advance returns a glyph width in 1/1000 em.
func (f *Face) Advance(g uint16) float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, err := f.f.GlyphAdvance(&f.buf, sfnt.GlyphIndex(g), fixed.I(f.UnitsPerEm), 0)
	if err != nil {
		return 0
	}
	return float64(a) / 64 * 1000 / float64(f.UnitsPerEm)
}

// Width measures a string at the given size.
func (f *Face) Width(s string, size float64) float64 {
	var w float64
	for _, r := range s {
		w += f.Advance(f.Glyph(r))
	}
	return w * size / 1000
}

// Covers reports whether every rune has a glyph.
func (f *Face) Covers(s string) bool {
	for _, r := range s {
		if r > 32 && f.Glyph(r) == 0 {
			return false
		}
	}
	return true
}

func table(b []byte, tag string) []byte {
	if len(b) < 12 {
		return nil
	}
	n := int(binary.BigEndian.Uint16(b[4:]))
	for i := 0; i < n && 12+16*i+16 <= len(b); i++ {
		e := b[12+16*i:]
		if string(e[:4]) == tag {
			o, l := binary.BigEndian.Uint32(e[8:]), binary.BigEndian.Uint32(e[12:])
			if uint64(o)+uint64(l) <= uint64(len(b)) {
				return b[o : o+l]
			}
		}
	}
	return nil
}

// Subset returns a font holding only the outlines needed for text. Glyph
// numbering is preserved, so identity-encoded content stays valid.
func (f *Face) Subset(text string) []byte {
	head, loca, glyf := table(f.Data, "head"), table(f.Data, "loca"), table(f.Data, "glyf")
	if len(head) < 54 || loca == nil || glyf == nil {
		return f.Data
	}
	long := binary.BigEndian.Uint16(head[50:]) == 1
	count := len(loca)/2 - 1
	if long {
		count = len(loca)/4 - 1
	}
	at := func(i int) int {
		if long {
			return int(binary.BigEndian.Uint32(loca[4*i:]))
		}
		return int(binary.BigEndian.Uint16(loca[2*i:])) * 2
	}
	keep := map[int]bool{0: true}
	var add func(g int)
	add = func(g int) {
		if g >= count || (keep[g] && g != 0) {
			return
		}
		keep[g] = true
		s, e := at(g), at(g+1)
		if e-s < 12 || e > len(glyf) {
			return
		}
		d := glyf[s:e]
		if int16(binary.BigEndian.Uint16(d)) >= 0 {
			return
		}
		for p := 10; p+4 <= len(d); { // composite: walk its components
			fl := binary.BigEndian.Uint16(d[p:])
			add(int(binary.BigEndian.Uint16(d[p+2:])))
			p += 4
			if fl&1 != 0 {
				p += 4
			} else {
				p += 2
			}
			switch {
			case fl&8 != 0:
				p += 2
			case fl&0x40 != 0:
				p += 4
			case fl&0x80 != 0:
				p += 8
			}
			if fl&0x20 == 0 {
				break
			}
		}
	}
	for _, r := range text {
		add(int(f.Glyph(r)))
	}
	var ng []byte
	nl := make([]byte, 4*(count+1))
	for g := 0; g < count; g++ {
		binary.BigEndian.PutUint32(nl[4*g:], uint32(len(ng)))
		if s, e := at(g), at(g+1); keep[g] && e > s && e <= len(glyf) {
			ng = append(ng, glyf[s:e]...)
			for len(ng)%4 != 0 {
				ng = append(ng, 0)
			}
		}
	}
	binary.BigEndian.PutUint32(nl[4*count:], uint32(len(ng)))
	nh := append([]byte(nil), head...)
	binary.BigEndian.PutUint16(nh[50:], 1)
	binary.BigEndian.PutUint32(nh[8:], 0)
	return build(map[string][]byte{
		"head": nh, "loca": nl, "glyf": ng,
		"hhea": table(f.Data, "hhea"), "hmtx": table(f.Data, "hmtx"), "maxp": table(f.Data, "maxp"),
		"cvt ": table(f.Data, "cvt "), "fpgm": table(f.Data, "fpgm"), "prep": table(f.Data, "prep"),
		"cmap": table(f.Data, "cmap"), "OS/2": table(f.Data, "OS/2"), "name": table(f.Data, "name"),
		"post": {0, 3, 0, 0, 31: 0},
	})
}

func build(t map[string][]byte) []byte {
	var tags []string
	for k, v := range t {
		if v != nil {
			tags = append(tags, k)
		}
	}
	sort.Strings(tags)
	n := len(tags)
	pow, sel := 1, 0
	for pow*2 <= n {
		pow, sel = pow*2, sel+1
	}
	out := make([]byte, 12+16*n)
	binary.BigEndian.PutUint32(out, 0x00010000)
	binary.BigEndian.PutUint16(out[4:], uint16(n))
	binary.BigEndian.PutUint16(out[6:], uint16(pow*16))
	binary.BigEndian.PutUint16(out[8:], uint16(sel))
	binary.BigEndian.PutUint16(out[10:], uint16(n*16-pow*16))
	headAt := 0
	for i, k := range tags {
		d := t[k]
		e := out[12+16*i:]
		copy(e, k)
		if k == "head" {
			headAt = len(out)
		}
		binary.BigEndian.PutUint32(e[4:], sum(d))
		binary.BigEndian.PutUint32(e[8:], uint32(len(out)))
		binary.BigEndian.PutUint32(e[12:], uint32(len(d)))
		out = append(out, d...)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
	}
	binary.BigEndian.PutUint32(out[headAt+8:], 0xB1B0AFBA-sum(out))
	return out
}

func sum(b []byte) (s uint32) {
	for i := 0; i < len(b); i += 4 {
		var w [4]byte
		copy(w[:], b[i:])
		s += binary.BigEndian.Uint32(w[:])
	}
	return
}
