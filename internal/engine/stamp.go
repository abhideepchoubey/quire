package engine

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	pdfium "github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/structs"

	"quire/internal/font"
)

// TextStamp is repeated text: watermarks, headers, footers, page numbers.
type TextStamp struct {
	Text    string  `json:"text"` // {page} {pages} {bates} are replaced
	Family  string  `json:"family"`
	Bold    bool    `json:"bold"`
	Size    float64 `json:"size"` // 0 = fit the page diagonal
	Color   string  `json:"color"`
	Opacity float64 `json:"opacity"`
	Angle   float64 `json:"angle"` // counter-clockwise degrees
	Pos     string  `json:"pos"`   // two letters: t|m|b then l|c|r
	Margin  float64 `json:"margin"`
	Behind  bool    `json:"behind"`
	Start   int     `json:"start"`  // first page/Bates number
	Digits  int     `json:"digits"` // zeros fill {bates} up to this length
}

// Stamp draws text on pages.
func (e *Engine) Stamp(data []byte, pages []int, s TextStamp) ([]byte, error) {
	face := font.Get(s.Family, s.Bold, false)
	if strings.TrimSpace(s.Text) == "" {
		return nil, errors.New("enter some text first")
	}
	if !face.Covers(s.Text) {
		return nil, errors.New("the built-in fonts have no glyphs for some of these characters")
	}
	if s.Start == 0 {
		s.Start = 1
	}
	if len(s.Pos) != 2 {
		s.Pos = "mc"
	}
	return e.edit(data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		f, err := loadFont(p, doc, face, s.Text+"0123456789")
		if err != nil {
			return err
		}
		for k, i := range pages {
			info, err := pageInfo(p, doc, i)
			if err != nil {
				return err
			}
			num := s.Start + k
			text := strings.NewReplacer("{page}", strconv.Itoa(num), "{bates}", fmt.Sprintf("%0*d", s.Digits, num), "{pages}", strconv.Itoa(s.Start+len(pages)-1)).Replace(s.Text)
			size := s.Size
			if size <= 0 {
				size = 0.7 * math.Hypot(info.W, info.H) / max(face.Width(text, 1), 1)
				size = min(size, info.H/4)
			}
			w := face.Width(text, size)
			// Lay out in display space (y up), then rotate into user space.
			x, y := s.Margin, s.Margin
			switch s.Pos[1] {
			case 'c':
				x = info.W / 2
			case 'r':
				x = info.W - s.Margin
			}
			switch s.Pos[0] {
			case 'm':
				y = info.H / 2
			case 't':
				y = info.H - s.Margin - size*0.7
			}
			ax := map[byte]float64{'l': 0, 'c': w / 2, 'r': w}[s.Pos[1]]
			ay := 0.0
			if s.Pos[0] == 'm' {
				ay = size * 0.35
			}
			t := s.Angle * math.Pi / 180
			c, n := math.Cos(t), math.Sin(t)
			m := mul([6]float64{c, n, -n, c, x - (ax*c - ay*n), y - (ax*n + ay*c)}, fromDisplay(info))
			r, g, b := RGB(s.Color)
			a := s.Opacity
			if a <= 0 || a > 1 {
				a = 1
			}
			pr := pageAt(doc, i)
			o, err := newText(p, doc, f, size, text, mat(m), structs.FPDF_COLOR{R: uint(r), G: uint(g), B: uint(b), A: uint(a * 255)})
			if err != nil {
				return err
			}
			if s.Behind {
				_, err = p.FPDFPage_InsertObjectAtIndex(&requests.FPDFPage_InsertObjectAtIndex{Page: pr, PageObject: o, Index: 0})
			} else {
				_, err = p.FPDFPage_InsertObject(&requests.FPDFPage_InsertObject{Page: pr, PageObject: o})
			}
			if err != nil {
				return err
			}
			if err := commit(p, pr); err != nil {
				return err
			}
		}
		return nil
	})
}

func mat(m [6]float64) structs.FPDF_FS_MATRIX {
	return structs.FPDF_FS_MATRIX{A: float32(m[0]), B: float32(m[1]), C: float32(m[2]), D: float32(m[3]), E: float32(m[4]), F: float32(m[5])}
}

// mul applies a first, then b.
func mul(a, b [6]float64) [6]float64 {
	return [6]float64{
		a[0]*b[0] + a[1]*b[2], a[0]*b[1] + a[1]*b[3],
		a[2]*b[0] + a[3]*b[2], a[2]*b[1] + a[3]*b[3],
		a[4]*b[0] + a[5]*b[2] + b[4], a[4]*b[1] + a[5]*b[3] + b[5],
	}
}

// fromDisplay maps the displayed page (origin bottom-left, y up, after
// rotation) to user space.
func fromDisplay(p Page) [6]float64 {
	switch p.Rotate {
	case 90:
		return [6]float64{0, 1, -1, 0, p.Box[2], p.Box[1]}
	case 180:
		return [6]float64{-1, 0, 0, -1, p.Box[2], p.Box[3]}
	case 270:
		return [6]float64{0, -1, 1, 0, p.Box[0], p.Box[3]}
	}
	return [6]float64{1, 0, 0, 1, p.Box[0], p.Box[1]}
}

// Word is recognised text positioned in displayed-page points, y down.
type Word struct {
	Text       string
	X, Y, W, H float64
}

// AddTextLayer lays invisible, selectable words over a scanned page.
func (e *Engine) AddTextLayer(data []byte, layers map[int][]Word) ([]byte, error) {
	var all strings.Builder
	for _, ws := range layers {
		for _, w := range ws {
			all.WriteString(w.Text)
		}
	}
	face := font.Get(font.Sans, false, false)
	return e.edit(data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		f, err := loadFont(p, doc, face, all.String()+" ")
		if err != nil {
			return err
		}
		for i, ws := range layers {
			info, err := pageInfo(p, doc, i)
			if err != nil {
				return err
			}
			pr := pageAt(doc, i)
			for _, w := range ws {
				t := strings.Map(func(r rune) rune {
					if face.Glyph(r) == 0 {
						return -1
					}
					return r
				}, w.Text)
				if t == "" || w.W <= 0 || w.H <= 0 {
					continue
				}
				size := w.H
				k := w.W / max(face.Width(t, size), 0.01)
				m := mul([6]float64{k, 0, 0, 1, w.X, info.H - w.Y - w.H*0.85}, fromDisplay(info))
				o, err := newText(p, doc, f, size, t+" ", mat(m), structs.FPDF_COLOR{A: 255})
				if err != nil {
					return err
				}
				if _, err := p.FPDFTextObj_SetTextRenderMode(&requests.FPDFTextObj_SetTextRenderMode{PageObject: o, TextRenderMode: enums.FPDF_TEXTRENDERMODE_INVISIBLE}); err != nil {
					return err
				}
				if _, err := p.FPDFPage_InsertObject(&requests.FPDFPage_InsertObject{Page: pr, PageObject: o}); err != nil {
					return err
				}
			}
			if err := commit(p, pr); err != nil {
				return err
			}
		}
		return nil
	})
}
