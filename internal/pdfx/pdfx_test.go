package pdfx

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func fixture(t testing.TB, n string) []byte {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", n))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func ok(t testing.TB) func([]byte, error) []byte {
	return func(b []byte, err error) []byte {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
}

// qpdf validates output with an independent implementation when available.
func qpdf(t testing.TB, b []byte, name string, args ...string) string {
	t.Helper()
	dir := os.Getenv("QUIRE_DUMP")
	if dir == "" {
		dir = t.TempDir()
	}
	f := filepath.Join(dir, name+".pdf")
	os.WriteFile(f, b, 0o644)
	if _, err := exec.LookPath("qpdf"); err != nil {
		return ""
	}
	out, err := exec.Command("qpdf", append(append([]string{}, args...), f)...).CombinedOutput()
	if err != nil {
		t.Fatalf("qpdf %v: %s", args, out)
	}
	return string(out)
}

func samples() []Annot {
	one := 3
	q := []float64{72, 700, 300, 700, 72, 686, 300, 686}
	r := func(x, y, w, h float64) []float64 { return []float64{x, y, x + w, y + h} }
	return []Annot{
		{ID: "1", Type: "highlight", Color: "#ffd54a", Opacity: 0.9, Quads: [][]float64{q}, Note: "Überprüfen (bitte)"},
		{ID: "2", Type: "underline", Color: "#0a7d5a", Quads: [][]float64{{72, 680, 300, 680, 72, 666, 300, 666}}},
		{ID: "3", Type: "strike", Color: "#c02020", Quads: [][]float64{{72, 660, 300, 660, 72, 646, 300, 646}}},
		{ID: "4", Type: "squiggly", Color: "#c02020", Quads: [][]float64{{72, 640, 300, 640, 72, 626, 300, 626}}},
		{ID: "5", Type: "pen", Color: "#1144cc", Width: 3, Opacity: 0.5, Strokes: [][]float64{{320, 700, 340, 720, 360, 690, 400, 715}}},
		{ID: "6", Type: "pencil", Color: "#333333", Width: 2, Strokes: [][]float64{{420, 700, 440, 720}}, Outline: [][]float64{{420, 700, 440, 722, 442, 720, 422, 699}}},
		{ID: "7", Type: "marker", Color: "#66e08a", Width: 12, Strokes: [][]float64{{320, 670, 480, 672}}},
		{ID: "8", Type: "rect", Color: "#1144cc", Fill: "#e8eeff", Width: 2, Rect: r(320, 600, 80, 50), Dash: true},
		{ID: "9", Type: "ellipse", Color: "#aa3377", Width: 2, Rect: r(420, 600, 80, 50)},
		{ID: "10", Type: "line", Color: "#aa3377", Width: 3, Arrow: true, Points: []float64{320, 580, 480, 560}},
		{ID: "11", Type: "text", Color: "#222222", Size: 13, Family: "serif", Italic: true, Rect: r(320, 500, 180, 44), Text: "Žluťoučký kůň\nΑθήνα Москва", Lines: []string{"Žluťoučký kůň", "Αθήνα Москва"}, Fill: "#fff8d6"},
		{ID: "12", Type: "note", Color: "#ffd54a", Rect: r(520, 700, 20, 20), Note: "Look here"},
		{ID: "13", Type: "stamp", Color: "#c02020", Rect: r(320, 440, 160, 44), Text: "APPROVED", Rot: 0},
		{ID: "14", Type: "stamp", Color: "#c02020", Rect: r(500, 440, 44, 160), Text: "SIDEWAYS", Rot: 90, Opacity: 0.6},
		{ID: "15", Type: "mark", Kind: "check", Color: "#0a7d5a", Rect: r(320, 400, 24, 24)},
		{ID: "16", Type: "image", Asset: "pic", Rect: r(360, 370, 90, 60)},
		{ID: "17", Type: "image", Asset: "png", Rect: r(460, 370, 90, 60)},
		{ID: "18", Type: "link", URI: "https://example.com/a(b)", Rect: r(72, 600, 100, 14)},
		{ID: "19", Type: "link", Target: &one, Rect: r(72, 580, 100, 14)},
		{ID: "20", Type: "redact", Rect: r(72, 560, 100, 14), Color: "#000000"},
	}
}

func TestAnnotsRoundTrip(t *testing.T) {
	as := samples()
	for i := range as {
		if err := as[i].Valid(6); err != nil {
			t.Fatal(err)
		}
	}
	out := ok(t)(SetAnnots(fixture(t, "contract.pdf"), as, map[string][]byte{"pic": fixture(t, "pic.jpg"), "png": fixture(t, "pic.png")}))
	qpdf(t, out, "annots", "--check")
	n := 0
	rest, got, assets, err := TakeAnnots(out, func() string { n++; return "n" + strconv.Itoa(n) })
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(as) || len(assets) != 2 {
		t.Fatalf("got %d annotations, %d assets", len(got), len(assets))
	}
	for i := range got {
		w, g := as[i], got[i]
		g.ID, g.Asset, w.Asset = w.ID, "", ""
		if !reflect.DeepEqual(w, g) {
			t.Errorf("changed:\n%+v\n%+v", w, g)
		}
	}
	_, again, _, _ := TakeAnnots(rest, func() string { return "x" })
	if len(again) != 0 {
		t.Error("annotations left behind")
	}
}

func TestEncrypt(t *testing.T) {
	b := ok(t)(Encrypt(fixture(t, "contract.pdf"), Security{User: "open", Owner: "own", Print: true}))
	s := qpdf(t, b, "enc", "--show-encryption", "--password=open")
	if s != "" && (!strings.Contains(s, "extract for any purpose: not allowed") || !strings.Contains(s, "print high resolution: allowed") || !strings.Contains(s, "AESv3") || !strings.Contains(s, "modify annotations: not allowed")) {
		t.Fatal(s)
	}
	qpdf(t, b, "enc", "--check", "--password=own")
	b = ok(t)(Encrypt(fixture(t, "form.pdf"), Security{Owner: "own", Annot: true}))
	s = qpdf(t, b, "enc2", "--show-encryption")
	if s != "" && !strings.Contains(s, "modify forms: allowed") {
		t.Fatal(s)
	}
}

func TestStructure(t *testing.T) {
	b := fixture(t, "contract.pdf")
	b = ok(t)(SetInfo(b, Info{Title: "Naïve (plan)", Author: "A"}))
	if in, _ := ReadInfo(b); in.Title != "Naïve (plan)" || in.Author != "A" {
		t.Fatalf("%+v", in)
	}
	b = ok(t)(SetOutline(b, []Bookmark{{Title: "Ünë", Page: 3, Kids: []Bookmark{{Title: "k", Page: 0}}}, {Title: "Z", Page: 1}}))
	b = ok(t)(AddField(b, NewField{Page: 0, Type: "text", Name: "who", Rect: [4]float64{72, 60, 200, 80}}))
	b = ok(t)(AddField(b, NewField{Page: 0, Type: "combo", Name: "what", Options: []string{"a", "b"}, Rect: [4]float64{72, 90, 200, 110}}))
	b = ok(t)(AddField(b, NewField{Page: 0, Type: "check", Name: "ok", Rect: [4]float64{220, 90, 236, 106}}))
	if _, err := AddField(b, NewField{Page: 0, Type: "check", Name: "ok", Rect: [4]float64{220, 90, 236, 106}}); err == nil {
		t.Error("duplicate field accepted")
	}
	qpdf(t, b, "struct", "--check")
	b = ok(t)(RemoveWidget(b, 0, 1))
	c, n, err := Compress(b, 300, 60)
	if err != nil || n == 0 || len(c) >= len(b) {
		t.Fatal(n, err, len(b), len(c))
	}
	qpdf(t, c, "small", "--check")
	c = ok(t)(Sanitize(c))
	if in, _ := ReadInfo(c); in.Title != "" {
		t.Error("title survived")
	}
	qpdf(t, c, "clean", "--check")
}
