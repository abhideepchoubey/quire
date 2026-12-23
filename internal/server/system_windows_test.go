package server

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPrintToFile(t *testing.T) {
	const name = "Microsoft Print to PDF"
	l, _ := listPrinters()
	t.Log(l)
	found := false
	for _, p := range l {
		found = found || p.Name == name
	}
	if !found {
		t.Skip("no " + name)
	}
	c := start(t)
	pdf, err := os.ReadFile("../../testdata/contract.pdf")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(c.dir, "out.pdf")
	if err := c.s.printGDI(pdf, "Contract", name, out, 1, false); err != nil {
		t.Fatal(err)
	}
	var b []byte
	for range 100 { // the spooler writes on its own time
		if b, _ = os.ReadFile(out); len(b) > 50000 && bytes.Contains(b[len(b)-64:], []byte("%%EOF")) {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	pages, err := c.s.eng.Pages("printed", b)
	if err != nil || len(pages) != 6 {
		t.Fatal(len(b), len(pages), err)
	}
}
