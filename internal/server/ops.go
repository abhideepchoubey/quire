package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"quire/internal/engine"
	"quire/internal/ocr"
	"quire/internal/pdfx"
	"quire/internal/sign"
)

var errRestricted = errors.New("restricted")

// op is a command from the editor. Each one becomes a single undo step.
type op struct {
	Op     string `json:"op"`
	Page   int    `json:"page"`
	Pages  []int  `json:"pages"`
	Index  []int  `json:"index"`
	Rev    int64  `json:"rev"` // revision that page/index refer to
	To     int    `json:"to"`
	At     int    `json:"at"`
	Deg    int    `json:"deg"`
	Label  string `json:"label"`
	Blob   string `json:"blob"`
	Lang   string `json:"lang"`
	Level  string `json:"level"`
	Text   string `json:"text"`
	Author string `json:"author"`

	Put    []pdfx.Annot       `json:"put"`
	Remove []string           `json:"remove"`
	Box    [4]float64         `json:"box"`
	From   [4]float64         `json:"from"`
	Dest   [4]float64         `json:"dest"`
	W      float64            `json:"w"`
	H      float64            `json:"h"`
	Style  engine.TextStyle   `json:"style"`
	Stamp  engine.TextStamp   `json:"stamp"`
	Fill   []engine.FieldEdit `json:"fill"`
	Field  pdfx.NewField      `json:"field"`
	Tree   []pdfx.Bookmark    `json:"tree"`
	Info   pdfx.Info          `json:"info"`
	Sec    pdfx.Security      `json:"security"`
}

func (s *Server) do(ctx context.Context, d *doc, o op) (msg string, err error) {
	switch o.Op {
	case "undo":
		if n := len(d.undo); n > 0 {
			if !d.undo[n-1].base.data.load() {
				return "", errLost
			}
			before := d.blobs()
			d.redo = append(d.redo, d.cur)
			d.cur, d.undo = d.undo[n-1], d.undo[:n-1]
			s.settle(d, before)
		}
		return "", nil
	case "redo":
		if n := len(d.redo); n > 0 {
			if !d.redo[n-1].base.data.load() {
				return "", errLost
			}
			before := d.blobs()
			d.undo = append(d.undo, d.cur)
			d.cur, d.redo = d.redo[n-1], d.redo[:n-1]
			s.settle(d, before)
		}
		return "", nil
	}
	if !d.acc.Owner {
		return "", errRestricted
	}
	n := d.cur
	n.annots = slices.Clone(n.annots)
	if n.annots == nil {
		n.annots = []pdfx.Annot{}
	}
	n.label = o.Label
	data, count := n.base.data.bytes(), len(n.base.pages)
	if o.Rev != 0 && o.Rev != n.base.rev {
		return "", errors.New("the page changed in the meantime, please try again")
	}
	if len(o.Pages) == 0 && o.Op != "annots" {
		for i := 0; i < count; i++ {
			o.Pages = append(o.Pages, i)
		}
	}
	for _, p := range append([]int{o.Page}, o.Pages...) {
		if p < 0 || p >= count {
			return "", errors.New("no such page")
		}
	}
	var out []byte
	order := []int(nil) // new page i was old page order[i]; -1 for new pages
	ident := func() {
		for i := 0; i < count; i++ {
			order = append(order, i)
		}
	}
	switch o.Op {
	case "annots":
		for i := range o.Put {
			a := o.Put[i]
			if err := a.Valid(count); err != nil {
				return "", err
			}
			if a.Asset != "" && d.assets[a.Asset] == nil {
				b := s.takeBlob(a.Asset)
				if b == nil {
					return "", errors.New("picture data is missing")
				}
				d.assets[a.Asset] = b
			}
			a.Modified = time.Now().UTC().Format(time.RFC3339)
			if k := slices.IndexFunc(n.annots, func(x pdfx.Annot) bool { return x.ID == a.ID }); k >= 0 {
				n.annots[k] = a
			} else {
				n.annots = append(n.annots, a)
			}
		}
		n.annots = slices.DeleteFunc(n.annots, func(a pdfx.Annot) bool { return slices.Contains(o.Remove, a.ID) })
	case "rotate":
		out, err = s.eng.Rotate(data, o.Pages, o.Deg)
	case "deletePages":
		if len(o.Pages) >= count {
			return "", errors.New("a document needs at least one page")
		}
		ident()
		order = slices.DeleteFunc(order, func(i int) bool { return slices.Contains(o.Pages, i) })
		out, err = s.eng.DeletePages(data, o.Pages)
	case "movePages":
		ident()
		order = slices.DeleteFunc(order, func(i int) bool { return slices.Contains(o.Pages, i) })
		o.To = max(0, min(o.To, len(order)))
		order = slices.Insert(order, o.To, o.Pages...)
		out, err = s.eng.MovePages(data, o.Pages, o.To)
	case "blank":
		if o.At < 0 || o.At > count || o.W < 10 || o.H < 10 {
			return "", errors.New("bad page size")
		}
		ident()
		order = slices.Insert(order, o.At, -1)
		out, err = s.eng.InsertBlank(data, o.At, o.W, o.H)
	case "duplicate":
		ident()
		out = data
		ps := slices.Clone(o.Pages)
		slices.Sort(ps)
		for i := len(ps) - 1; i >= 0 && err == nil; i-- {
			order = slices.Insert(order, ps[i]+1, ps[i])
			out, err = s.eng.Import(out, data, []int{ps[i]}, ps[i]+1)
		}
	case "insert":
		if o.At < 0 || o.At > count {
			return "", errors.New("no such page")
		}
		src := s.takeBlob(o.Blob)
		if src == nil {
			return "", errors.New("file is missing")
		}
		if src, err = s.asPDF(src, o.Text); err != nil {
			return "", err
		}
		var ps []engine.Page
		if ps, err = s.eng.Pages("insert"+newID(), src); err != nil {
			return "", err
		}
		ident()
		for range ps {
			order = slices.Insert(order, o.At, -1)
		}
		out, err = s.eng.Import(data, src, nil, o.At)
		msg = fmt.Sprintf("Inserted %s", plural(len(ps), "page"))
	case "crop":
		out, err = s.eng.Crop(data, o.Pages, o.Box)
	case "text":
		out, err = s.eng.SetText(data, o.Page, o.Index, o.Text, o.Style)
	case "place":
		out, err = s.eng.PlaceObjects(data, o.Page, o.Index, o.From, o.Dest)
	case "drop":
		out, err = s.eng.RemoveObjects(data, o.Page, o.Index)
	case "replaceImage":
		b := s.takeBlob(o.Blob)
		if b == nil || len(o.Index) != 1 {
			return "", errors.New("picture data is missing")
		}
		out, err = s.eng.ReplaceImage(data, o.Page, o.Index[0], b)
	case "stamp":
		out, err = s.eng.Stamp(data, o.Pages, o.Stamp)
	case "redact":
		out, msg, err = s.redact(&n, data)
	case "fill":
		out, err = s.eng.Fill(data, o.Fill)
	case "addField":
		out, err = pdfx.AddField(data, o.Field)
	case "removeField":
		out, err = pdfx.RemoveWidget(data, o.Page, o.At)
	case "outline":
		out, err = pdfx.SetOutline(data, o.Tree)
	case "info":
		out, err = pdfx.SetInfo(data, o.Info)
	case "sanitize":
		if out, err = pdfx.Sanitize(data); err == nil {
			for i := range n.annots {
				n.annots[i].Author = ""
			}
			msg = "Hidden information removed"
		}
	case "flatten":
		var b []byte
		if b, err = pdfx.SetAnnots(data, n.annots, d.assets); err == nil {
			out, err = s.eng.Flatten(b)
			n.annots = []pdfx.Annot{}
		}
	case "compress":
		px, q := 2000, 78
		switch o.Level {
		case "strong":
			px, q = 1200, 60
		case "light":
			px, q = 3000, 88
		}
		k := 0
		if out, k, err = pdfx.Compress(data, px, q); err == nil {
			if k == 0 || len(out) >= len(data) {
				return "Already as small as it gets: no pictures could be reduced", nil
			}
			msg = fmt.Sprintf("Reduced %s, %s smaller", plural(k, "picture"), size(len(data)-len(out)))
		}
	case "protect":
		if o.Sec.User == "" && o.Sec.Owner == "" {
			return "", errors.New("enter at least one password")
		}
		if len(o.Sec.User) > 127 || len(o.Sec.Owner) > 127 {
			return "", errors.New("passwords can be at most 127 bytes long")
		}
		if o.Sec.Owner == o.Sec.User && !(o.Sec.Print && o.Sec.Copy && o.Sec.Edit && o.Sec.Annot) {
			return "", errors.New("use a different password for permissions, otherwise anyone who can open the file has full rights")
		}
		n.sec = o.Sec
		msg = "Protection applies when you save"
	case "unprotect":
		n.sec = pdfx.Security{}
		msg = "Protection will be removed when you save"
	case "ocr":
		out, msg, err = s.recognise(ctx, n.base, o.Pages, o.Lang)
		if err == nil && out == nil {
			return msg, nil
		}
	default:
		return "", fmt.Errorf("unknown operation %q", o.Op)
	}
	if err != nil {
		return "", err
	}
	if out != nil {
		if n.base, err = s.newBase(out); err != nil {
			return "", fmt.Errorf("the result could not be read back: %w", err)
		}
	}
	if order != nil {
		n.annots = remap(n.annots, order)
	}
	s.push(d, n)
	return msg, nil
}

func plural(n int, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return fmt.Sprintf("%d %ss", n, w)
}

func size(n int) string {
	if n < 1<<20 {
		return fmt.Sprintf("%.0f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

// remap carries markup along when pages are moved, copied or removed.
func remap(in []pdfx.Annot, order []int) []pdfx.Annot {
	out := []pdfx.Annot{}
	first := map[int]int{}
	for i, o := range order {
		if _, ok := first[o]; !ok && o >= 0 {
			first[o] = i
		}
	}
	for i, o := range order {
		for _, a := range in {
			if a.Page != o {
				continue
			}
			if first[o] != i {
				a.ID = newID()
			}
			a.Page = i
			if a.Target != nil {
				t, ok := first[*a.Target]
				if !ok {
					continue
				}
				a.Target = &t
			}
			out = append(out, a)
		}
	}
	return out
}

func (s *Server) redact(n *state, data []byte) ([]byte, string, error) {
	areas := map[int][]engine.Redaction{}
	rects := map[int][][4]float64{}
	keep := []pdfx.Annot{}
	total := 0
	for _, a := range n.annots {
		if a.Type == "redact" {
			r := [4]float64(a.Rect)
			c := a.Fill
			if c == "" {
				c = "#000000"
			}
			areas[a.Page] = append(areas[a.Page], engine.Redaction{Rect: r, Color: c, Label: a.Text})
			rects[a.Page] = append(rects[a.Page], r)
			total++
		} else {
			keep = append(keep, a)
		}
	}
	if total == 0 {
		return nil, "", errors.New("mark something for redaction first")
	}
	imaged := 0
	for p, as := range areas {
		out, raster, err := s.eng.Redact(data, p, as)
		if err != nil {
			return nil, "", fmt.Errorf("page %d: %w", p+1, err)
		}
		if raster {
			imaged++
		}
		data = out
	}
	data, err := pdfx.ScrubPages(data, rects)
	if err != nil {
		return nil, "", err
	}
	// Comments sitting on a redacted area may quote what was removed.
	n.annots = slices.DeleteFunc(keep, func(a pdfx.Annot) bool {
		b := a.Bounds()
		for _, r := range rects[a.Page] {
			if b[0] < r[2] && b[2] > r[0] && b[1] < r[3] && b[3] > r[1] {
				return true
			}
		}
		return false
	})
	msg := "Permanently removed " + plural(total, "area")
	if imaged > 0 {
		msg += fmt.Sprintf(". %s had to be turned into a picture to be certain, so the text there is no longer selectable", plural(imaged, "page"))
	}
	return data, msg, nil
}

func (s *Server) recognise(ctx context.Context, b *base, pages []int, lang string) ([]byte, string, error) {
	layers, words := map[int][]engine.Word{}, 0
	for _, i := range pages {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		if t, err := s.pageText(b, i); err != nil {
			return nil, "", err
		} else if len(strings.TrimSpace(strings.Join(t.Chars, ""))) > 20 {
			continue // already has text
		}
		w := int(min(b.pages[i].W*300/72, 6000))
		png, err := s.eng.Render(b.key(), b.data.bytes(), i, w)
		if err != nil {
			return nil, "", err
		}
		ws, err := ocr.Read(ctx, png, lang, b.pages[i].W/float64(w))
		if err != nil {
			return nil, "", err
		}
		if len(ws) > 0 {
			layers[i] = ws
			words += len(ws)
		}
	}
	if words == 0 {
		return nil, "Nothing to recognise: these pages already have text, or none was found", nil
	}
	out, err := s.eng.AddTextLayer(b.data.bytes(), layers)
	return out, fmt.Sprintf("Recognised %s on %s", plural(words, "word"), plural(len(layers), "page")), err
}

// asPDF accepts a PDF or an image and returns an unprotected PDF.
func (s *Server) asPDF(b []byte, password string) ([]byte, error) {
	if strings.Contains(string(b[:min(len(b), 2048)]), "%PDF-") {
		p, acc, err := s.eng.Open(b, password)
		if err == nil && !acc.Owner {
			return nil, errors.New("that file is protected against reuse; open it with its permissions password and remove the protection first")
		}
		return p, err
	}
	return s.eng.ImagesToPDF([][]byte{b})
}

type signReq struct {
	ID       string     `json:"id"`
	Password string     `json:"password"`
	Reason   string     `json:"reason"`
	Location string     `json:"location"`
	TSA      string     `json:"tsa"`
	Certify  bool       `json:"certify"`
	Page     int        `json:"page"`
	Rect     [4]float64 `json:"rect"`
	Image    string     `json:"image"` // blob id, empty for invisible
	Path     string     `json:"path"`
}

func (s *Server) sign(d *doc, r signReq) error {
	if !d.acc.Owner {
		return errRestricted
	}
	if r.Path == "" {
		return errors.New("choose where to save the signed copy")
	}
	b, err := d.export()
	if err != nil {
		return err
	}
	pw := d.openPassword()
	req := sign.Request{ID: r.ID, Password: r.Password, DocPassword: pw, Reason: r.Reason, Location: r.Location, TSA: r.TSA, Certify: r.Certify, Page: r.Page, Rect: r.Rect}
	if r.Image != "" {
		if r.Page < 0 || r.Page >= len(d.cur.base.pages) {
			return errors.New("no such page")
		}
		if req.Image = s.peekBlob(r.Image); req.Image == nil {
			return errors.New("signature picture is missing")
		}
	}
	out, err := s.ids.Sign(b, req)
	if err != nil {
		return err
	}
	st, err := s.ids.Verify(out, pw)
	if err != nil || len(st) == 0 || !st[len(st)-1].Valid {
		return fmt.Errorf("the signature did not verify, so nothing was saved (%v)", err)
	}
	if err := writeFile(r.Path, out); err != nil {
		return err
	}
	s.takeBlob(r.Image)
	s.dropRecovery(d)
	sec := d.cur.sec
	if err := s.load(d, out, pw); err != nil {
		return err
	}
	if !d.acc.Owner { // we do hold the owner password, just not for reopening
		if err := s.load(d, out, sec.Owner); err != nil {
			return err
		}
	}
	d.cur.sec = sec
	d.path = r.Path
	d.name = baseName(r.Path)
	s.remember(d)
	return nil
}
