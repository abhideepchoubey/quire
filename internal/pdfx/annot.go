package pdfx

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // decoder
	"image/png"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"quire/internal/font"
)

// Annot is an editable markup. Coordinates are PDF user space.
type Annot struct {
	ID       string  `json:"id"`
	Page     int     `json:"page"`
	Type     string  `json:"type"`
	Color    string  `json:"color,omitempty"`
	Fill     string  `json:"fill,omitempty"`
	Opacity  float64 `json:"opacity,omitempty"`
	Width    float64 `json:"width,omitempty"`
	Note     string  `json:"note,omitempty"`
	Author   string  `json:"author,omitempty"`
	Modified string  `json:"modified,omitempty"`

	Quads   [][]float64 `json:"quads,omitempty"`   // TL TR BL BR
	Strokes [][]float64 `json:"strokes,omitempty"` // x y pairs
	Outline [][]float64 `json:"outline,omitempty"` // filled polygons, for pencil
	Rect    []float64   `json:"rect,omitempty"`
	Rot     int         `json:"rot,omitempty"` // page rotation at which content is upright
	Points  []float64   `json:"points,omitempty"`
	Arrow   bool        `json:"arrow,omitempty"`
	Dash    bool        `json:"dash,omitempty"`

	Text   string   `json:"text,omitempty"`
	Lines  []string `json:"lines,omitempty"` // text as wrapped by the editor
	Family string   `json:"family,omitempty"`
	Size   float64  `json:"size,omitempty"`
	Bold   bool     `json:"bold,omitempty"`
	Italic bool     `json:"italic,omitempty"`
	Align  string   `json:"align,omitempty"`

	Asset  string `json:"asset,omitempty"`
	Kind   string `json:"kind,omitempty"` // stamp or mark variant
	URI    string `json:"uri,omitempty"`
	Target *int   `json:"target,omitempty"`
}

// Text layout shared with the web editor (web/js/annots.js).
const (
	TextPad   = 4.0
	LineStep  = 1.2
	FirstLine = 0.93
)

var subtypes = map[string]string{
	"highlight": "Highlight", "underline": "Underline", "strike": "StrikeOut", "squiggly": "Squiggly",
	"pen": "Ink", "pencil": "Ink", "marker": "Ink", "rect": "Square", "ellipse": "Circle", "line": "Line",
	"text": "FreeText", "note": "Text", "stamp": "Stamp", "image": "Stamp", "mark": "Stamp", "link": "Link", "redact": "Redact",
}

// Valid checks an annotation received from outside.
func (a *Annot) Valid(pages int) error {
	if subtypes[a.Type] == "" {
		return fmt.Errorf("unknown annotation type %q", a.Type)
	}
	if a.ID == "" || a.Page < 0 || a.Page >= pages {
		return fmt.Errorf("annotation is not on a page")
	}
	ok := true
	check := func(v []float64, even bool) {
		if even && len(v)%2 != 0 {
			ok = false
		}
		for _, x := range v {
			if math.IsNaN(x) || math.IsInf(x, 0) || math.Abs(x) > 1e6 {
				ok = false
			}
		}
	}
	for _, q := range a.Quads {
		check(q, true)
		ok = ok && len(q) == 8
	}
	for _, s := range append(append([][]float64{}, a.Strokes...), a.Outline...) {
		check(s, true)
	}
	check(a.Rect, false)
	check(a.Points, true)
	switch a.Type {
	case "highlight", "underline", "strike", "squiggly":
		ok = ok && len(a.Quads) > 0
	case "pen", "pencil", "marker":
		ok = ok && len(a.Strokes) > 0
	case "line":
		ok = ok && len(a.Points) == 4
	default:
		ok = ok && len(a.Rect) == 4 && a.Rect[2] > a.Rect[0] && a.Rect[3] > a.Rect[1]
	}
	if !ok {
		return fmt.Errorf("annotation %s has bad geometry", a.Type)
	}
	return nil
}

type gfx struct {
	bytes.Buffer
	fonts map[string]types.Object
	xobj  map[string]types.Object
	gs    types.Dict
}

func (g *gfx) f(format string, a ...any) { fmt.Fprintf(g, format+"\n", a...) }

func (g *gfx) colour(c, op string) {
	r, gr, b := rgb(c)
	g.f("%.3f %.3f %.3f %s", r, gr, b, op)
}

func rgb(s string) (float64, float64, float64) {
	var r, g, b int
	fmt.Sscanf(s, "#%02x%02x%02x", &r, &g, &b)
	return float64(r) / 255, float64(g) / 255, float64(b) / 255
}

type writer struct {
	ctx    *model.Context
	assets map[string][]byte
	faces  map[*font.Face]*faceUse
	images map[string]types.Object
}

type faceUse struct {
	ref  types.IndirectRef
	dict types.Dict
	used map[rune]bool
}

// SetAnnots appends annotations to the document as standard PDF markup.
func SetAnnots(data []byte, annots []Annot, assets map[string][]byte) ([]byte, error) {
	if len(annots) == 0 {
		if out, err := Transform(data, healStates); err == nil {
			return out, nil
		}
		return data, nil
	}
	return Transform(data, func(ctx *model.Context) error {
		w := &writer{ctx: ctx, assets: assets, faces: map[*font.Face]*faceUse{}, images: map[string]types.Object{}}
		for i := range annots {
			if err := w.annot(&annots[i]); err != nil {
				return fmt.Errorf("%s on page %d: %w", annots[i].Type, annots[i].Page+1, err)
			}
		}
		if err := healStates(ctx); err != nil {
			return err
		}
		return w.embedFonts()
	})
}

var stateRef = regexp.MustCompile(`/(FXE\d+) gs`)

// healStates restores graphics states that PDFium refers to but forgets to
// keep when it rewrites only some of a page's content streams. The ones it
// loses are always its neutral default.
func healStates(ctx *model.Context) error {
	for i := 0; i < ctx.PageCount; i++ {
		p, _, err := page(ctx, i)
		if err != nil {
			return err
		}
		o, err := ctx.Dereference(p["Resources"])
		res, ok := o.(types.Dict)
		if err != nil || !ok {
			continue
		}
		o, _ = ctx.Dereference(res["ExtGState"])
		gs, ok := o.(types.Dict)
		if !ok {
			continue
		}
		mine := false
		for k := range gs {
			mine = mine || strings.HasPrefix(k, "FXE")
		}
		if !mine {
			continue
		}
		c, err := ctx.PageContent(p, i+1)
		if err != nil {
			continue
		}
		for _, m := range stateRef.FindAllSubmatch(c, -1) {
			if k := string(m[1]); gs[k] == nil {
				gs[k] = types.Dict{"BM": types.Name("Normal"), "CA": types.Integer(1), "ca": types.Integer(1)}
			}
		}
	}
	return nil
}

func (w *writer) annot(a *Annot) error {
	p, pref, err := page(w.ctx, a.Page)
	if err != nil {
		return err
	}
	g := &gfx{fonts: map[string]types.Object{}, xobj: map[string]types.Object{}, gs: types.NewDict()}
	op := a.Opacity
	if op <= 0 || op > 1 {
		op = 1
	}
	d := types.Dict{
		"Type": types.Name("Annot"), "Subtype": types.Name(subtypes[a.Type]), "F": types.Integer(4),
		"NM": str(a.ID), "P": *pref, "M": types.StringLiteral(types.DateString(stamp(a.Modified))),
	}
	if a.Author != "" {
		d["T"] = str(a.Author)
	}
	if a.Note != "" {
		d["Contents"] = str(a.Note)
	}
	if a.Color != "" && a.Type != "text" {
		r, gr, b := rgb(a.Color)
		d["C"] = nums(r, gr, b)
	}
	if op < 1 {
		d["CA"] = types.Float(op)
	}
	rect := a.Rect
	frame := false // appearance drawn in an upright local frame
	var bw, bh float64
	lw := a.Width
	if lw <= 0 {
		lw = 1
	}
	switch a.Type {
	case "highlight", "underline", "strike", "squiggly":
		qp := types.Array{}
		var pts []float64
		for _, q := range a.Quads {
			qp = append(qp, nums(q...)...)
			pts = append(pts, q...)
		}
		d["QuadPoints"] = qp
		rect = grow(box(pts), 2)
		w.markup(g, a)
	case "pen", "pencil", "marker":
		ink := types.Array{}
		var pts []float64
		for _, s := range append(append([][]float64{}, a.Strokes...), a.Outline...) {
			pts = append(pts, s...)
		}
		for _, s := range a.Strokes {
			ink = append(ink, nums(s...))
		}
		d["InkList"] = ink
		d["BS"] = types.Dict{"W": types.Float(lw), "S": types.Name("S")}
		rect = grow(box(pts), lw)
		if len(a.Outline) > 0 {
			g.colour(a.Color, "rg")
			for _, o := range a.Outline {
				poly(g, o)
				g.f("f")
			}
		} else {
			g.colour(a.Color, "RG")
			g.f("%.3f w 1 J 1 j", lw)
			for _, s := range a.Strokes {
				smooth(g, s)
				g.f("S")
			}
		}
	case "rect", "ellipse":
		d["BS"] = border(a, lw)
		if a.Fill != "" {
			r, gr, b := rgb(a.Fill)
			d["IC"] = nums(r, gr, b)
			g.colour(a.Fill, "rg")
		}
		g.colour(a.Color, "RG")
		dash(g, a, lw)
		x, y, W, H := rect[0]+lw/2, rect[1]+lw/2, max(rect[2]-rect[0]-lw, 0.1), max(rect[3]-rect[1]-lw, 0.1)
		if a.Type == "rect" {
			g.f("%.3f %.3f %.3f %.3f re", x, y, W, H)
		} else {
			ellipse(g, x, y, W, H)
		}
		if a.Fill != "" {
			g.f("B")
		} else {
			g.f("S")
		}
	case "line":
		P := a.Points
		d["L"] = nums(P...)
		d["BS"] = border(a, lw)
		rect = grow(box(P), lw*5+2)
		g.colour(a.Color, "RG")
		g.colour(a.Color, "rg")
		dash(g, a, lw)
		x2, y2 := P[2], P[3]
		if a.Arrow {
			d["LE"] = types.Array{types.Name("None"), types.Name("ClosedArrow")}
			an := math.Atan2(P[3]-P[1], P[2]-P[0])
			L := lw*3 + 4
			c, s := math.Cos(an), math.Sin(an)
			x2, y2 = P[2]-c*L*0.8, P[3]-s*L*0.8
			g.f("%.3f %.3f m %.3f %.3f l %.3f %.3f l h f", P[2], P[3], P[2]-c*L-s*L*0.45, P[3]-s*L+c*L*0.45, P[2]-c*L+s*L*0.45, P[3]-s*L-c*L*0.45)
		}
		g.f("%.3f %.3f m %.3f %.3f l S", P[0], P[1], x2, y2)
	case "link":
		d["Border"] = types.NewIntegerArray(0, 0, 0)
		d.Delete("C")
		if a.Target != nil {
			_, t, err := page(w.ctx, *a.Target)
			if err != nil {
				return err
			}
			d["Dest"] = types.Array{*t, types.Name("Fit")}
		} else {
			d["A"] = types.Dict{"S": types.Name("URI"), "URI": str(a.URI)}
		}
	case "redact":
		d["QuadPoints"] = nums(rect[0], rect[3], rect[2], rect[3], rect[0], rect[1], rect[2], rect[1])
		g.f("0.8 0.1 0.1 RG 1 w %.3f %.3f %.3f %.3f re S", rect[0]+.5, rect[1]+.5, rect[2]-rect[0]-1, rect[3]-rect[1]-1)
	default:
		frame = true
		bw, bh = rect[2]-rect[0], rect[3]-rect[1]
		if a.Rot%180 != 0 {
			bw, bh = bh, bw
		}
		if err := w.framed(g, d, a, bw, bh); err != nil {
			return err
		}
	}
	d["Rect"] = nums(rect...)
	if a.Type != "link" {
		form := types.Dict{"Type": types.Name("XObject"), "Subtype": types.Name("Form"), "BBox": nums(rect...)}
		if frame {
			form["BBox"] = nums(0, 0, bw, bh)
			if m, ok := map[int][]float64{90: {0, 1, -1, 0, 0, 0}, 180: {-1, 0, 0, -1, 0, 0}, 270: {0, -1, 1, 0, 0, 0}}[a.Rot]; ok {
				form["Matrix"] = nums(m...)
			}
		}
		res := types.NewDict()
		put := func(k string, m map[string]types.Object) {
			if len(m) > 0 {
				x := types.NewDict()
				for n, v := range m {
					x[n] = v
				}
				res[k] = x
			}
		}
		put("Font", g.fonts)
		put("XObject", g.xobj)
		form["Resources"] = res
		blend := a.Type == "highlight" || a.Type == "marker"
		content := g.Bytes()
		if op < 1 || blend {
			// Draw through a transparency group so overlaps do not darken.
			form["Group"] = types.Dict{"S": types.Name("Transparency"), "I": types.Boolean(!blend)}
			inner, err := stream(w.ctx, form, content)
			if err != nil {
				return err
			}
			gs := types.Dict{"Type": types.Name("ExtGState"), "ca": types.Float(op), "CA": types.Float(op)}
			if blend {
				gs["BM"] = types.Name("Multiply")
			}
			outer := types.Dict{"Type": types.Name("XObject"), "Subtype": types.Name("Form"), "BBox": form["BBox"],
				"Resources": types.Dict{"ExtGState": types.Dict{"G": gs}, "XObject": types.Dict{"F": *inner}}}
			if m, ok := form["Matrix"]; ok {
				outer["Matrix"] = m
				delete(form, "Matrix")
				// re-encode inner without the matrix: it now lives outside
				if inner, err = stream(w.ctx, form, content); err != nil {
					return err
				}
				outer["Resources"].(types.Dict)["XObject"] = types.Dict{"F": *inner}
			}
			form, content = outer, []byte("/G gs /F Do\n")
		}
		ref, err := stream(w.ctx, form, content)
		if err != nil {
			return err
		}
		d["AP"] = types.Dict{"N": *ref}
	}
	// Our own copy of the model lets the file reopen fully editable.
	c := *a
	c.Asset = ""
	j, err := json.Marshal(c)
	if err != nil {
		return err
	}
	d["QuireData"] = types.NewHexLiteral(j)
	d["QuireRect"] = nums(rect...)
	ref, err := w.ctx.IndRefForNewObject(d)
	if err != nil {
		return err
	}
	an, _ := w.ctx.DereferenceArray(p["Annots"])
	p["Annots"] = append(append(types.Array{}, an...), *ref)
	return nil
}

func stamp(s string) time.Time {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	return time.Now()
}

func border(a *Annot, lw float64) types.Dict {
	b := types.Dict{"W": types.Float(lw), "S": types.Name("S")}
	if a.Dash {
		b["S"], b["D"] = types.Name("D"), nums(lw*3, lw*2)
	}
	return b
}

func dash(g *gfx, a *Annot, lw float64) {
	g.f("%.3f w", lw)
	if a.Dash {
		g.f("[%.3f %.3f] 0 d", lw*3, lw*2)
	}
}

func box(p []float64) []float64 {
	if len(p) < 2 {
		return []float64{0, 0, 1, 1}
	}
	b := []float64{p[0], p[1], p[0], p[1]}
	for i := 0; i+1 < len(p); i += 2 {
		b[0], b[1] = min(b[0], p[i]), min(b[1], p[i+1])
		b[2], b[3] = max(b[2], p[i]), max(b[3], p[i+1])
	}
	return b
}

func grow(b []float64, m float64) []float64 {
	return []float64{b[0] - m, b[1] - m, b[2] + m, b[3] + m}
}

func (w *writer) markup(g *gfx, a *Annot) {
	for _, q := range a.Quads {
		h := math.Hypot(q[0]-q[4], q[1]-q[5])
		at := func(t float64) (x1, y1, x2, y2 float64) { // t up from the baseline edge
			return q[4] + (q[0]-q[4])*t, q[5] + (q[1]-q[5])*t, q[6] + (q[2]-q[6])*t, q[7] + (q[3]-q[7])*t
		}
		switch a.Type {
		case "highlight":
			g.colour(a.Color, "rg")
			g.f("%.3f %.3f m %.3f %.3f l %.3f %.3f l %.3f %.3f l h f", q[0], q[1], q[2], q[3], q[6], q[7], q[4], q[5])
		case "underline", "strike":
			t := 0.08
			if a.Type == "strike" {
				t = 0.42
			}
			x1, y1, x2, y2 := at(t)
			g.colour(a.Color, "RG")
			g.f("%.3f w %.3f %.3f m %.3f %.3f l S", max(h*0.065, 0.6), x1, y1, x2, y2)
		case "squiggly":
			lx, ly, hx, hy := at(0.02)
			ux, uy, _, _ := at(0.14)
			L := math.Hypot(hx-lx, hy-ly)
			n := max(2, int(L/max(h*0.13, 0.8)))
			g.colour(a.Color, "RG")
			g.f("%.3f w 1 j %.3f %.3f m", max(h*0.05, 0.5), lx, ly)
			for i := 1; i <= n; i++ {
				k := float64(i) / float64(n)
				x, y := lx+(hx-lx)*k, ly+(hy-ly)*k
				if i%2 == 1 {
					x, y = x+ux-lx, y+uy-ly
				}
				g.f("%.3f %.3f l", x, y)
			}
			g.f("S")
		}
	}
}

func poly(g *gfx, p []float64) {
	for i := 0; i+1 < len(p); i += 2 {
		o := "l"
		if i == 0 {
			o = "m"
		}
		g.f("%.3f %.3f %s", p[i], p[i+1], o)
	}
	g.f("h")
}

// smooth draws quadratic curves through segment midpoints, as the editor does.
func smooth(g *gfx, p []float64) {
	n := len(p) / 2
	if n == 0 {
		return
	}
	x, y := p[0], p[1]
	g.f("%.3f %.3f m", x, y)
	if n == 1 {
		g.f("%.3f %.3f l", x+0.01, y)
		return
	}
	for i := 1; i < n-1; i++ {
		cx, cy := p[2*i], p[2*i+1]
		ex, ey := (cx+p[2*i+2])/2, (cy+p[2*i+3])/2
		g.f("%.3f %.3f %.3f %.3f %.3f %.3f c", x+(cx-x)*2/3, y+(cy-y)*2/3, ex+(cx-ex)*2/3, ey+(cy-ey)*2/3, ex, ey)
		x, y = ex, ey
	}
	g.f("%.3f %.3f l", p[2*n-2], p[2*n-1])
}

func ellipse(g *gfx, x, y, w, h float64) {
	const k = 0.5522847498
	rx, ry := w/2, h/2
	cx, cy := x+rx, y+ry
	g.f("%.3f %.3f m", cx+rx, cy)
	g.f("%.3f %.3f %.3f %.3f %.3f %.3f c", cx+rx, cy+k*ry, cx+k*rx, cy+ry, cx, cy+ry)
	g.f("%.3f %.3f %.3f %.3f %.3f %.3f c", cx-k*rx, cy+ry, cx-rx, cy+k*ry, cx-rx, cy)
	g.f("%.3f %.3f %.3f %.3f %.3f %.3f c", cx-rx, cy-k*ry, cx-k*rx, cy-ry, cx, cy-ry)
	g.f("%.3f %.3f %.3f %.3f %.3f %.3f c h", cx+k*rx, cy-ry, cx+rx, cy-k*ry, cx+rx, cy)
}

func roundRect(g *gfx, x, y, w, h, r float64) {
	const k = 0.4477152502
	g.f("%.3f %.3f m %.3f %.3f l %.3f %.3f %.3f %.3f %.3f %.3f c", x+r, y, x+w-r, y, x+w-r*k, y, x+w, y+r*k, x+w, y+r)
	g.f("%.3f %.3f l %.3f %.3f %.3f %.3f %.3f %.3f c", x+w, y+h-r, x+w, y+h-r*k, x+w-r*k, y+h, x+w-r, y+h)
	g.f("%.3f %.3f l %.3f %.3f %.3f %.3f %.3f %.3f c", x+r, y+h, x+r*k, y+h, x, y+h-r*k, x, y+h-r)
	g.f("%.3f %.3f l %.3f %.3f %.3f %.3f %.3f %.3f c h", x, y+r, x, y+r*k, x+r*k, y, x+r, y)
}

func (w *writer) framed(g *gfx, d types.Dict, a *Annot, W, H float64) error {
	switch a.Type {
	case "text":
		r, gr, b := rgb(a.Color)
		d["DA"] = types.StringLiteral(fmt.Sprintf("/Helv %.2f Tf %.3f %.3f %.3f rg", a.Size, r, gr, b))
		d["Contents"] = str(a.Text)
		d["Q"] = types.Integer(map[string]int{"center": 1, "right": 2}[a.Align])
		if a.Rot != 0 {
			d["Rotate"] = types.Integer(a.Rot)
		}
		if a.Fill != "" {
			r, gr, b := rgb(a.Fill)
			d["C"] = nums(r, gr, b)
			g.colour(a.Fill, "rg")
			g.f("0 0 %.3f %.3f re f", W, H)
		}
		if a.Width > 0 {
			g.colour(a.Color, "RG")
			g.f("%.3f w %.3f %.3f %.3f %.3f re S", a.Width, a.Width/2, a.Width/2, W-a.Width, H-a.Width)
		} else {
			d["BS"] = types.Dict{"W": types.Integer(0)}
		}
		if a.Asset != "" { // script the built-in fonts cannot shape
			return w.image(g, a.Asset, 0, 0, W, H, false)
		}
		face := font.Get(a.Family, a.Bold, a.Italic)
		lines := a.Lines
		if len(lines) == 0 {
			lines = strings.Split(a.Text, "\n")
		}
		g.colour(a.Color, "rg")
		for i, l := range lines {
			x := TextPad
			switch a.Align {
			case "center":
				x = (W - face.Width(l, a.Size)) / 2
			case "right":
				x = W - TextPad - face.Width(l, a.Size)
			}
			w.show(g, face, l, a.Size, x, H-TextPad-a.Size*(FirstLine+LineStep*float64(i)))
		}
	case "stamp":
		face := font.Get(font.Sans, true, false)
		lw := max(1.2, H*0.05)
		g.colour(a.Color, "RG")
		g.f("%.3f w", lw)
		roundRect(g, lw/2, lw/2, W-lw, H-lw, H*0.16)
		g.f("S")
		size := min(H*0.52, (W-H*0.5)/max(face.Width(a.Text, 1), 0.1))
		g.colour(a.Color, "rg")
		w.show(g, face, a.Text, size, (W-face.Width(a.Text, size))/2, H/2-size*0.355)
		if a.Note == "" {
			d["Contents"] = str(a.Text)
		}
	case "mark":
		g.colour(a.Color, "RG")
		g.colour(a.Color, "rg")
		g.f("%.3f w 1 J 1 j", max(1, min(W, H)*0.12))
		switch a.Kind {
		case "cross":
			g.f("%.3f %.3f m %.3f %.3f l %.3f %.3f m %.3f %.3f l S", W*.2, H*.2, W*.8, H*.8, W*.2, H*.8, W*.8, H*.2)
		case "dot":
			ellipse(g, W*.25, H*.25, W*.5, H*.5)
			g.f("f")
		default:
			g.f("%.3f %.3f m %.3f %.3f l %.3f %.3f l S", W*.15, H*.5, W*.4, H*.22, W*.85, H*.8)
		}
	case "note":
		d["Name"] = types.Name("Comment")
		d["F"] = types.Integer(4 | 8 | 16) // print, no zoom, no rotate
		g.colour(a.Color, "rg")
		g.f("0.25 0.27 0.28 RG 0.8 w")
		g.f("%.3f %.3f m %.3f %.3f l %.3f %.3f l %.3f %.3f l %.3f %.3f l %.3f %.3f l %.3f %.3f l h B",
			W*.06, H*.94, W*.94, H*.94, W*.94, H*.28, W*.48, H*.28, W*.26, H*.06, W*.26, H*.28, W*.06, H*.28)
		g.f("%.3f %.3f m %.3f %.3f l %.3f %.3f m %.3f %.3f l S", W*.24, H*.72, W*.76, H*.72, W*.24, H*.5, W*.6, H*.5)
	case "image":
		return w.image(g, a.Asset, 0, 0, W, H, true)
	}
	return nil
}

func (w *writer) image(g *gfx, asset string, x, y, W, H float64, _ bool) error {
	o, ok := w.images[asset]
	if !ok {
		b := w.assets[asset]
		if b == nil {
			return fmt.Errorf("picture data is missing")
		}
		ref, err := embedImage(w.ctx, b)
		if err != nil {
			return err
		}
		o = *ref
		w.images[asset] = o
	}
	g.xobj["Im"] = o
	g.f("q %.3f 0 0 %.3f %.3f %.3f cm /Im Do Q", W, H, x, y)
	return nil
}

func embedImage(ctx *model.Context, b []byte) (*types.IndirectRef, error) {
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("unsupported picture: %w", err)
	}
	d := types.Dict{"Type": types.Name("XObject"), "Subtype": types.Name("Image"), "Width": types.Integer(cfg.Width), "Height": types.Integer(cfg.Height),
		"BitsPerComponent": types.Integer(8), "ColorSpace": types.Name("DeviceRGB")}
	if kind == "jpeg" && cfg.ColorModel != color.CMYKModel {
		if cfg.ColorModel == color.GrayModel {
			d["ColorSpace"] = types.Name("DeviceGray")
		}
		l := int64(len(b))
		d["Filter"], d["Length"] = types.Name("DCTDecode"), types.Integer(l)
		sd := types.StreamDict{Dict: d, Raw: b, StreamLength: &l, FilterPipeline: []types.PDFFilter{{Name: "DCTDecode"}}}
		return ctx.IndRefForNewObject(sd)
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	n := cfg.Width * cfg.Height
	px, al, opaque := make([]byte, 0, 3*n), make([]byte, 0, n), true
	bd := img.Bounds()
	for y := bd.Min.Y; y < bd.Max.Y; y++ {
		for x := bd.Min.X; x < bd.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			px, al = append(px, c.R, c.G, c.B), append(al, c.A)
			opaque = opaque && c.A == 255
		}
	}
	if !opaque {
		m, err := stream(ctx, types.Dict{"Type": types.Name("XObject"), "Subtype": types.Name("Image"), "Width": types.Integer(cfg.Width), "Height": types.Integer(cfg.Height),
			"BitsPerComponent": types.Integer(8), "ColorSpace": types.Name("DeviceGray")}, al)
		if err != nil {
			return nil, err
		}
		d["SMask"] = *m
	}
	return stream(ctx, d, px)
}

// show draws one line with an embedded, subset Unicode font.
func (w *writer) show(g *gfx, face *font.Face, s string, size, x, y float64) {
	u := w.faces[face]
	if u == nil {
		u = &faceUse{dict: types.NewDict(), used: map[rune]bool{}}
		if ref, err := w.ctx.IndRefForNewObject(u.dict); err == nil {
			u.ref = *ref
		}
		w.faces[face] = u
	}
	g.fonts[strings.ReplaceAll(face.Name, "-", "")] = u.ref
	var hex strings.Builder
	for _, r := range s {
		u.used[r] = true
		fmt.Fprintf(&hex, "%04X", face.Glyph(r))
	}
	g.f("BT /%s %.3f Tf %.3f %.3f Td <%s> Tj ET", strings.ReplaceAll(face.Name, "-", ""), size, x, y, hex.String())
}

func (w *writer) embedFonts() error {
	for face, u := range w.faces {
		var rs []rune
		for r := range u.used {
			rs = append(rs, r)
		}
		sort.Slice(rs, func(i, j int) bool { return rs[i] < rs[j] })
		sub := face.Subset(string(rs))
		ff, err := stream(w.ctx, types.Dict{"Length1": types.Integer(len(sub))}, sub)
		if err != nil {
			return err
		}
		name := "QUIREA+" + face.Name
		if len(rs) > 0 { // vary the tag so subsets are never merged by readers
			var h uint32
			for _, r := range rs {
				h = h*31 + uint32(r)
			}
			t := []byte("AAAAAA")
			for i := range t {
				t[i] += byte(h % 26)
				h /= 26
			}
			name = string(t) + "+" + face.Name
		}
		flags := 4
		desc := types.Dict{"Type": types.Name("FontDescriptor"), "FontName": types.Name(name), "Flags": types.Integer(flags),
			"FontBBox": types.NewIntegerArray(-600, -400, 2100, 1100), "ItalicAngle": types.Integer(0), "Ascent": types.Integer(face.Ascent),
			"Descent": types.Integer(face.Descent), "CapHeight": types.Integer(716), "StemV": types.Integer(80), "FontFile2": *ff}
		dref, err := w.ctx.IndRefForNewObject(desc)
		if err != nil {
			return err
		}
		var wa types.Array
		var cm bytes.Buffer
		cm.WriteString("/CIDInit /ProcSet findresource begin 12 dict begin begincmap /CMapName /Q def /CMapType 2 def\n1 begincodespacerange <0000> <FFFF> endcodespacerange\n")
		seen := map[uint16]bool{}
		for _, r := range rs {
			gid := face.Glyph(r)
			if seen[gid] || gid == 0 {
				continue
			}
			seen[gid] = true
			wa = append(wa, types.Integer(gid), types.Array{types.Float(face.Advance(gid))})
			var b []byte
			for _, x := range utf16(r) {
				b = binary.BigEndian.AppendUint16(b, x)
			}
			fmt.Fprintf(&cm, "1 beginbfchar <%04X> <%X> endbfchar\n", gid, b)
		}
		cm.WriteString("endcmap CMapName currentdict /CMap defineresource pop end end\n")
		tu, err := stream(w.ctx, types.Dict{}, cm.Bytes())
		if err != nil {
			return err
		}
		cid, err := w.ctx.IndRefForNewObject(types.Dict{"Type": types.Name("Font"), "Subtype": types.Name("CIDFontType2"), "BaseFont": types.Name(name),
			"CIDSystemInfo":  types.Dict{"Registry": types.StringLiteral("Adobe"), "Ordering": types.StringLiteral("Identity"), "Supplement": types.Integer(0)},
			"FontDescriptor": *dref, "W": wa, "CIDToGIDMap": types.Name("Identity")})
		if err != nil {
			return err
		}
		for k, v := range (types.Dict{"Type": types.Name("Font"), "Subtype": types.Name("Type0"), "BaseFont": types.Name(name),
			"Encoding": types.Name("Identity-H"), "DescendantFonts": types.Array{*cid}, "ToUnicode": *tu}) {
			u.dict[k] = v
		}
	}
	return nil
}

func utf16(r rune) []uint16 {
	if r >= 0x10000 {
		r -= 0x10000
		return []uint16{uint16(0xD800 + r>>10), uint16(0xDC00 + r&0x3FF)}
	}
	return []uint16{uint16(r)}
}

// TakeAnnots lifts editable markup out of a document. Anything that cannot be
// represented faithfully is left where it is. When nothing was lifted the
// original bytes come back untouched.
func TakeAnnots(data []byte, newID func() string) (rest []byte, out []Annot, assets map[string][]byte, err error) {
	ctx, err := read(data)
	if err != nil {
		return nil, nil, nil, err
	}
	out, assets = []Annot{}, map[string][]byte{}
	err = safely(func() error {
		for i := 0; i < ctx.PageCount; i++ {
			p, _, err := page(ctx, i)
			if err != nil {
				return err
			}
			arr, _ := ctx.DereferenceArray(p["Annots"])
			if len(arr) == 0 {
				continue
			}
			threaded := map[string]bool{} // part of a reply thread
			for _, o := range arr {
				if d, _ := ctx.DereferenceDict(o); d != nil {
					if irt, ok := d["IRT"]; ok {
						threaded[irt.String()] = true
						threaded[o.String()] = true
					}
				}
			}
			var keep types.Array
			gone := map[string]bool{}
			for _, o := range arr {
				d, _ := ctx.DereferenceDict(o)
				if d == nil || threaded[o.String()] {
					keep = append(keep, o)
					continue
				}
				a, asset, ok := lift(ctx, d)
				if !ok {
					keep = append(keep, o)
					continue
				}
				a.Page, a.ID = i, newID()
				if asset != nil {
					a.Asset = newID()
					assets[a.Asset] = asset
				}
				gone[o.String()] = true
				out = append(out, a)
			}
			if len(gone) == 0 {
				continue
			}
			final := types.Array{}
			for _, o := range keep {
				if d, _ := ctx.DereferenceDict(o); d != nil {
					if pr, ok := d["Parent"]; ok && gone[pr.String()] {
						continue // pop-up of something we lifted
					}
				}
				final = append(final, o)
			}
			if len(final) == 0 {
				p.Delete("Annots")
			} else {
				p["Annots"] = final
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, nil, err
	}
	if len(out) == 0 {
		return data, out, assets, nil
	}
	rest, err = write(ctx)
	return rest, out, assets, err
}

func floats(ctx *model.Context, o types.Object) []float64 {
	a, err := ctx.DereferenceArray(o)
	if err != nil {
		return nil
	}
	out := make([]float64, 0, len(a))
	for _, x := range a {
		f, err := ctx.DereferenceNumber(x)
		if err != nil {
			return nil
		}
		out = append(out, f)
	}
	return out
}

func lift(ctx *model.Context, d types.Dict) (a Annot, asset []byte, ok bool) {
	st := d.NameEntry("Subtype")
	if st == nil {
		return
	}
	text := func(k string) string {
		o, ok := d.Find(k)
		if !ok {
			return ""
		}
		s, _ := ctx.DereferenceText(o)
		return s
	}
	rect := floats(ctx, d["Rect"])
	if len(rect) != 4 {
		return
	}
	rect = box(rect)
	if h, err := d.StringEntryBytes("QuireData"); err == nil && len(h) > 0 {
		was := floats(ctx, d["QuireRect"])
		if len(was) == 4 && json.Unmarshal(h, &a) == nil && subtypes[a.Type] == *st {
			same := true
			for i := range was {
				same = same && math.Abs(was[i]-rect[i]) < 0.6
			}
			if !same {
				return a, nil, false // moved by another program
			}
			if a.Type != "text" && a.Type != "stamp" {
				a.Note = text("Contents")
			} else if a.Type == "text" && text("Contents") != a.Text {
				return a, nil, false
			}
			if a.Type == "image" || a.Kind == "raster" {
				if asset = assetOf(ctx, d); asset == nil {
					return a, nil, false
				}
			}
			return a, asset, true
		}
		return
	}
	// Markup made elsewhere.
	if _, rich := d["RC"]; rich && *st == "FreeText" {
		return
	}
	a = Annot{Note: text("Contents"), Author: text("T"), Opacity: 1}
	if o, okc := d.Find("CA"); okc {
		if f, err := ctx.DereferenceNumber(o); err == nil {
			a.Opacity = f
		}
	}
	a.Color = hex(floats(ctx, d["C"]))
	if a.Color == "" {
		return a, nil, false
	}
	a.Width = 1
	if bs, _ := ctx.DereferenceDict(d["BS"]); bs != nil {
		if o, okw := bs.Find("W"); okw {
			a.Width, _ = ctx.DereferenceNumber(o)
		}
		if s := bs.NameEntry("S"); s != nil && *s != "S" {
			return a, nil, false
		}
	} else if b := floats(ctx, d["Border"]); len(b) == 3 {
		a.Width = b[2]
	}
	if m, err := types.DateTime(text("M"), true); err {
		a.Modified = m.UTC().Format(time.RFC3339)
	}
	switch *st {
	case "Highlight", "Underline", "StrikeOut", "Squiggly":
		q := floats(ctx, d["QuadPoints"])
		if len(q) == 0 || len(q)%8 != 0 {
			return
		}
		a.Width = 0
		a.Type = map[string]string{"Highlight": "highlight", "Underline": "underline", "StrikeOut": "strike", "Squiggly": "squiggly"}[*st]
		for i := 0; i < len(q); i += 8 {
			a.Quads = append(a.Quads, q[i:i+8:i+8])
		}
		return a, nil, true
	case "Ink":
		l, _ := ctx.DereferenceArray(d["InkList"])
		for _, o := range l {
			if s := floats(ctx, o); len(s) >= 2 && len(s)%2 == 0 {
				a.Strokes = append(a.Strokes, s)
			}
		}
		a.Type = "pen"
		return a, nil, len(a.Strokes) > 0
	case "Square", "Circle":
		if _, cloudy := d["BE"]; cloudy {
			return
		}
		a.Type = map[string]string{"Square": "rect", "Circle": "ellipse"}[*st]
		a.Fill = hex(floats(ctx, d["IC"]))
		if rd := floats(ctx, d["RD"]); len(rd) == 4 {
			rect = []float64{rect[0] + rd[0] - a.Width/2, rect[1] + rd[1] - a.Width/2, rect[2] - rd[2] + a.Width/2, rect[3] - rd[3] + a.Width/2}
		}
		a.Rect = rect
		return a, nil, rect[2] > rect[0] && rect[3] > rect[1]
	case "Text":
		if _, state := d["StateModel"]; state {
			return
		}
		a.Type, a.Width, a.Rect = "note", 0, []float64{rect[0], rect[3] - 20, rect[0] + 20, rect[3]}
		return a, nil, true
	}
	return
}

func hex(c []float64) string {
	b := func(v float64) int { return int(math.Round(max(0, min(1, v)) * 255)) }
	switch len(c) {
	case 1:
		return fmt.Sprintf("#%02x%02x%02x", b(c[0]), b(c[0]), b(c[0]))
	case 3:
		return fmt.Sprintf("#%02x%02x%02x", b(c[0]), b(c[1]), b(c[2]))
	}
	return ""
}

// assetOf recovers the picture from an appearance we wrote earlier.
func assetOf(ctx *model.Context, d types.Dict) []byte {
	ap, _ := ctx.DereferenceDict(d["AP"])
	if ap == nil {
		return nil
	}
	o := ap["N"]
	for depth := 0; depth < 3; depth++ {
		sd, _, err := ctx.DereferenceStreamDict(o)
		if err != nil || sd == nil {
			return nil
		}
		if s := sd.Dict.NameEntry("Subtype"); s != nil && *s == "Image" {
			return decodeImage(ctx, sd)
		}
		res, _ := ctx.DereferenceDict(sd.Dict["Resources"])
		if res == nil {
			return nil
		}
		x, _ := ctx.DereferenceDict(res["XObject"])
		if im, ok := x.Find("Im"); ok {
			o = im
		} else if f, ok := x.Find("F"); ok {
			o = f
		} else {
			return nil
		}
	}
	return nil
}

func decodeImage(ctx *model.Context, sd *types.StreamDict) []byte {
	if sd.HasSoleFilterNamed("DCTDecode") {
		return sd.Raw
	}
	w, h := sd.IntEntry("Width"), sd.IntEntry("Height")
	if w == nil || h == nil || sd.Decode() != nil || len(sd.Content) < *w**h*3 {
		return nil
	}
	var alpha []byte
	if m, ok := sd.Find("SMask"); ok {
		s, _, err := ctx.DereferenceStreamDict(m)
		if err != nil || s == nil || s.Decode() != nil || len(s.Content) < *w**h {
			return nil
		}
		alpha = s.Content
	}
	img := image.NewNRGBA(image.Rect(0, 0, *w, *h))
	for i := 0; i < *w**h; i++ {
		copy(img.Pix[4*i:], sd.Content[3*i:3*i+3])
		img.Pix[4*i+3] = 255
		if alpha != nil {
			img.Pix[4*i+3] = alpha[i]
		}
	}
	var buf bytes.Buffer
	if png.Encode(&buf, img) != nil {
		return nil
	}
	return buf.Bytes()
}

// Bounds returns the area an annotation occupies.
func (a *Annot) Bounds() [4]float64 {
	if len(a.Rect) == 4 {
		return [4]float64(a.Rect)
	}
	var p []float64
	for _, g := range [][][]float64{a.Quads, a.Strokes, a.Outline} {
		for _, s := range g {
			p = append(p, s...)
		}
	}
	return [4]float64(grow(box(append(p, a.Points...)), a.Width/2))
}
