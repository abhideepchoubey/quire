package engine

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"unicode"

	pdfium "github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/structs"

	"quire/internal/font"
)

// Redaction is an area whose content must be destroyed, not just covered.
type Redaction struct {
	Rect  [4]float64
	Color string
	Label string
}

type rchar struct {
	r     rune
	obj   int
	hit   bool
	x, y  float64
	space bool
}

type robj struct {
	typ  enums.FPDF_PAGEOBJ
	hit  bool
	full bool
}

// Redact permanently removes content under the given areas of a page. Text is
// cut out character by character. When a page is too intricate to do that with
// certainty, the page is replaced by an image of itself and raster is true.
func (e *Engine) Redact(data []byte, page int, areas []Redaction) (out []byte, raster bool, err error) {
	chars, objs, must, err := e.analyse(data, page, areas)
	if err != nil {
		return nil, false, err
	}
	if !must {
		out, err = e.edit(data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
			return cut(p, doc, page, chars, objs, areas)
		})
		if err == nil && e.redactionHolds(out, page, areas, chars) {
			return out, false, nil
		}
	}
	out, err = e.edit(data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		return rasterise(p, doc, page, areas)
	})
	return out, true, err
}

func overlaps(b, r [4]float64) bool {
	w, h := b[2]-b[0], b[3]-b[1]
	ow := min(b[2], r[2]) - max(b[0], r[0])
	oh := min(b[3], r[3]) - max(b[1], r[1])
	return ow > 0.1*w && oh > 0.1*h && ow > 0 && oh > 0
}

func inside(b, r [4]float64) bool {
	return b[0] >= r[0]-0.5 && b[1] >= r[1]-0.5 && b[2] <= r[2]+0.5 && b[3] <= r[3]+0.5
}

func touches(b, r [4]float64) bool {
	return b[0] <= r[2] && b[2] >= r[0] && b[1] <= r[3] && b[3] >= r[1]
}

func (e *Engine) analyse(data []byte, page int, areas []Redaction) (chars []rchar, objs []robj, raster bool, err error) {
	err = e.with(data, "", func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		pr := pageAt(doc, page)
		n, err := objects(p, pr)
		if err != nil {
			return err
		}
		for i := 0; i < n; i++ {
			o, typ, err := object(p, pr, i)
			if err != nil {
				return err
			}
			b := bounds(p, o)
			ob := robj{typ: typ}
			for _, a := range areas {
				if touches(b, a.Rect) {
					ob.hit = true
				}
				if inside(b, a.Rect) {
					ob.full = true
				}
			}
			switch typ {
			case enums.FPDF_PAGEOBJ_TEXT:
				// Tag each text object with its index, encoded as a colour,
				// so characters can be traced back to their object. This copy
				// of the document is thrown away.
				k := uint(i + 1)
				if _, err := p.FPDFPageObj_SetFillColor(&requests.FPDFPageObj_SetFillColor{PageObject: o,
					FillColor: structs.FPDF_COLOR{R: k >> 16 & 255, G: k >> 8 & 255, B: k & 255, A: 255}}); err != nil {
					return err
				}
			case enums.FPDF_PAGEOBJ_IMAGE:
				if ob.hit && !ob.full {
					raster = true
				}
			case enums.FPDF_PAGEOBJ_PATH:
				// Rules and boxes carry no hidden information; outlined
				// lettering might.
				if s, err := p.FPDFPath_CountSegments(&requests.FPDFPath_CountSegments{PageObject: o}); ob.hit && !ob.full && (err != nil || s.Count > 6) {
					raster = true
				}
			default:
				if ob.hit && !ob.full {
					raster = true
				}
			}
			objs = append(objs, ob)
		}
		tp, err := p.FPDFText_LoadPage(&requests.FPDFText_LoadPage{Page: pr})
		if err != nil {
			return err
		}
		defer p.FPDFText_ClosePage(&requests.FPDFText_ClosePage{TextPage: tp.TextPage})
		c, err := p.FPDFText_CountChars(&requests.FPDFText_CountChars{TextPage: tp.TextPage})
		if err != nil {
			return err
		}
		for i := 0; i < c.Count; i++ {
			if g, err := p.FPDFText_IsGenerated(&requests.FPDFText_IsGenerated{TextPage: tp.TextPage, Index: i}); err != nil || g.IsGenerated {
				continue
			}
			u, err := p.FPDFText_GetUnicode(&requests.FPDFText_GetUnicode{TextPage: tp.TextPage, Index: i})
			if err != nil {
				return err
			}
			ch := rchar{r: rune(u.Unicode), obj: -1}
			ch.space = unicode.IsSpace(ch.r)
			if f, err := p.FPDFText_GetFillColor(&requests.FPDFText_GetFillColor{TextPage: tp.TextPage, Index: i}); err == nil {
				if k := int(f.R)<<16 | int(f.G)<<8 | int(f.B); k >= 1 && k <= n && objs[k-1].typ == enums.FPDF_PAGEOBJ_TEXT {
					ch.obj = k - 1
				}
			}
			if o, err := p.FPDFText_GetCharOrigin(&requests.FPDFText_GetCharOrigin{TextPage: tp.TextPage, Index: i}); err == nil {
				ch.x, ch.y = o.X, o.Y
			}
			b, err := p.FPDFText_GetCharBox(&requests.FPDFText_GetCharBox{TextPage: tp.TextPage, Index: i})
			if err != nil {
				return err
			}
			for _, a := range areas {
				if overlaps([4]float64{b.Left, b.Bottom, b.Right, b.Top}, a.Rect) {
					ch.hit = true
				}
			}
			if ch.hit && !ch.space && (ch.obj < 0 || ch.r == 0 || ch.r == 0xFFFD) {
				raster = true // nested or unmappable text
			}
			chars = append(chars, ch)
		}
		return nil
	})
	return
}

func cut(p pdfium.Pdfium, doc references.FPDF_DOCUMENT, page int, chars []rchar, objs []robj, areas []Redaction) error {
	pr := pageAt(doc, page)
	byObj := map[int][]rchar{}
	dirty := map[int]bool{}
	for _, c := range chars {
		byObj[c.obj] = append(byObj[c.obj], c)
		if c.hit && c.obj >= 0 {
			dirty[c.obj] = true
		}
	}
	for i := len(objs) - 1; i >= 0; i-- { // backwards keeps indices valid
		if objs[i].full && objs[i].typ != enums.FPDF_PAGEOBJ_TEXT {
			if err := remove(p, pr, []int{i}); err != nil {
				return err
			}
			continue
		}
		if !dirty[i] {
			continue
		}
		o, _, err := object(p, pr, i)
		if err != nil {
			return err
		}
		m, err := p.FPDFPageObj_GetMatrix(&requests.FPDFPageObj_GetMatrix{PageObject: o})
		if err != nil {
			return err
		}
		sz, err := p.FPDFTextObj_GetFontSize(&requests.FPDFTextObj_GetFontSize{PageObject: o})
		if err != nil {
			return err
		}
		f, err := p.FPDFTextObj_GetFont(&requests.FPDFTextObj_GetFont{PageObject: o})
		if err != nil {
			return err
		}
		col, err := p.FPDFPageObj_GetFillColor(&requests.FPDFPageObj_GetFillColor{PageObject: o})
		if err != nil {
			return err
		}
		rm, err := p.FPDFTextObj_GetTextRenderMode(&requests.FPDFTextObj_GetTextRenderMode{PageObject: o})
		if err != nil {
			return err
		}
		// Surviving text is re-set word by word at its original origin.
		at := i
		var word strings.Builder
		var ox, oy float64
		flush := func() error {
			if word.Len() == 0 {
				return nil
			}
			t := m.Matrix
			t.E, t.F = float32(ox), float32(oy)
			n, err := newText(p, doc, f.Font, float64(sz.FontSize), word.String(), t, col.FillColor)
			if err != nil {
				return err
			}
			word.Reset()
			if rm.TextRenderMode != enums.FPDF_TEXTRENDERMODE_FILL {
				if _, err := p.FPDFTextObj_SetTextRenderMode(&requests.FPDFTextObj_SetTextRenderMode{PageObject: n, TextRenderMode: rm.TextRenderMode}); err != nil {
					return err
				}
			}
			at++
			_, err = p.FPDFPage_InsertObjectAtIndex(&requests.FPDFPage_InsertObjectAtIndex{Page: pr, PageObject: n, Index: at})
			return err
		}
		for _, c := range byObj[i] {
			if c.hit || c.space {
				if err := flush(); err != nil {
					return err
				}
				continue
			}
			if word.Len() == 0 {
				ox, oy = c.x, c.y
			}
			word.WriteRune(c.r)
		}
		if err := flush(); err != nil {
			return err
		}
		if err := remove(p, pr, []int{i}); err != nil {
			return err
		}
	}
	info, err := pageInfo(p, doc, page)
	if err != nil {
		return err
	}
	for _, a := range areas {
		if err := cover(p, doc, pr, info, a); err != nil {
			return err
		}
	}
	return commit(p, pr)
}

func cover(p pdfium.Pdfium, doc references.FPDF_DOCUMENT, pr requests.Page, info Page, a Redaction) error {
	r := a.Rect
	o, err := p.FPDFPageObj_CreateNewRect(&requests.FPDFPageObj_CreateNewRect{X: float32(r[0]), Y: float32(r[1]), W: float32(r[2] - r[0]), H: float32(r[3] - r[1])})
	if err != nil {
		return err
	}
	cr, cg, cb := RGB(a.Color)
	if _, err := p.FPDFPageObj_SetFillColor(&requests.FPDFPageObj_SetFillColor{PageObject: o.PageObject, FillColor: structs.FPDF_COLOR{R: uint(cr), G: uint(cg), B: uint(cb), A: 255}}); err != nil {
		return err
	}
	if _, err := p.FPDFPath_SetDrawMode(&requests.FPDFPath_SetDrawMode{PageObject: o.PageObject, FillMode: enums.FPDF_FILLMODE_WINDING}); err != nil {
		return err
	}
	if _, err := p.FPDFPage_InsertObject(&requests.FPDFPage_InsertObject{Page: pr, PageObject: o.PageObject}); err != nil {
		return err
	}
	face := font.Get(font.Sans, true, false)
	if a.Label == "" || !face.Covers(a.Label) {
		return nil
	}
	w, h := r[2]-r[0], r[3]-r[1]
	if info.Rotate%180 != 0 {
		w, h = h, w
	}
	size := min(h*0.6, w*0.9/max(face.Width(a.Label, 1), 0.1))
	if size < 3 {
		return nil
	}
	f, err := loadFont(p, doc, face, a.Label)
	if err != nil {
		return err
	}
	// Centre upright text on the box.
	d := fromDisplay(Page{Rotate: info.Rotate})
	m := mul([6]float64{1, 0, 0, 1, -face.Width(a.Label, size) / 2, -size * 0.35}, d)
	m[4] += (r[0] + r[2]) / 2
	m[5] += (r[1] + r[3]) / 2
	ink := uint(255)
	if cr+cg+cb > 380 {
		ink = 0
	}
	t, err := newText(p, doc, f, size, a.Label, mat(m), structs.FPDF_COLOR{R: ink, G: ink, B: ink, A: 255})
	if err != nil {
		return err
	}
	_, err = p.FPDFPage_InsertObject(&requests.FPDFPage_InsertObject{Page: pr, PageObject: t})
	return err
}

// redactionHolds re-reads the result: nothing may remain under the areas and
// everything outside them must have survived.
func (e *Engine) redactionHolds(out []byte, page int, areas []Redaction, before []rchar) bool {
	labels := 0
	for _, a := range areas {
		labels += len(a.Label)
	}
	after, _, _, err := e.analyse(out, page, areas)
	if err != nil {
		return false
	}
	want, got := map[rune]int{}, map[rune]int{}
	for _, c := range before {
		if !c.hit && !c.space {
			want[c.r]++
		}
	}
	hits := 0
	for _, c := range after {
		if c.space {
			continue
		}
		if c.hit {
			hits++
		} else {
			got[c.r]++
		}
	}
	if hits > labels {
		return false
	}
	for r, n := range want {
		if got[r] < n {
			return false
		}
	}
	return true
}

func rasterise(p pdfium.Pdfium, doc references.FPDF_DOCUMENT, page int, areas []Redaction) error {
	pr := pageAt(doc, page)
	info, err := pageInfo(p, doc, page)
	if err != nil {
		return err
	}
	turn := func(r int) error {
		_, err := p.FPDFPage_SetRotation(&requests.FPDFPage_SetRotation{Page: pr, Rotate: enums.FPDF_PAGE_ROTATION(r)})
		return err
	}
	if err := turn(0); err != nil {
		return err
	}
	w, h := info.Box[2]-info.Box[0], info.Box[3]-info.Box[1]
	k := min(220.0/72, 5000/max(w, h))
	img, err := p.RenderPageInPixels(&requests.RenderPageInPixels{Page: pr, Width: int(math.Round(w * k))})
	if err != nil {
		return err
	}
	src := img.Result.RenderedImage
	dst := image.NewRGBA(image.Rectangle{Max: src.Bounds().Size()})
	draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Src)
	img.CleanupFunc()
	for _, a := range areas {
		r, g, b := RGB(a.Color)
		q := image.Rect(int((a.Rect[0]-info.Box[0])*k)-1, int((info.Box[3]-a.Rect[3])*k)-1, int((a.Rect[2]-info.Box[0])*k)+2, int((info.Box[3]-a.Rect[1])*k)+2)
		draw.Draw(dst, q, image.NewUniform(color.RGBA{uint8(r), uint8(g), uint8(b), 255}), image.Point{}, draw.Src)
	}
	j, err := encodeJPEG(dst, 88)
	if err != nil {
		return err
	}
	n, err := objects(p, pr)
	if err != nil {
		return err
	}
	for i := n - 1; i >= 0; i-- {
		if err := remove(p, pr, []int{i}); err != nil {
			return errors.Join(errors.New("could not clear page"), err)
		}
	}
	if err := placeJPEG(p, doc, pr, j, structs.FPDF_FS_MATRIX{A: float32(w), D: float32(h), E: float32(info.Box[0]), F: float32(info.Box[1])}); err != nil {
		return err
	}
	if err := turn(info.Rotate / 90); err != nil {
		return err
	}
	for _, a := range areas {
		if a.Label != "" {
			if err := cover(p, doc, pr, info, a); err != nil {
				return err
			}
		}
	}
	return commit(p, pr)
}
