package engine

import (
	"errors"
	"fmt"
	"math"
	"strings"

	pdfium "github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/structs"

	"quire/internal/font"
)

// Object is an editable piece of page content: a line of text or an image.
type Object struct {
	Kind   string     `json:"kind"` // text | image
	Index  []int      `json:"index"`
	Rect   [4]float64 `json:"rect"`
	Text   string     `json:"text,omitempty"`
	Font   string     `json:"font,omitempty"`   // embedded font name
	Family string     `json:"family,omitempty"` // closest editor family
	Bold   bool       `json:"bold,omitempty"`
	Italic bool       `json:"italic,omitempty"`
	Size   float64    `json:"size,omitempty"`
	Color  string     `json:"color,omitempty"`
	Angle  float64    `json:"angle,omitempty"`
	Base   float64    `json:"base,omitempty"` // baseline offset from rect bottom, unrotated text
}

type run struct {
	Object
	m          structs.FPDF_FS_MATRIX
	alongStart float64
	alongEnd   float64
	base       float64
}

// Objects lists what can be edited on a page.
func (e *Engine) Objects(key string, data []byte, page int) (out []Object, err error) {
	out = []Object{}
	err = e.view(key, data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		runs, imgs, err := scan(p, doc, page)
		if err != nil {
			return err
		}
		var cur *run
		flush := func() {
			if cur != nil && strings.TrimSpace(cur.Text) != "" {
				o := cur.Object
				o.Base = round2(cur.m2base() - o.Rect[1])
				out = append(out, o)
			}
			cur = nil
		}
		for i := range runs {
			r := runs[i]
			if cur != nil && joins(cur, &r) {
				if gap := r.alongStart - cur.alongEnd; gap > 0.12*cur.Size && !strings.HasSuffix(cur.Text, " ") && !strings.HasPrefix(r.Text, " ") {
					cur.Text += " "
				}
				cur.Text += r.Text
				cur.Index = append(cur.Index, r.Index...)
				cur.alongEnd = r.alongEnd
				cur.Rect = union(cur.Rect, r.Rect)
				continue
			}
			flush()
			cur = &r
		}
		flush()
		out = append(out, imgs...)
		return nil
	})
	return
}

func (r *run) m2base() float64 { return float64(r.m.F) }

func joins(a, b *run) bool {
	return a.Font == b.Font && a.Color == b.Color && math.Abs(a.Size-b.Size) < 0.3 &&
		math.Abs(a.Angle-b.Angle) < 0.5 && math.Abs(a.base-b.base) < 0.2*a.Size &&
		b.alongStart-a.alongEnd < 0.9*a.Size && b.alongStart-a.alongEnd > -0.4*a.Size
}

func union(a, b [4]float64) [4]float64 {
	return [4]float64{min(a[0], b[0]), min(a[1], b[1]), max(a[2], b[2]), max(a[3], b[3])}
}

func objects(p pdfium.Pdfium, pr requests.Page) (int, error) {
	n, err := p.FPDFPage_CountObjects(&requests.FPDFPage_CountObjects{Page: pr})
	if err != nil {
		return 0, err
	}
	return n.Count, nil
}

func object(p pdfium.Pdfium, pr requests.Page, i int) (references.FPDF_PAGEOBJECT, enums.FPDF_PAGEOBJ, error) {
	o, err := p.FPDFPage_GetObject(&requests.FPDFPage_GetObject{Page: pr, Index: i})
	if err != nil {
		return "", 0, err
	}
	t, err := p.FPDFPageObj_GetType(&requests.FPDFPageObj_GetType{PageObject: o.PageObject})
	if err != nil {
		return "", 0, err
	}
	return o.PageObject, t.Type, nil
}

func bounds(p pdfium.Pdfium, o references.FPDF_PAGEOBJECT) [4]float64 {
	b, err := p.FPDFPageObj_GetBounds(&requests.FPDFPageObj_GetBounds{PageObject: o})
	if err != nil {
		return [4]float64{}
	}
	return [4]float64{round2(float64(b.Left)), round2(float64(b.Bottom)), round2(float64(b.Right)), round2(float64(b.Top))}
}

func scan(p pdfium.Pdfium, doc references.FPDF_DOCUMENT, page int) (runs []run, imgs []Object, err error) {
	pr := pageAt(doc, page)
	n, err := objects(p, pr)
	if err != nil {
		return nil, nil, err
	}
	tp, err := p.FPDFText_LoadPage(&requests.FPDFText_LoadPage{Page: pr})
	if err != nil {
		return nil, nil, err
	}
	defer p.FPDFText_ClosePage(&requests.FPDFText_ClosePage{TextPage: tp.TextPage})
	for i := 0; i < n; i++ {
		o, typ, err := object(p, pr, i)
		if err != nil {
			continue
		}
		switch typ {
		case enums.FPDF_PAGEOBJ_IMAGE:
			imgs = append(imgs, Object{Kind: "image", Index: []int{i}, Rect: bounds(p, o)})
		case enums.FPDF_PAGEOBJ_TEXT:
			t, err := p.FPDFTextObj_GetText(&requests.FPDFTextObj_GetText{PageObject: o, TextPage: tp.TextPage})
			if err != nil || t.Text == "" {
				continue
			}
			if rm, err := p.FPDFTextObj_GetTextRenderMode(&requests.FPDFTextObj_GetTextRenderMode{PageObject: o}); err == nil && rm.TextRenderMode == 3 {
				continue // invisible OCR layer
			}
			r := run{Object: Object{Kind: "text", Index: []int{i}, Rect: bounds(p, o), Text: strings.ReplaceAll(t.Text, "\u0002", "-")}}
			if m, err := p.FPDFPageObj_GetMatrix(&requests.FPDFPageObj_GetMatrix{PageObject: o}); err == nil {
				r.m = m.Matrix
			}
			sz, _ := p.FPDFTextObj_GetFontSize(&requests.FPDFTextObj_GetFontSize{PageObject: o})
			if sz != nil {
				r.Size = round2(float64(sz.FontSize) * math.Hypot(float64(r.m.C), float64(r.m.D)))
			}
			r.Font, r.Family, r.Bold, r.Italic = describeFont(p, o)
			r.Color = fill(p, o)
			a := math.Atan2(float64(r.m.B), float64(r.m.A))
			r.Angle = round2(a * 180 / math.Pi)
			cos, sin := math.Cos(a), math.Sin(a)
			x, y := float64(r.m.E), float64(r.m.F)
			r.base = -x*sin + y*cos
			r.alongStart = x*cos + y*sin
			r.alongEnd = r.alongStart
			for _, c := range [][2]float64{{r.Rect[0], r.Rect[1]}, {r.Rect[2], r.Rect[1]}, {r.Rect[0], r.Rect[3]}, {r.Rect[2], r.Rect[3]}} {
				r.alongEnd = max(r.alongEnd, c[0]*cos+c[1]*sin)
			}
			runs = append(runs, r)
		}
	}
	return
}

func fill(p pdfium.Pdfium, o references.FPDF_PAGEOBJECT) string {
	c, err := p.FPDFPageObj_GetFillColor(&requests.FPDFPageObj_GetFillColor{PageObject: o})
	if err != nil {
		return "#000000"
	}
	return fmt.Sprintf("#%02x%02x%02x", c.FillColor.R&255, c.FillColor.G&255, c.FillColor.B&255)
}

func describeFont(p pdfium.Pdfium, o references.FPDF_PAGEOBJECT) (name, family string, bold, italic bool) {
	family = font.Sans
	f, err := p.FPDFTextObj_GetFont(&requests.FPDFTextObj_GetFont{PageObject: o})
	if err != nil {
		return
	}
	if n, err := p.FPDFFont_GetBaseFontName(&requests.FPDFFont_GetBaseFontName{Font: f.Font}); err == nil {
		name = n.BaseFontName
	}
	l := strings.ToLower(name)
	has := func(ss ...string) bool {
		for _, s := range ss {
			if strings.Contains(l, s) {
				return true
			}
		}
		return false
	}
	bold = has("bold", "black", "heavy", "semibd", "cmbx")
	italic = has("italic", "oblique", "cmti")
	fl, err := p.FPDFFont_GetFlags(&requests.FPDFFont_GetFlags{Font: f.Font})
	if err == nil && fl.Italic {
		italic = true
	}
	switch {
	case has("courier", "mono", "consol", "cmtt") || (err == nil && fl.FixedPitch):
		family = font.Mono
	case has("sans", "arial", "helvet", "calibri", "carlito", "verdana"):
	case has("times", "serif", "georgia", "garamond", "roman", "cambria", "palatino", "cmr", "cmbx", "cmti", "minion", "book") || (err == nil && fl.Serif):
		family = font.Serif
	}
	return
}

// TextStyle overrides parts of a line's look. Empty fields keep the original.
type TextStyle struct {
	Family string  `json:"family"`
	Bold   *bool   `json:"bold"`
	Italic *bool   `json:"italic"`
	Size   float64 `json:"size"`
	Color  string  `json:"color"`
}

// SetText rewrites one line of page text.
func (e *Engine) SetText(data []byte, page int, index []int, text string, st TextStyle) ([]byte, error) {
	if len(index) == 0 {
		return nil, errors.New("nothing selected")
	}
	text = strings.Join(strings.Fields(strings.ReplaceAll(text, "\u00a0", " ")), " ")
	if text == "" {
		return e.RemoveObjects(data, page, index)
	}
	build := func(keepFont bool) ([]byte, error) {
		return e.edit(data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
			return setText(p, doc, page, index, text, st, keepFont)
		})
	}
	if st.Family == "" && st.Bold == nil && st.Italic == nil {
		// Prefer the document's own font, but only if the result reads back
		// intact: subset fonts often lack letters the original did not use.
		if out, err := build(true); err == nil && e.reads(out, page, index[0], text) {
			return out, nil
		}
	}
	return build(false)
}

func (e *Engine) reads(data []byte, page, index int, want string) (ok bool) {
	_ = e.with(data, "", func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		pr := pageAt(doc, page)
		tp, err := p.FPDFText_LoadPage(&requests.FPDFText_LoadPage{Page: pr})
		if err != nil {
			return err
		}
		o, typ, err := object(p, pr, index)
		if err != nil || typ != enums.FPDF_PAGEOBJ_TEXT {
			return err
		}
		t, err := p.FPDFTextObj_GetText(&requests.FPDFTextObj_GetText{PageObject: o, TextPage: tp.TextPage})
		if err == nil {
			squash := func(s string) string { return strings.Join(strings.Fields(s), "") }
			ok = squash(t.Text) == squash(want)
		}
		return err
	})
	return
}

var errGlyphs = errors.New("font lacks glyphs")

func setText(p pdfium.Pdfium, doc references.FPDF_DOCUMENT, page int, index []int, text string, st TextStyle, keepFont bool) error {
	pr := pageAt(doc, page)
	o, typ, err := object(p, pr, index[0])
	if err != nil {
		return err
	}
	if typ != enums.FPDF_PAGEOBJ_TEXT {
		return errors.New("that object is not text")
	}
	name, family, bold, italic := describeFont(p, o)
	mr, err := p.FPDFPageObj_GetMatrix(&requests.FPDFPageObj_GetMatrix{PageObject: o})
	if err != nil {
		return err
	}
	sr, err := p.FPDFTextObj_GetFontSize(&requests.FPDFTextObj_GetFontSize{PageObject: o})
	if err != nil {
		return err
	}
	m, size := mr.Matrix, float64(sr.FontSize)
	if eff := size * math.Hypot(float64(m.C), float64(m.D)); st.Size > 0 && eff > 0 {
		size *= st.Size / eff
	}
	col, err := p.FPDFPageObj_GetFillColor(&requests.FPDFPageObj_GetFillColor{PageObject: o})
	if err != nil {
		return err
	}
	c := col.FillColor
	if st.Color != "" {
		r, g, b := RGB(st.Color)
		c.R, c.G, c.B = uint(r), uint(g), uint(b)
	}
	// Work out which letters this exact font is known to draw.
	if keepFont {
		runs, _, err := scan(p, doc, page)
		if err != nil {
			return err
		}
		have := map[rune]bool{}
		for _, r := range runs {
			if r.Font == name {
				for _, ch := range r.Text {
					have[ch] = true
				}
			}
		}
		for _, ch := range text {
			if !have[ch] {
				return errGlyphs
			}
		}
	}
	var fr references.FPDF_FONT
	if keepFont {
		f, err := p.FPDFTextObj_GetFont(&requests.FPDFTextObj_GetFont{PageObject: o})
		if err != nil {
			return err
		}
		fr = f.Font
	} else {
		if st.Family != "" {
			family = st.Family
		}
		if st.Bold != nil {
			bold = *st.Bold
		}
		if st.Italic != nil {
			italic = *st.Italic
		}
		face := font.Get(family, bold, italic)
		if !face.Covers(text) {
			return errors.New("the built-in fonts have no glyphs for some of these characters; use a text box instead")
		}
		if fr, err = loadFont(p, doc, face, text); err != nil {
			return err
		}
	}
	n, err := newText(p, doc, fr, size, text, m, c)
	if err != nil {
		return err
	}
	if err := remove(p, pr, index); err != nil {
		return err
	}
	if _, err := p.FPDFPage_InsertObjectAtIndex(&requests.FPDFPage_InsertObjectAtIndex{Page: pr, PageObject: n, Index: index[0]}); err != nil {
		return err
	}
	return commit(p, pr)
}

func loadFont(p pdfium.Pdfium, doc references.FPDF_DOCUMENT, face *font.Face, text string) (references.FPDF_FONT, error) {
	f, err := p.FPDFText_LoadFont(&requests.FPDFText_LoadFont{Document: doc, Data: face.Subset(text), FontType: enums.FPDF_FONT_TRUETYPE, CID: true})
	if err != nil {
		return "", fmt.Errorf("embed font: %w", err)
	}
	return f.Font, nil
}

func newText(p pdfium.Pdfium, doc references.FPDF_DOCUMENT, f references.FPDF_FONT, size float64, text string, m structs.FPDF_FS_MATRIX, c structs.FPDF_COLOR) (references.FPDF_PAGEOBJECT, error) {
	n, err := p.FPDFPageObj_CreateTextObj(&requests.FPDFPageObj_CreateTextObj{Document: doc, Font: f, FontSize: float32(size)})
	if err != nil {
		return "", err
	}
	if _, err := p.FPDFText_SetText(&requests.FPDFText_SetText{PageObject: n.PageObject, Text: text}); err != nil {
		return "", err
	}
	if _, err := p.FPDFPageObj_SetMatrix(&requests.FPDFPageObj_SetMatrix{PageObject: n.PageObject, Transform: m}); err != nil {
		return "", err
	}
	_, err = p.FPDFPageObj_SetFillColor(&requests.FPDFPageObj_SetFillColor{PageObject: n.PageObject, FillColor: c})
	return n.PageObject, err
}

func remove(p pdfium.Pdfium, pr requests.Page, index []int) error {
	var os []references.FPDF_PAGEOBJECT
	for _, i := range index {
		o, _, err := object(p, pr, i)
		if err != nil {
			return err
		}
		os = append(os, o)
	}
	for _, o := range os {
		if _, err := p.FPDFPage_RemoveObject(&requests.FPDFPage_RemoveObject{Page: pr, PageObject: o}); err != nil {
			return err
		}
	}
	return nil
}

// RemoveObjects deletes page content.
func (e *Engine) RemoveObjects(data []byte, page int, index []int) ([]byte, error) {
	return e.edit(data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		pr := pageAt(doc, page)
		if err := remove(p, pr, index); err != nil {
			return err
		}
		return commit(p, pr)
	})
}

// PlaceObjects moves and scales page content from one rectangle to another.
func (e *Engine) PlaceObjects(data []byte, page int, index []int, from, to [4]float64) ([]byte, error) {
	w, h := from[2]-from[0], from[3]-from[1]
	if w <= 0 || h <= 0 {
		return nil, errors.New("object has no size")
	}
	sx, sy := (to[2]-to[0])/w, (to[3]-to[1])/h
	if sx <= 0 || sy <= 0 {
		return nil, errors.New("target has no size")
	}
	m := structs.FPDF_FS_MATRIX{A: float32(sx), D: float32(sy), E: float32(to[0] - from[0]*sx), F: float32(to[1] - from[1]*sy)}
	return e.edit(data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		pr := pageAt(doc, page)
		for _, i := range index {
			o, _, err := object(p, pr, i)
			if err != nil {
				return err
			}
			if _, err := p.FPDFPageObj_TransformF(&requests.FPDFPageObj_TransformF{PageObject: o, Transform: m}); err != nil {
				return err
			}
		}
		return commit(p, pr)
	})
}

// ReplaceImage swaps the pixels of an image object.
func (e *Engine) ReplaceImage(data []byte, page, index int, img []byte) ([]byte, error) {
	j, _, err := JPEG(img, 0)
	if err != nil {
		return nil, err
	}
	return e.edit(data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		pr := pageAt(doc, page)
		o, typ, err := object(p, pr, index)
		if err != nil {
			return err
		}
		if typ != enums.FPDF_PAGEOBJ_IMAGE {
			return errors.New("that object is not an image")
		}
		b := bounds(p, o)
		if err := remove(p, pr, []int{index}); err != nil {
			return err
		}
		if err := placeJPEG(p, doc, pr, j, structs.FPDF_FS_MATRIX{A: float32(b[2] - b[0]), D: float32(b[3] - b[1]), E: float32(b[0]), F: float32(b[1])}); err != nil {
			return err
		}
		return commit(p, pr)
	})
}

// RGB parses #rrggbb.
func RGB(s string) (r, g, b int) {
	fmt.Sscanf(s, "#%02x%02x%02x", &r, &g, &b)
	return
}
