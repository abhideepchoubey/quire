// Package engine wraps PDFium (compiled to WebAssembly, so no cgo and no
// system libraries) behind the small set of operations the editor needs.
//
// Every edit is a pure function from PDF bytes to PDF bytes. The caller keeps
// the old bytes around, which is what makes undo trivial and reliable.
package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	pdfium "github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

// ErrPassword is returned when a document needs a password we do not have.
var ErrPassword = errors.New("password required")

// Engine owns a pool of PDFium instances.
type Engine struct {
	pool      pdfium.Pool
	renderers chan *renderer
	editors   chan struct{}
	idle      *time.Timer
}

// renderer keeps its last document open so that scrolling through a file does
// not re-parse it for every page.
type renderer struct {
	inst pdfium.Pdfium
	key  string
	doc  references.FPDF_DOCUMENT
	open bool
}

const (
	renderWorkers = 3
	editWorkers   = 2
	idleAfter     = 8 * time.Second
)

// New starts the engine. Compiled machine code is cached in cacheDir so only
// the very first launch pays for compilation.
func New(cacheDir string) (*Engine, error) {
	rc := wazero.NewRuntimeConfig().WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling)
	if cacheDir != "" {
		dir := filepath.Join(cacheDir, "wasm")
		if err := os.MkdirAll(dir, 0o700); err == nil {
			if c, err := wazero.NewCompilationCacheWithDir(dir); err == nil {
				rc = rc.WithCompilationCache(c)
			}
		}
	}
	pool, err := webassembly.Init(webassembly.Config{
		Context: context.Background(),
		MinIdle: 0, MaxIdle: 1, MaxTotal: renderWorkers + editWorkers + 1,
		// PDFium only ever sees bytes we hand it; give it no file system.
		FSConfig:      wazero.NewFSConfig(),
		RuntimeConfig: rc,
		Stdout:        io.Discard, Stderr: io.Discard,
	})
	if err != nil {
		return nil, fmt.Errorf("start PDF engine: %w", err)
	}
	e := &Engine{pool: pool, renderers: make(chan *renderer, renderWorkers), editors: make(chan struct{}, editWorkers)}
	for i := 0; i < renderWorkers; i++ {
		e.renderers <- &renderer{}
	}
	e.idle = time.AfterFunc(idleAfter, e.Trim)
	return e, nil
}

// Trim gives memory back to the system. Workers start again when needed, which
// takes a few milliseconds.
func (e *Engine) Trim() {
	for range renderWorkers {
		select {
		case r := <-e.renderers:
			r.stop(true)
			e.renderers <- r
		default: // busy; the next quiet moment gets it
		}
	}
	go debug.FreeOSMemory()
}

// stop ends the instance. Only a healthy one can close its document, which
// also lets go of the file content.
func (r *renderer) stop(healthy bool) {
	if r.inst != nil {
		func() {
			defer func() { _ = recover() }()
			if healthy {
				r.inst.Close()
			} else {
				r.inst.Kill()
			}
		}()
	}
	*r = renderer{}
}

// Close shuts the engine down.
func (e *Engine) Close() { e.pool.Close() }

func openErr(err error) error {
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "password") {
		return ErrPassword
	}
	return err
}

func guard(err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("PDF engine fault: %v", r)
	}
}

// view runs fn against a cached open copy of the document.
func (e *Engine) view(key string, data []byte, fn func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error) (err error) {
	r := <-e.renderers
	defer func() { e.renderers <- r; e.idle.Reset(idleAfter) }()
	healthy := false
	defer func() {
		if !healthy && r.inst != nil { // a trapped instance is not reusable
			r.stop(false)
		}
	}()
	defer guard(&err)
	if r.inst == nil {
		if r.inst, err = e.pool.GetInstance(0); err != nil {
			return err
		}
	}
	if !r.open || r.key != key {
		if r.open {
			r.inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: r.doc})
			r.open = false
		}
		d, err := r.inst.OpenDocument(&requests.OpenDocument{FileReader: bytes.NewReader(data), FileReaderSize: int64(len(data))})
		if err != nil {
			return openErr(err)
		}
		r.doc, r.key, r.open = d.Document, key, true
	}
	if err = fn(r.inst, r.doc); err != nil {
		return err
	}
	healthy = true
	return nil
}

// with opens the document on a throw-away instance.
func (e *Engine) with(data []byte, password string, fn func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error) (err error) {
	e.editors <- struct{}{}
	defer func() { <-e.editors; e.idle.Reset(idleAfter) }()
	inst, err := e.pool.GetInstance(0)
	if err != nil {
		return err
	}
	defer func() { defer func() { _ = recover() }(); inst.Close() }()
	defer guard(&err)
	var doc references.FPDF_DOCUMENT
	if data == nil {
		d, err := inst.FPDF_CreateNewDocument(&requests.FPDF_CreateNewDocument{})
		if err != nil {
			return err
		}
		doc = d.Document
	} else {
		req := &requests.OpenDocument{FileReader: bytes.NewReader(data), FileReaderSize: int64(len(data))}
		if password != "" {
			req.Password = &password
		}
		d, err := inst.OpenDocument(req)
		if err != nil {
			return openErr(err)
		}
		doc = d.Document
	}
	return fn(inst, doc)
}

// Edit applies fn and returns the re-serialised document.
func (e *Engine) edit(data []byte, fn func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error) ([]byte, error) {
	var out []byte
	err := e.with(data, "", func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		if err := fn(p, doc); err != nil {
			return err
		}
		var err error
		out, err = save(p, doc, 0)
		return err
	})
	return out, err
}

func save(p pdfium.Pdfium, doc references.FPDF_DOCUMENT, flags requests.SaveFlags) ([]byte, error) {
	var buf bytes.Buffer
	if _, err := p.FPDF_SaveAsCopy(&requests.FPDF_SaveAsCopy{Document: doc, Flags: flags, FileWriter: &buf}); err != nil {
		return nil, fmt.Errorf("serialise document: %w", err)
	}
	return buf.Bytes(), nil
}

// Access describes how a protected document was opened.
type Access struct {
	Encrypted bool
	Owner     bool   // full rights: owner password supplied, or no restrictions
	Perms     uint32 // raw permission bits in force
	UserPerms uint32 // what someone without the owner password may do
}

// Open decrypts data when necessary and returns plain bytes.
func (e *Engine) Open(data []byte, password string) (plain []byte, acc Access, err error) {
	err = e.with(data, password, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		plain = data
		rev, err := p.FPDF_GetSecurityHandlerRevision(&requests.FPDF_GetSecurityHandlerRevision{Document: doc})
		if err != nil || rev.SecurityHandlerRevision < 0 {
			acc = Access{Owner: true, Perms: 0xFFFFFFFF}
			return nil
		}
		perm, err := p.FPDF_GetDocPermissions(&requests.FPDF_GetDocPermissions{Document: doc})
		if err != nil {
			return err
		}
		const all = 0xF3C // every permission bit that means something
		acc = Access{Encrypted: true, Perms: perm.DocPermissions, Owner: perm.DocPermissions&all == all}
		acc.UserPerms = acc.Perms
		if u, err := p.FPDF_GetDocUserPermissions(&requests.FPDF_GetDocUserPermissions{Document: doc}); err == nil {
			acc.UserPerms = u.DocUserPermissions
		}
		plain, err = save(p, doc, requests.SaveFlagRemoveSecurity)
		return err
	})
	return
}

// Page describes a page in its own (unrotated) user space.
type Page struct {
	Box    [4]float64 `json:"box"` // x0 y0 x1 y1 of the visible area
	Rotate int        `json:"rotate"`
	W      float64    `json:"w"` // displayed size, after rotation
	H      float64    `json:"h"`
}

func pageAt(doc references.FPDF_DOCUMENT, i int) requests.Page {
	return requests.Page{ByIndex: &requests.PageByIndex{Document: doc, Index: i}}
}

// Pages lists page geometry.
func (e *Engine) Pages(key string, data []byte) (out []Page, err error) {
	err = e.view(key, data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		n, err := p.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc})
		if err != nil {
			return err
		}
		out = make([]Page, 0, n.PageCount)
		for i := 0; i < n.PageCount; i++ {
			pg, err := pageInfo(p, doc, i)
			if err != nil {
				return err
			}
			out = append(out, pg)
		}
		return nil
	})
	return
}

func pageInfo(p pdfium.Pdfium, doc references.FPDF_DOCUMENT, i int) (Page, error) {
	pr := pageAt(doc, i)
	bb, err := p.FPDF_GetPageBoundingBox(&requests.FPDF_GetPageBoundingBox{Page: pr})
	if err != nil {
		return Page{}, fmt.Errorf("page %d: %w", i+1, err)
	}
	rot, err := p.FPDFPage_GetRotation(&requests.FPDFPage_GetRotation{Page: pr})
	if err != nil {
		return Page{}, err
	}
	r := bb.Rect
	pg := Page{Box: [4]float64{float64(r.Left), float64(r.Bottom), float64(r.Right), float64(r.Top)}, Rotate: int(rot.PageRotation) * 90}
	pg.W, pg.H = pg.Box[2]-pg.Box[0], pg.Box[3]-pg.Box[1]
	if pg.Rotate%180 != 0 {
		pg.W, pg.H = pg.H, pg.W
	}
	return pg, nil
}

// Render draws a page to PNG at the given pixel width.
func (e *Engine) Render(key string, data []byte, page, width int) ([]byte, error) {
	var buf bytes.Buffer
	err := e.view(key, data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		img, err := p.RenderPageInPixels(&requests.RenderPageInPixels{
			Page: pageAt(doc, page), Width: width, RenderForm: true, Document: &doc,
			RenderFlags: enums.FPDF_RENDER_FLAG_ANNOT,
		})
		if err != nil {
			return err
		}
		defer img.CleanupFunc()
		return (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, img.Result.RenderedImage)
	})
	return buf.Bytes(), err
}

// Text is a page's characters with one box each, in user space.
type Text struct {
	Chars []string  `json:"chars"`
	Boxes []float64 `json:"boxes"` // 4 per char: x0 y0 x1 y1
}

// Text extracts characters in reading order.
func (e *Engine) Text(key string, data []byte, page int) (t Text, err error) {
	err = e.view(key, data, func(p pdfium.Pdfium, doc references.FPDF_DOCUMENT) error {
		var err error
		t, err = pageText(p, doc, page)
		return err
	})
	return
}

func pageText(p pdfium.Pdfium, doc references.FPDF_DOCUMENT, page int) (Text, error) {
	t := Text{Chars: []string{}, Boxes: []float64{}}
	tp, err := p.FPDFText_LoadPage(&requests.FPDFText_LoadPage{Page: pageAt(doc, page)})
	if err != nil {
		return t, err
	}
	defer p.FPDFText_ClosePage(&requests.FPDFText_ClosePage{TextPage: tp.TextPage})
	n, err := p.FPDFText_CountChars(&requests.FPDFText_CountChars{TextPage: tp.TextPage})
	if err != nil {
		return t, err
	}
	for i := 0; i < n.Count; i++ {
		u, err := p.FPDFText_GetUnicode(&requests.FPDFText_GetUnicode{TextPage: tp.TextPage, Index: i})
		if err != nil {
			continue
		}
		c := rune(u.Unicode)
		if c == 0 || c == 0xFFFE || c == 2 {
			c = '-' // PDFium marks soft line-end hyphens this way
			if u.Unicode == 0 {
				continue
			}
		}
		var b [4]float64
		if r, err := p.FPDFText_GetLooseCharBox(&requests.FPDFText_GetLooseCharBox{TextPage: tp.TextPage, Index: i}); err == nil {
			b = [4]float64{float64(r.Rect.Left), float64(r.Rect.Bottom), float64(r.Rect.Right), float64(r.Rect.Top)}
			if b[1] > b[3] {
				b[1], b[3] = b[3], b[1]
			}
		}
		t.Chars = append(t.Chars, string(c))
		for _, v := range b {
			t.Boxes = append(t.Boxes, round2(v))
		}
	}
	return t, nil
}

func round2(v float64) float64 {
	if v < 0 {
		return float64(int(v*100-0.5)) / 100
	}
	return float64(int(v*100+0.5)) / 100
}

// Link is an existing clickable region.
type Link struct {
	Rect [4]float64 `json:"rect"`
	URI  string     `json:"uri,omitempty"`
	Page int        `json:"page"` // -1 when the target is a URI
}

// Outline is a bookmark tree.
type Outline struct {
	Title string    `json:"title"`
	Page  int       `json:"page"` // 0-based, -1 when it has no page target
	Kids  []Outline `json:"kids"`
}
