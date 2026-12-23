package server

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func (c *client) stowed() int {
	l, _ := filepath.Glob(filepath.Join(c.s.undoDir(), "*"))
	return len(l)
}

// Undo steps live on disk here, and everything must still come back exactly.
func TestUndoFromDisk(t *testing.T) {
	defer func(n int) { spareMemory = n }(spareMemory)
	spareMemory = 0
	c := start(t)
	raw, err := os.ReadFile("../../testdata/contract.pdf")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(c.dir, "a.pdf")
	os.WriteFile(path, raw, 0o600)
	v := c.ok("POST", "open", m{"Path": path})
	id := v["id"].(string)
	turn := func(v map[string]any) float64 { return v["pages"].([]any)[0].(m)["rotate"].(float64) }
	do := func(o m) map[string]any { return c.ok("POST", "doc/"+id+"/do", o) }
	first := turn(v)
	for i := 1; i <= 3; i++ {
		if v = do(m{"Op": "rotate", "Pages": []int{0}, "Deg": 90}); turn(v) == first {
			t.Fatal("the page did not turn", v["pages"].([]any)[0])
		}
	}
	last := turn(v)
	if n := c.stowed(); n != 3 {
		t.Error("want 3 steps on disk, got", n)
	}
	for range 3 {
		v = do(m{"Op": "undo"})
	}
	if turn(v) != first || v["dirty"] != false {
		t.Error("undo", turn(v), v["dirty"])
	}
	if b, err := c.s.doc(id).export(); err != nil || !bytes.Equal(b, raw) {
		t.Error("the original did not survive", len(b), err)
	}
	for range 3 {
		v = do(m{"Op": "redo"})
	}
	if turn(v) != last {
		t.Error("redo", turn(v), last)
	}
	c.ok("POST", "doc/"+id+"/save", m{"Path": path})
	v = do(m{"Op": "undo"})
	do(m{"Op": "rotate", "Pages": []int{0}, "Deg": 90}) // drops the redo step
	if b, _ := os.ReadFile(path); bytes.Equal(b, raw) {
		t.Error("not saved")
	}
	c.ok("DELETE", "doc/"+id, nil)
	if n := c.stowed(); n != 0 {
		t.Error("files left behind:", n)
	}
}

// Content of a locked document must not reach the disk in the clear.
func TestLockedStaysInMemory(t *testing.T) {
	defer func(n int) { spareMemory = n }(spareMemory)
	spareMemory = 0
	c := start(t)
	raw, _ := os.ReadFile("../../testdata/contract.pdf")
	path := filepath.Join(c.dir, "a.pdf")
	os.WriteFile(path, raw, 0o600)
	id := c.ok("POST", "open", m{"Path": path})["id"].(string)
	d := c.s.doc(id)
	d.cur.sec.User = "secret"
	for range 3 {
		c.ok("POST", "doc/"+id+"/do", m{"Op": "rotate", "Pages": []int{0}, "Deg": 90})
	}
	if n := c.stowed(); n != 0 {
		t.Error("steps on disk:", n)
	}
	c.ok("POST", "doc/"+id+"/do", m{"Op": "undo"})
}
