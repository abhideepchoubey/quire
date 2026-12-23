package server

import (
	"os"
	"path/filepath"
	"strconv"
	"sync"
)

// spareMemory is how much an open document may hold in memory besides what is
// on screen: undo steps and the file as last saved.
var spareMemory = 32 << 20

const (
	// undoLimit bounds all undo steps of a document, wherever they are.
	undoLimit = 1 << 30
	undoSteps = 200
)

// blob is file content that can move to disk while nobody looks at it.
type blob struct {
	mu   sync.Mutex
	mem  []byte
	file string
	size int
}

func newBlob(b []byte) *blob { return &blob{mem: b, size: len(b)} }

// bytes returns the content, or nil if it was put away and is lost.
func (b *blob) bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.mem != nil {
		return b.mem
	}
	d, _ := os.ReadFile(b.file)
	if len(d) != b.size {
		return nil
	}
	return d
}

// load brings the content back into memory and reports whether that worked.
func (b *blob) load() bool {
	d := b.bytes()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.mem = d
	return d != nil
}

// stow moves the content to a file in dir. It stays in memory if that fails.
func (b *blob) stow(dir string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.file == "" {
		if os.MkdirAll(dir, 0o700) != nil {
			return false
		}
		f, err := os.CreateTemp(dir, "step-*") // readable by the user alone
		if err != nil {
			return false
		}
		_, err = f.Write(b.mem)
		if e := f.Close(); err != nil || e != nil {
			os.Remove(f.Name())
			return false
		}
		b.file = f.Name()
	}
	b.mem = nil
	return true
}

func (b *blob) drop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.file != "" {
		os.Remove(b.file)
		b.file = ""
	}
}

func (s *Server) undoDir() string {
	return filepath.Join(s.dirs.Cache, "undo", strconv.Itoa(os.Getpid()))
}

// sweep removes undo files that a crashed copy left behind.
func (s *Server) sweep() {
	l, _ := os.ReadDir(filepath.Dir(s.undoDir()))
	for _, e := range l {
		if pid, err := strconv.Atoi(e.Name()); err == nil && (pid == os.Getpid() || !ours(pid)) {
			os.RemoveAll(filepath.Join(filepath.Dir(s.undoDir()), e.Name()))
		}
	}
}

// Close removes temporary files. Nothing may use the server afterwards.
func (s *Server) Close() { os.RemoveAll(s.undoDir()) }

// blobs lists what the document holds, most useful first.
func (d *doc) blobs() (out []*blob) {
	seen := map[*blob]bool{}
	add := func(b *blob) {
		if b != nil && !seen[b] {
			seen[b] = true
			out = append(out, b)
		}
	}
	if d.cur.base != nil {
		add(d.cur.base.data)
	}
	for i, j := len(d.undo)-1, len(d.redo)-1; i >= 0 || j >= 0; i, j = i-1, j-1 {
		if i >= 0 {
			add(d.undo[i].base.data)
		}
		if j >= 0 {
			add(d.redo[j].base.data)
		}
	}
	add(d.orig)
	return
}

// settle keeps the document light: old undo steps go, big ones move to disk,
// and what nothing refers to any more is deleted. before is blobs() from
// before the change.
func (s *Server) settle(d *doc, before []*blob) {
	seen, total := map[*blob]bool{}, 0
	for i := len(d.undo) - 1; i >= 0; i-- {
		if b := d.undo[i].base.data; !seen[b] {
			seen[b] = true
			total += b.size
		}
		if (total > undoLimit && i < len(d.undo)-1) || len(d.undo)-i > undoSteps {
			d.undo = append([]state(nil), d.undo[i+1:]...)
			break
		}
	}
	now := d.blobs()
	keep := map[*blob]bool{}
	for _, b := range now {
		keep[b] = true
	}
	for _, b := range before {
		if !keep[b] {
			b.drop()
		}
	}
	// The content of a locked document never goes to disk in the clear.
	secret := d.password != "" || d.cur.sec.User != ""
	for _, l := range [][]state{d.undo, d.redo} {
		for _, x := range l {
			secret = secret || x.sec.User != ""
		}
	}
	spare, moved := 0, false
	for i, b := range now {
		if i == 0 || secret {
			continue
		}
		b.mu.Lock()
		in := b.mem != nil
		b.mu.Unlock()
		if !in {
			continue
		}
		if spare+b.size > spareMemory && b.stow(s.undoDir()) {
			moved = true
			continue
		}
		spare += b.size
	}
	if moved || len(before) > len(now) {
		s.eng.Trim()
	}
}
