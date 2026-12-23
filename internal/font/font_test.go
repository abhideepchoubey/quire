package font

import "testing"

func TestSubset(t *testing.T) {
	f := Get(Sans, false, false)
	s := f.Subset("Héllo Привет")
	if len(s) > len(f.Data)/2 {
		t.Fatalf("subset too big: %d of %d", len(s), len(f.Data))
	}
	g, err := Parse("x", s)
	if err != nil {
		t.Fatal(err)
	}
	if g.Glyph('é') == 0 || g.Glyph('é') != f.Glyph('é') || g.Width("Hél", 10) != f.Width("Hél", 10) {
		t.Fatal("glyph ids or widths changed")
	}
	if !f.Covers("Ωmega – “ok”") || f.Covers("हिन्दी") {
		t.Fatal("coverage")
	}
}
