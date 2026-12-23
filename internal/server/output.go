package server

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"image/jpeg"
	"image/png"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"quire/internal/engine"
	"quire/internal/pdfx"
)

func (s *Server) info(_ *http.Request, d *doc) (any, error) {
	return pdfx.ReadInfo(d.cur.base.data)
}

// final returns the current pages with markup, unprotected.
func (d *doc) final() ([]byte, error) {
	return pdfx.SetAnnots(d.cur.base.data, d.cur.annots, d.assets)
}

func (s *Server) export(r *http.Request, d *doc) (any, error) {
	var q struct {
		Kind, Path string
		Pages      []int
		DPI        int
		Each       int
	}
	if err := body(r, &q); err != nil {
		return nil, err
	}
	if q.Path == "" {
		return nil, errors.New("choose where to save")
	}
	if !d.acc.Owner && !d.cur.sec.Copy {
		return nil, errRestricted
	}
	b := d.cur.base
	if len(q.Pages) == 0 {
		for i := range b.pages {
			q.Pages = append(q.Pages, i)
		}
	}
	for _, p := range q.Pages {
		if p < 0 || p >= len(b.pages) {
			return nil, errors.New("no such page")
		}
	}
	stem := strings.TrimSuffix(q.Path, filepath.Ext(q.Path))
	switch q.Kind {
	case "pdf":
		f, err := d.final()
		if err == nil {
			f, err = s.eng.Import(nil, f, q.Pages, 0)
		}
		if err != nil {
			return nil, err
		}
		return done(1, q.Path), writeFile(q.Path, f)
	case "split":
		f, err := d.final()
		if err != nil {
			return nil, err
		}
		q.Each = max(1, q.Each)
		n := 0
		for i := 0; i < len(q.Pages); i += q.Each {
			n++
			part, err := s.eng.Import(nil, f, q.Pages[i:min(i+q.Each, len(q.Pages))], 0)
			if err != nil {
				return nil, err
			}
			if err := writeFile(fmt.Sprintf("%s-%0*d.pdf", stem, digits(len(q.Pages)), n), part); err != nil {
				return nil, err
			}
		}
		return done(n, stem), nil
	case "png", "jpg":
		f, err := d.final()
		if err != nil {
			return nil, err
		}
		dpi := max(36, min(q.DPI, 600))
		key := "export" + newID()
		for _, p := range q.Pages {
			w := int(min(b.pages[p].W*float64(dpi)/72, 10000))
			img, err := s.eng.Render(key, f, p, w)
			if err != nil {
				return nil, err
			}
			if q.Kind == "jpg" {
				m, err := png.Decode(bytes.NewReader(img))
				if err != nil {
					return nil, err
				}
				var j bytes.Buffer
				if err := jpeg.Encode(&j, m, &jpeg.Options{Quality: 90}); err != nil {
					return nil, err
				}
				img = j.Bytes()
			}
			out := q.Path
			if len(q.Pages) > 1 {
				out = fmt.Sprintf("%s-%0*d.%s", stem, digits(len(b.pages)), p+1, q.Kind)
			}
			if err := writeFile(out, img); err != nil {
				return nil, err
			}
		}
		return done(len(q.Pages), q.Path), nil
	case "txt":
		var t strings.Builder
		for _, p := range q.Pages {
			x, err := s.pageText(b, p)
			if err != nil {
				return nil, err
			}
			t.WriteString(strings.TrimSpace(strings.ReplaceAll(strings.Join(x.Chars, ""), "\r\n", "\n")))
			t.WriteString("\n\n")
		}
		return done(1, q.Path), writeFile(q.Path, []byte(t.String()))
	case "docx":
		f, err := s.docx(b, q.Pages)
		if err != nil {
			return nil, err
		}
		return done(1, q.Path), writeFile(q.Path, f)
	}
	return nil, errors.New("unknown format")
}

func done(n int, p string) any { return map[string]any{"files": n, "path": p} }

func digits(n int) int { return len(strconv.Itoa(n)) }

// docx writes a Word document with the text, reflowed into styled paragraphs.
func (s *Server) docx(b *base, pages []int) ([]byte, error) {
	var x strings.Builder
	x.WriteString(xml.Header + `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	esc := func(s string) string {
		var o bytes.Buffer
		xml.EscapeText(&o, []byte(s))
		return o.String()
	}
	for k, p := range pages {
		objs, err := s.eng.Objects(b.key(), b.data, p)
		if err != nil {
			return nil, err
		}
		objs = slices.DeleteFunc(objs, func(o engine.Object) bool { return o.Kind != "text" })
		var prev *engine.Object
		open := false
		closeP := func() {
			if open {
				x.WriteString("</w:p>")
				open = false
			}
		}
		for i := range objs {
			o := &objs[i]
			if prev != nil {
				gap := prev.Rect[1] - o.Rect[1]
				same := math.Abs(gap) < o.Size*0.5
				if !same && !(gap > 0 && gap < o.Size*1.7 && math.Abs(prev.Rect[0]-o.Rect[0]) < o.Size*2.5 && math.Abs(prev.Size-o.Size) < 0.6 && prev.Bold == o.Bold) {
					closeP()
				}
			}
			if !open {
				x.WriteString("<w:p>")
				if k > 0 && prev == nil {
					x.WriteString("<w:pPr><w:pageBreakBefore/></w:pPr>")
				}
				open = true
			} else {
				x.WriteString(`<w:r><w:t xml:space="preserve"> </w:t></w:r>`)
			}
			fam := map[string]string{"serif": "Times New Roman", "mono": "Courier New"}[o.Family]
			if fam == "" {
				fam = "Arial"
			}
			fmt.Fprintf(&x, `<w:r><w:rPr><w:rFonts w:ascii="%s" w:hAnsi="%s" w:cs="%s"/>`, fam, fam, fam)
			if o.Bold {
				x.WriteString("<w:b/>")
			}
			if o.Italic {
				x.WriteString("<w:i/>")
			}
			fmt.Fprintf(&x, `<w:color w:val="%s"/><w:sz w:val="%d"/></w:rPr><w:t xml:space="preserve">%s</w:t></w:r>`, strings.TrimPrefix(o.Color, "#"), int(math.Round(o.Size*2)), esc(strings.TrimSpace(o.Text)))
			prev = o
		}
		closeP()
	}
	x.WriteString(`<w:sectPr/></w:body></w:document>`)
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, f := range [][2]string{
		{"[Content_Types].xml", xml.Header + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`},
		{"_rels/.rels", xml.Header + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="r1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", x.String()},
	} {
		w, err := z.Create(f[0])
		if err != nil {
			return nil, err
		}
		w.Write([]byte(f[1]))
	}
	err := z.Close()
	return buf.Bytes(), err
}

func printers() any {
	type pr struct {
		Name    string `json:"name"`
		Default bool   `json:"default"`
	}
	out := []pr{}
	b, err := exec.Command("lpstat", "-e").Output()
	if err != nil {
		return map[string]any{"available": false, "printers": out}
	}
	def, _ := exec.Command("lpstat", "-d").Output()
	for _, n := range strings.Fields(string(b)) {
		out = append(out, pr{n, strings.HasSuffix(strings.TrimSpace(string(def)), ": "+n)})
	}
	return map[string]any{"available": true, "printers": out}
}

func (s *Server) print(r *http.Request, d *doc) (any, error) {
	var q struct {
		Printer string
		Copies  int
		Pages   []int
		Duplex  bool
	}
	if err := body(r, &q); err != nil {
		return nil, err
	}
	if !d.acc.Owner && !d.cur.sec.Print {
		return nil, errRestricted
	}
	if strings.HasPrefix(q.Printer, "-") {
		return nil, errors.New("bad printer name")
	}
	f, err := d.final()
	if err == nil && len(q.Pages) > 0 {
		f, err = s.eng.Import(nil, f, q.Pages, 0)
	}
	if err != nil {
		return nil, err
	}
	args := []string{"-n", strconv.Itoa(max(1, min(q.Copies, 999))), "-t", d.name}
	if q.Printer != "" {
		args = append(args, "-d", q.Printer)
	}
	if q.Duplex {
		args = append(args, "-o", "sides=two-sided-long-edge")
	}
	c := exec.Command("lp", append(args, "-")...)
	c.Stdin = bytes.NewReader(f)
	c.Env = append(os.Environ(), "LC_ALL=C")
	if out, err := c.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("printing failed: %s", strings.TrimSpace(string(out)))
	}
	return nil, nil
}

type match struct {
	Page  int         `json:"page"`
	Quads [][]float64 `json:"quads"`
	Text  string      `json:"text"` // surrounding words
	At    int         `json:"at"`   // offset of the match inside Text, in characters
	Len   int         `json:"len"`
}

func (s *Server) search(r *http.Request) (any, error) {
	d := s.doc(r.PathValue("id"))
	if d == nil {
		return nil, errors.New("that document is no longer open")
	}
	d.mu.Lock()
	b := d.cur.base
	d.mu.Unlock()
	q := fold([]rune(strings.Join(strings.Fields(r.FormValue("q")), " ")), r.FormValue("case") != "")
	word := r.FormValue("word") != ""
	out := []match{}
	if len(q) == 0 {
		return out, nil
	}
	for p := range b.pages {
		if err := r.Context().Err(); err != nil {
			return nil, err
		}
		t, err := s.pageText(b, p)
		if err != nil {
			continue
		}
		// Collapse whitespace so that matches may span lines.
		var rs []rune
		var ix []int
		for i, c := range t.Chars {
			c := []rune(c)[0]
			if unicode.IsSpace(c) {
				if len(rs) == 0 || rs[len(rs)-1] == ' ' {
					continue
				}
				c = ' '
			}
			rs, ix = append(rs, c), append(ix, i)
		}
		hay := fold(rs, r.FormValue("case") != "")
		for i := 0; i+len(q) <= len(hay); i++ {
			if !slices.Equal(hay[i:i+len(q)], q) {
				continue
			}
			if word && ((i > 0 && letter(hay[i-1])) || (i+len(q) < len(hay) && letter(hay[i+len(q)]))) {
				continue
			}
			a, z := max(0, i-28), min(len(rs), i+len(q)+44)
			out = append(out, match{p, quads(t, b.pages[p], ix[i], ix[i+len(q)-1]), string(rs[a:z]), i - a, len(q)})
			i += len(q) - 1
			if len(out) >= 2000 {
				return out, nil
			}
		}
	}
	return out, nil
}

func letter(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func fold(r []rune, exact bool) []rune {
	o := slices.Clone(r)
	if !exact {
		for i := range o {
			o[i] = unicode.ToLower(o[i])
		}
	}
	return o
}

// quads turns a character range into one quad per line, in reading order for
// the page's rotation (TL TR BL BR).
func quads(t engine.Text, pg engine.Page, a, z int) [][]float64 {
	out := [][]float64{}
	var cur [4]float64
	have := false
	flush := func() {
		if have {
			x0, y0, x1, y1 := cur[0], cur[1], cur[2], cur[3]
			switch pg.Rotate {
			case 90:
				out = append(out, []float64{x0, y0, x0, y1, x1, y0, x1, y1})
			case 180:
				out = append(out, []float64{x1, y0, x0, y0, x1, y1, x0, y1})
			case 270:
				out = append(out, []float64{x1, y1, x1, y0, x0, y1, x0, y0})
			default:
				out = append(out, []float64{x0, y1, x1, y1, x0, y0, x1, y0})
			}
		}
		have = false
	}
	v := 1 // index of the across-line axis
	if pg.Rotate%180 != 0 {
		v = 0
	}
	for i := a; i <= z; i++ {
		b := [4]float64(t.Boxes[4*i : 4*i+4])
		if b[2] <= b[0] || b[3] <= b[1] {
			continue
		}
		if have {
			ov := min(cur[v+2], b[v+2]) - max(cur[v], b[v])
			if ov < 0.4*min(cur[v+2]-cur[v], b[v+2]-b[v]) {
				flush()
			}
		}
		if !have {
			cur, have = b, true
			continue
		}
		cur = [4]float64{min(cur[0], b[0]), min(cur[1], b[1]), max(cur[2], b[2]), max(cur[3], b[3])}
	}
	flush()
	return out
}
