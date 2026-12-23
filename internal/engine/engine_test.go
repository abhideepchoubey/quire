package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newEngine(t testing.TB) *Engine {
	t.Helper()
	e, err := New(filepath.Join(os.TempDir(), "quire-test-cache"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return e
}

func fixture(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRenderAndText(t *testing.T) {
	t0 := time.Now()
	e := newEngine(t)
	t.Log("start", time.Since(t0))
	d := fixture(t, "contract.pdf")
	step := func(n string, f func() error) {
		t0 := time.Now()
		if err := f(); err != nil {
			t.Fatal(n, err)
		}
		t.Log(n, time.Since(t0))
	}
	step("pages", func() error { p, err := e.Pages("a", d); t.Log(p[0], len(p)); return err })
	for i := 0; i < 4; i++ {
		step("render", func() error { b, err := e.Render("a", d, i, 1200); t.Log(len(b)); return err })
	}
	step("text", func() error { x, err := e.Text("a", d, 0); t.Log(len(x.Chars)); return err })
	step("text", func() error { x, err := e.Text("a", d, 0); t.Log(len(x.Chars)); return err })
}

func must[T any](t testing.TB) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func text(t testing.TB, e *Engine, d []byte, page int) string {
	x, err := e.Text(t.Name()+string(rune(len(d)))+time.Now().String(), d, page)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(x.Chars, "")
}

// dump writes a render to $QUIRE_DUMP for eyeballing.
func dump(t testing.TB, e *Engine, d []byte, page int, name string) {
	if dir := os.Getenv("QUIRE_DUMP"); dir != "" {
		b := must[[]byte](t)(e.Render(name, d, page, 900))
		os.WriteFile(filepath.Join(dir, name+".png"), b, 0o644)
		os.WriteFile(filepath.Join(dir, name+".pdf"), d, 0o644)
	}
}

func TestEditText(t *testing.T) {
	e, d := newEngine(t), fixture(t, "contract.pdf")
	objs := must[[]Object](t)(e.Objects("o", d, 0))
	var line, img *Object
	for i := range objs {
		if strings.HasPrefix(objs[i].Text, "Payment falls due") && line == nil {
			line = &objs[i]
		}
		if objs[i].Kind == "image" {
			img = &objs[i]
		}
	}
	if line == nil || img == nil {
		t.Fatalf("objects: %+v", objs)
	}
	t.Logf("%+v", *line)
	d = must[[]byte](t)(e.SetText(d, 0, line.Index, "Payment falls due in sixty days — naïve Ünïcode Ж", TextStyle{Color: "#c02020", Size: 14}))
	if s := text(t, e, d, 0); !strings.Contains(s, "sixty days — naïve Ünïcode Ж") {
		t.Fatal(s)
	}
	objs = must[[]Object](t)(e.Objects("o2", d, 0))
	for i := range objs {
		if objs[i].Kind == "image" {
			img = &objs[i]
		}
	}
	d = must[[]byte](t)(e.PlaceObjects(d, 0, img.Index, img.Rect, [4]float64{300, 300, 400, 366}))
	d = must[[]byte](t)(e.Stamp(d, []int{0}, TextStamp{Text: "DRAFT", Color: "#cc0000", Opacity: 0.2, Angle: 45, Pos: "mc"}))
	d = must[[]byte](t)(e.Stamp(d, []int{0, 1}, TextStamp{Text: "Page {page} of {pages}", Size: 9, Pos: "tr", Margin: 24}))
	dump(t, e, d, 0, "edit")
}

func TestRotatedStamp(t *testing.T) {
	e, d := newEngine(t), fixture(t, "rot.pdf")
	d = must[[]byte](t)(e.Stamp(d, []int{0, 1, 2, 3}, TextStamp{Text: "Top left {page}", Size: 14, Pos: "tl", Margin: 24}))
	for i := 0; i < 4; i++ {
		dump(t, e, d, i, "rot"+string(rune('0'+i)))
	}
}

func TestRedact(t *testing.T) {
	e, d := newEngine(t), fixture(t, "contract.pdf")
	tx := must[Text](t)(e.Text("r", d, 0))
	i := strings.Index(strings.Join(tx.Chars, ""), "4929-1183-0042")
	b := tx.Boxes
	area := Redaction{Rect: [4]float64{b[4*i], b[4*i+1], b[4*(i+13)+2], b[4*i+3]}, Color: "#000000", Label: "REDACTED"}
	out, raster, err := e.Redact(d, 0, []Redaction{area})
	if err != nil {
		t.Fatal(err)
	}
	if raster {
		t.Error("simple text should not need rasterising")
	}
	s := text(t, e, out, 0)
	if strings.Contains(s, "4929") || !strings.Contains(s, "Account number") || !strings.Contains(s, "Page 1 of 6") {
		t.Fatal(s)
	}
	dump(t, e, out, 0, "redact")
	// Partially covering a picture must fall back to an image of the page.
	out, raster, err = e.Redact(d, 0, []Redaction{{Rect: [4]float64{300, 50, 400, 120}, Color: "#000000"}})
	if err != nil || !raster {
		t.Fatal(raster, err)
	}
	if s := text(t, e, out, 0); strings.TrimSpace(s) != "" {
		t.Fatal(s)
	}
	dump(t, e, out, 0, "redact-raster")
}

func TestForms(t *testing.T) {
	e, d := newEngine(t), fixture(t, "form.pdf")
	fs := must[[]Field](t)(e.Fields(d))
	var ed []FieldEdit
	for _, f := range fs {
		x := FieldEdit{Page: f.Page, Annot: f.Annot, Checked: true, Selected: 2, Value: "Åsa Lind"}
		if f.Type == "radio" && f.Rect[0] < 200 {
			continue
		}
		ed = append(ed, x)
	}
	d = must[[]byte](t)(e.Fill(d, ed))
	for _, f := range must[[]Field](t)(e.Fields(d)) {
		t.Logf("%+v", f)
		switch f.Type {
		case "text":
			if f.Value != "Åsa Lind" {
				t.Error("text not filled")
			}
		case "combo":
			if f.Selected != 2 {
				t.Error("combo not set")
			}
		case "check":
			if !f.Checked {
				t.Error("box not ticked")
			}
		}
	}
	dump(t, e, d, 0, "form")
}

func TestPageOps(t *testing.T) {
	e, d := newEngine(t), fixture(t, "contract.pdf")
	m := must[[]byte](t)
	d = m(e.MovePages(d, []int{5, 0}, 1))
	d = m(e.DeletePages(d, []int{5}))
	d = m(e.InsertBlank(d, 0, 300, 400))
	d = m(e.Import(d, fixture(t, "rot.pdf"), []int{1}, 2))
	d = m(e.Rotate(d, []int{1}, 90))
	p := must[[]Page](t)(e.Pages("x", d))
	if len(p) != 7 || p[0].W != 300 || p[1].Rotate != 90 || p[2].Rotate != 90 {
		t.Fatalf("%d %+v", len(p), p)
	}
	jpg, png := fixture(t, "pic.jpg"), fixture(t, "pic.png")
	d = m(e.Merge([][]byte{d, m(e.ImagesToPDF([][]byte{jpg, png}))}))
	if p = must[[]Page](t)(e.Pages("y", d)); len(p) != 9 {
		t.Fatal(len(p))
	}
	if o := must[[]Outline](t)(e.Outline("z", fixture(t, "contract.pdf"))); len(o) != 2 || len(o[0].Kids) != 2 {
		t.Fatalf("%+v", o)
	}
	if l := must[[]Link](t)(e.Links("z", fixture(t, "contract.pdf"), 1)); len(l) != 1 || l[0].URI != "https://example.com" {
		t.Fatalf("%+v", l)
	}
}

// Only {bates} is filled with zeros, whatever the length asked for.
func TestNumbers(t *testing.T) {
	e, d := newEngine(t), fixture(t, "contract.pdf")
	d = must[[]byte](t)(e.Stamp(d, []int{0, 1}, TextStamp{Text: "[{page}/{pages}] ABC-{bates}.", Size: 9, Pos: "tr", Margin: 24, Start: 9, Digits: 6}))
	for i, want := range []string{"[9/10] ABC-000009.", "[10/10] ABC-000010."} {
		if s := strings.Join(must[Text](t)(e.Text("n", d, i)).Chars, ""); !strings.Contains(s, want) {
			t.Errorf("page %d has no %q", i+1, want)
		}
	}
}
