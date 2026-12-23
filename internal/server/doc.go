package server

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"quire/internal/engine"
	"quire/internal/pdfx"
	"quire/internal/sign"
)

var seq atomic.Int64

func newID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// base is one immutable revision of the page content.
type base struct {
	data    *blob
	rev     int64
	pages   []engine.Page
	outline []engine.Outline
	fields  []engine.Field
	mu      sync.Mutex
	text    map[int]engine.Text
}

func (b *base) key() string { return fmt.Sprint("r", b.rev) }

// state is one step in the undo history.
type state struct {
	base   *base
	annots []pdfx.Annot
	sec    pdfx.Security
	seq    int64
	label  string
}

type doc struct {
	mu       sync.Mutex
	id       string
	path     string // "" until saved
	name     string
	orig     *blob  // the file as last read or written
	password string // opens orig
	origSeq  int64  // state that orig represents
	savedSeq int64
	acc      engine.Access
	cur      state
	undo     []state
	redo     []state
	assets   map[string][]byte
	sigs     []sign.Status
	recovery int64 // last state written to the recovery folder
}

func (s *Server) newBase(data []byte) (*base, error) {
	b := &base{data: newBlob(data), rev: seq.Add(1), text: map[int]engine.Text{}}
	var err error
	if b.pages, err = s.eng.Pages(b.key(), data); err != nil {
		return nil, err
	}
	if len(b.pages) == 0 {
		return nil, errors.New("this document has no pages")
	}
	if b.outline, err = s.eng.Outline(b.key(), data); err != nil {
		return nil, err
	}
	b.fields, err = s.eng.Fields(data)
	return b, err
}

// load reads bytes into the document, replacing whatever it held.
func (s *Server) load(d *doc, data []byte, password string) error {
	if !bytes.Contains(data[:min(len(data), 2048)], []byte("%PDF-")) {
		return errors.New("this is not a PDF file")
	}
	plain, acc, err := s.eng.Open(data, password)
	if err != nil {
		return err
	}
	needsPw := false
	if acc.Encrypted && password != "" {
		_, _, e := s.eng.Open(data, "")
		needsPw = errors.Is(e, engine.ErrPassword)
	}
	rest, annots, assets := plain, []pdfx.Annot{}, map[string][]byte{}
	if acc.Owner {
		if r, a, as, err := pdfx.TakeAnnots(plain, newID); err == nil {
			rest, annots, assets = r, a, as
		} // otherwise existing markup simply stays baked in
	}
	b, err := s.newBase(rest)
	if err != nil {
		return err
	}
	sec := pdfx.Security{}
	if acc.Encrypted {
		if needsPw {
			sec.User = password
		}
		if acc.Owner {
			sec.Owner = password
		}
		p := acc.UserPerms
		sec.Print, sec.Copy, sec.Edit, sec.Annot = p&(1<<2) != 0, p&(1<<4) != 0, p&(1<<3) != 0, p&(1<<5) != 0
	}
	sigs, err := s.ids.Verify(data, password)
	if err != nil {
		sigs = []sign.Status{{Name: "Unreadable signature", Problems: []string{err.Error()}}}
	}
	n := seq.Add(1)
	before := d.blobs()
	orig := b.data // most files need no second copy
	if len(rest) != len(data) || &rest[0] != &data[0] {
		orig = newBlob(data)
	}
	d.orig, d.password, d.acc, d.assets, d.sigs = orig, password, acc, assets, sigs
	d.cur = state{base: b, annots: annots, sec: sec, seq: n}
	d.origSeq, d.savedSeq, d.recovery = n, n, n
	d.undo, d.redo = nil, nil
	s.settle(d, before)
	return nil
}

func (s *Server) push(d *doc, n state) {
	before := d.blobs()
	n.seq = seq.Add(1)
	d.undo = append(d.undo, d.cur)
	d.cur, d.redo = n, nil
	s.settle(d, before)
}

var errLost = errors.New("this step could not be read back from disk")

func (d *doc) dirty() bool { return d.cur.seq != d.savedSeq }

// export serialises the current state. An untouched document comes back byte
// for byte, which keeps existing signatures valid.
func (d *doc) export() ([]byte, error) {
	if d.cur.seq == d.origSeq {
		if b := d.orig.bytes(); b != nil {
			return b, nil
		}
		return nil, errLost
	}
	b, err := pdfx.SetAnnots(d.cur.base.data.bytes(), d.cur.annots, d.assets)
	if err != nil {
		return nil, err
	}
	return pdfx.Encrypt(b, d.cur.sec)
}

func (d *doc) openPassword() string {
	if d.cur.seq == d.origSeq {
		return d.password
	}
	if d.cur.sec.User != "" {
		return d.cur.sec.User
	}
	return ""
}

func (s *Server) save(d *doc, path string) error {
	b, err := d.export()
	if err != nil {
		return err
	}
	if err := writeFile(path, b); err != nil {
		return err
	}
	d.path, d.name = path, filepath.Base(path)
	before := d.blobs()
	if d.cur.seq != d.origSeq {
		d.orig, d.password = newBlob(b), d.openPassword()
	}
	if d.cur.seq != d.origSeq && len(d.sigs) > 0 {
		if st, err := s.ids.Verify(b, d.password); err == nil {
			d.sigs = st
		}
	}
	d.origSeq, d.savedSeq = d.cur.seq, d.cur.seq
	s.settle(d, before)
	s.dropRecovery(d)
	s.remember(d)
	return nil
}

// writeFile replaces a file atomically, following symlinks and keeping mode.
func writeFile(path string, b []byte) error {
	if r, err := filepath.EvalSymlinks(path); err == nil {
		path = r
	}
	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		if st.IsDir() {
			return errors.New("that is a folder")
		}
		mode = st.Mode().Perm()
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".quire-*")
	if err != nil {
		return fmt.Errorf("cannot write here: %w", err)
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if e := f.Sync(); err == nil {
		err = e
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Chmod(f.Name(), mode)
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	return err
}

type secView struct {
	Locked     bool `json:"locked"`
	NeedsOpen  bool `json:"needsOpen"`
	Restricted bool `json:"restricted"` // we lack the permissions password
	Print      bool `json:"print"`
	Copy       bool `json:"copy"`
	Edit       bool `json:"edit"`
	Annot      bool `json:"annot"`
}

type view struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	Path      string           `json:"path"`
	Rev       int64            `json:"rev"`
	Seq       int64            `json:"seq"`
	Dirty     bool             `json:"dirty"`
	Undo      string           `json:"undo"`
	Redo      string           `json:"redo"`
	Pages     []engine.Page    `json:"pages"`
	Annots    []pdfx.Annot     `json:"annots"`
	Outline   []engine.Outline `json:"outline"`
	Fields    []engine.Field   `json:"fields"`
	Security  secView          `json:"security"`
	Sigs      []sign.Status    `json:"signatures"`
	SigsStale bool             `json:"sigsStale"` // edited since signing
	Size      int              `json:"size"`
	Message   string           `json:"message,omitempty"`
}

func (d *doc) view() view {
	c := &d.cur
	v := view{ID: d.id, Name: d.name, Path: filepath.ToSlash(d.path), Rev: c.base.rev, Seq: c.seq, Dirty: d.dirty(), Pages: c.base.pages,
		Annots: c.annots, Outline: c.base.outline, Fields: c.base.fields, Sigs: d.sigs, SigsStale: len(d.sigs) > 0 && c.seq != d.origSeq, Size: d.orig.size}
	if n := len(d.undo); n > 0 {
		v.Undo = c.label
	}
	if n := len(d.redo); n > 0 {
		v.Redo = d.redo[n-1].label
	}
	s := c.sec
	v.Security = secView{Locked: s.User != "" || s.Owner != "" || !d.acc.Owner, NeedsOpen: s.User != "", Restricted: !d.acc.Owner,
		Print: s.Print, Copy: s.Copy, Edit: s.Edit, Annot: s.Annot}
	if !v.Security.Locked {
		v.Security.Print, v.Security.Copy, v.Security.Edit, v.Security.Annot = true, true, true, true
	}
	return v
}

func (s *Server) pageText(b *base, i int) (engine.Text, error) {
	b.mu.Lock()
	t, ok := b.text[i]
	b.mu.Unlock()
	if ok {
		return t, nil
	}
	t, err := s.eng.Text(b.key(), b.data.bytes(), i)
	if err == nil {
		b.mu.Lock()
		b.text[i] = t
		b.mu.Unlock()
	}
	return t, err
}
