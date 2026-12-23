package sign

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"quire/internal/pdfx"
)

func TestSignVerify(t *testing.T) {
	read := func(n string) []byte {
		b, err := os.ReadFile(filepath.Join("..", "..", "testdata", n))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	s := Store{Dir: t.TempDir()}
	id, err := s.Create("Åsa Lind", "asa@example.com", "Northwind", "secret1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Sign(read("contract.pdf"), Request{ID: id.ID, Password: "nope"}); err != ErrPassword {
		t.Fatal("wrong password:", err)
	}
	locked, err := pdfx.Encrypt(read("contract.pdf"), pdfx.Security{User: "pw", Owner: "own"})
	if err != nil {
		t.Fatal(err)
	}
	rewritten, err := pdfx.SetInfo(read("contract.pdf"), pdfx.Info{Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		data []byte
		pw   string
	}{"plain": {read("contract.pdf"), ""}, "form": {read("form.pdf"), ""}, "rewritten": {rewritten, ""}, "locked": {locked, "pw"}} {
		t.Run(name, func(t *testing.T) {
			r := Request{ID: id.ID, Password: "secret1", DocPassword: c.pw, Reason: "I approve", Page: 0, Rect: [4]float64{72, 60, 260, 120}, Image: read("pic.png")}
			one, err := s.Sign(c.data, r)
			if err != nil {
				t.Fatal(err)
			}
			r.Image = nil
			two, err := s.Sign(one, r)
			if err != nil {
				t.Fatal(err)
			}
			if d := os.Getenv("QUIRE_DUMP"); d != "" {
				os.WriteFile(filepath.Join(d, "signed-"+name+".pdf"), two, 0o644)
			}
			st, err := s.Verify(two, c.pw)
			if err != nil || len(st) != 2 || !st[0].Valid || !st[1].Valid || !st[1].Covers || !st[0].Own || !st[0].Trusted {
				t.Fatalf("%v %+v", err, st)
			}
			bad := bytes.Replace(two, []byte("/MediaBox"), []byte("/MediaBoy"), 1)
			if bytes.Equal(bad, two) {
				return
			}
			if st, err := s.Verify(bad, c.pw); err == nil && len(st) > 0 && st[0].Valid {
				t.Error("tampering not detected")
			}
		})
	}
}
