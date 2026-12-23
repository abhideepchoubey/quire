// Package server exposes the editor to its own window over loopback HTTP.
package server

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"quire/internal/engine"
	"quire/internal/font"
	"quire/internal/ocr"
	"quire/internal/sign"
	"quire/internal/window"
)

// Dirs are the places the app keeps its data.
type Dirs struct{ Config, Data, Cache, State string }

// Host is what the surrounding window can do. Any field may be nil.
type Host struct {
	OpenDialog func(title string, images, multiple bool) ([]string, error)
	SaveDialog func(title, name string) (string, error)
	Quit       func()
	FullScreen func(on bool)
}

// Server holds open documents.
type Server struct {
	Host    Host
	Version string
	eng     *engine.Engine
	ids     sign.Store
	dirs    Dirs
	web     fs.FS

	mu      sync.Mutex
	docs    map[string]*doc
	blobs   map[string][]byte
	ticket  string // one-time login
	token   string
	addr    string
	cookie  string
	clients int
	lastBye time.Time
	seen    bool
	startup []string
	prefMu  sync.Mutex
}

// New prepares a server. open lists files to show at start.
func New(eng *engine.Engine, dirs Dirs, web fs.FS, open []string) *Server {
	s := &Server{eng: eng, ids: sign.Store{Dir: filepath.Join(dirs.Data, "identities")}, dirs: dirs, web: web,
		docs: map[string]*doc{}, blobs: map[string][]byte{}, ticket: newID() + newID(), token: newID() + newID(), startup: open}
	s.sweep()
	return s
}

// Queue adds files for the page to open when it next asks.
func (s *Server) Queue(files []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.startup = append(s.startup, files...)
}

// Listen starts serving on a random loopback port and returns the login URL.
func (s *Server) Listen() (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	s.addr = l.Addr().String()
	s.cookie = "quire" + strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	go func() {
		srv := &http.Server{Handler: s.routes(), ReadHeaderTimeout: 10 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
		if err := srv.Serve(l); err != nil {
			log.Print(err)
		}
	}()
	go s.autosave()
	return "http://" + s.addr + "/?ticket=" + s.ticket, nil
}

// Idle reports whether every window has been gone for a while.
func (s *Server) Idle(d time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seen && s.clients == 0 && time.Since(s.lastBye) > d
}

// Dirty reports whether any document has unsaved changes.
func (s *Server) Dirty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.docs {
		d.mu.Lock()
		x := d.dirty()
		d.mu.Unlock()
		if x {
			return true
		}
	}
	return false
}

func (s *Server) routes() http.Handler {
	m := http.NewServeMux()
	static := http.FileServerFS(s.web)
	m.Handle("GET /", static)
	m.HandleFunc("GET /fonts/ttf/{name}", func(w http.ResponseWriter, r *http.Request) {
		b, err := font.File(r.PathValue("name"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "font/ttf")
		w.Write(b)
	})
	api := func(p string, h func(r *http.Request) (any, error)) {
		m.HandleFunc(p, func(w http.ResponseWriter, r *http.Request) {
			v, err := h(r)
			reply(w, v, err)
		})
	}
	api("GET /api/start", func(r *http.Request) (any, error) {
		s.mu.Lock()
		open := s.startup
		for i := range open {
			open[i] = filepath.ToSlash(open[i])
		}
		s.startup = nil
		ids := []string{}
		for id := range s.docs {
			ids = append(ids, id)
		}
		s.mu.Unlock()
		sort.Strings(ids)
		home, _ := os.UserHomeDir()
		return map[string]any{"open": open, "docs": ids, "home": filepath.ToSlash(home), "version": s.Version, "prefs": s.prefs(), "recovery": s.recoverable(),
			"nativeDialogs": s.Host.OpenDialog != nil, "canQuit": s.Host.Quit != nil, "fullScreen": s.Host.FullScreen != nil}, nil
	})
	m.HandleFunc("GET /api/events", s.events)
	api("PUT /api/prefs", func(r *http.Request) (any, error) {
		var p map[string]any
		if err := body(r, &p); err != nil {
			return nil, err
		}
		return nil, s.updatePrefs(func(q map[string]any) {
			for k, v := range p {
				if k != "recent" {
					q[k] = v
				}
			}
		})
	})
	api("GET /api/files", func(r *http.Request) (any, error) { return listDir(r.FormValue("dir"), r.FormValue("images") != "") })
	api("POST /api/dialog", s.dialog)
	api("POST /api/quit", func(r *http.Request) (any, error) {
		if s.Host.Quit != nil {
			s.Close()
			s.Host.Quit()
		}
		return nil, nil
	})
	api("POST /api/fullscreen", func(r *http.Request) (any, error) {
		var q struct{ On bool }
		if err := body(r, &q); err != nil {
			return nil, err
		}
		if s.Host.FullScreen != nil {
			s.Host.FullScreen(q.On)
		}
		return nil, nil
	})
	api("POST /api/openurl", func(r *http.Request) (any, error) {
		var q struct{ URL string }
		if err := body(r, &q); err != nil {
			return nil, err
		}
		u, err := url.Parse(q.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "mailto") {
			return nil, errors.New("only web and mail links can be opened")
		}
		return nil, window.Open(u.String())
	})
	api("POST /api/blob", func(r *http.Request) (any, error) {
		var b []byte
		var err error
		if p := r.FormValue("path"); p != "" {
			b, err = readFile(p)
		} else {
			b, err = io.ReadAll(http.MaxBytesReader(nil, r.Body, 1<<30))
		}
		if err != nil {
			return nil, err
		}
		id := newID()
		s.mu.Lock()
		s.blobs[id] = b
		s.mu.Unlock()
		return map[string]string{"blob": id}, nil
	})
	api("POST /api/open", s.open)
	api("POST /api/create", s.create)
	api("GET /api/thumb", s.thumb)
	api("GET /api/printers", func(*http.Request) (any, error) { return printers(), nil })
	api("GET /api/ocr", func(*http.Request) (any, error) {
		l := ocr.Languages()
		return map[string]any{"installed": l != nil, "languages": l}, nil
	})
	api("GET /api/ids", func(*http.Request) (any, error) { return s.ids.List(), nil })
	api("POST /api/ids", func(r *http.Request) (any, error) {
		var q struct{ Name, Email, Org, Password, Blob string }
		if err := body(r, &q); err != nil {
			return nil, err
		}
		if q.Blob != "" {
			return s.ids.Import(s.takeBlob(q.Blob), q.Password)
		}
		return s.ids.Create(q.Name, q.Email, q.Org, q.Password)
	})
	api("DELETE /api/ids/{id}", func(r *http.Request) (any, error) { return nil, s.ids.Delete(r.PathValue("id")) })
	api("POST /api/recovery", s.recover)

	// Per-document routes hold the document lock for their whole duration.
	docAPI := func(p string, h func(r *http.Request, d *doc) (any, error)) {
		api(p, func(r *http.Request) (any, error) {
			d := s.doc(r.PathValue("id"))
			if d == nil {
				return nil, errors.New("that document is no longer open")
			}
			d.mu.Lock()
			defer d.mu.Unlock()
			return h(r, d)
		})
	}
	docAPI("GET /api/doc/{id}", func(r *http.Request, d *doc) (any, error) { return d.view(), nil })
	docAPI("DELETE /api/doc/{id}", func(r *http.Request, d *doc) (any, error) {
		s.dropRecovery(d)
		s.mu.Lock()
		delete(s.docs, d.id)
		s.mu.Unlock()
		for _, b := range d.blobs() {
			b.drop()
		}
		d.undo, d.redo = nil, nil
		s.eng.Trim()
		return nil, nil
	})
	docAPI("POST /api/doc/{id}/do", func(r *http.Request, d *doc) (any, error) {
		var o op
		if err := body(r, &o); err != nil {
			return nil, err
		}
		msg, err := s.do(r.Context(), d, o)
		if err != nil {
			return nil, err
		}
		v := d.view()
		v.Message = msg
		return v, nil
	})
	docAPI("POST /api/doc/{id}/unlock", func(r *http.Request, d *doc) (any, error) {
		var q struct{ Password string }
		if err := body(r, &q); err != nil {
			return nil, err
		}
		_, acc, err := s.eng.Open(d.orig.bytes(), q.Password)
		if errors.Is(err, engine.ErrPassword) || (err == nil && !acc.Owner) {
			return nil, errors.New("that is not the permissions password")
		}
		if err != nil {
			return nil, err
		}
		if err := s.load(d, d.orig.bytes(), q.Password); err != nil {
			return nil, err
		}
		return d.view(), nil
	})
	docAPI("POST /api/doc/{id}/save", func(r *http.Request, d *doc) (any, error) {
		var q struct{ Path string }
		if err := body(r, &q); err != nil {
			return nil, err
		}
		if q.Path == "" {
			q.Path = d.path
		}
		if q.Path == "" {
			return nil, errors.New("choose where to save")
		}
		if err := s.save(d, q.Path); err != nil {
			return nil, err
		}
		return d.view(), nil
	})
	docAPI("POST /api/doc/{id}/sign", func(r *http.Request, d *doc) (any, error) {
		var q signReq
		if err := body(r, &q); err != nil {
			return nil, err
		}
		if err := s.sign(d, q); err != nil {
			return nil, err
		}
		return d.view(), nil
	})
	docAPI("POST /api/doc/{id}/export", s.export)
	docAPI("POST /api/doc/{id}/print", s.print)
	docAPI("GET /api/doc/{id}/info", s.info)

	// Read-only page data works on an immutable revision, without the lock.
	pageAPI := func(p string, h func(r *http.Request, b *base, i int) (any, error)) {
		api(p, func(r *http.Request) (any, error) {
			b, i, err := s.page(r)
			if err != nil {
				return nil, err
			}
			return h(r, b, i)
		})
	}
	m.HandleFunc("GET /api/doc/{id}/page/{n}/image", func(w http.ResponseWriter, r *http.Request) {
		b, i, err := s.page(r)
		if err != nil {
			reply(w, nil, err)
			return
		}
		width, _ := strconv.Atoi(r.FormValue("w"))
		width = max(16, min(width, 6000))
		if h := float64(width) * b.pages[i].H / b.pages[i].W; h > 8000 {
			width = max(16, int(float64(width)*8000/h))
		}
		png, err := s.eng.Render(b.key(), b.data.bytes(), i, width)
		if err != nil {
			reply(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Write(png)
	})
	pageAPI("GET /api/doc/{id}/page/{n}/text", func(r *http.Request, b *base, i int) (any, error) { return s.pageText(b, i) })
	pageAPI("GET /api/doc/{id}/page/{n}/links", func(r *http.Request, b *base, i int) (any, error) { return s.eng.Links(b.key(), b.data.bytes(), i) })
	pageAPI("GET /api/doc/{id}/page/{n}/objects", func(r *http.Request, b *base, i int) (any, error) {
		return s.eng.Objects(b.key(), b.data.bytes(), i)
	})
	api("GET /api/doc/{id}/search", s.search)
	m.HandleFunc("GET /api/doc/{id}/asset/{asset}", func(w http.ResponseWriter, r *http.Request) {
		var b []byte
		if d := s.doc(r.PathValue("id")); d != nil {
			d.mu.Lock()
			b = d.assets[r.PathValue("asset")]
			d.mu.Unlock()
		}
		if b == nil {
			b = s.peekBlob(r.PathValue("asset"))
		}
		if b == nil {
			http.NotFound(w, r)
			return
		}
		ct := http.DetectContentType(b)
		if !strings.HasPrefix(ct, "image/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "private, max-age=3600, immutable")
		w.Write(b)
	})
	return s.protect(m)
}

// protect admits only our own window: loopback host, valid cookie, same origin.
func (s *Server) protect(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "no-referrer")
		hd.Set("Cross-Origin-Resource-Policy", "same-origin")
		if r.Host != s.addr {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if t := r.URL.Query().Get("ticket"); t != "" && r.URL.Path == "/" {
			s.mu.Lock()
			good := s.ticket != "" && subtle.ConstantTimeCompare([]byte(t), []byte(s.ticket)) == 1
			if good {
				s.ticket = ""
			}
			s.mu.Unlock()
			if good {
				http.SetCookie(w, &http.Cookie{Name: s.cookie, Value: s.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
				http.Redirect(w, r, "/", http.StatusSeeOther)
				return
			}
		}
		c, err := r.Cookie(s.cookie)
		if err != nil || subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.token)) != 1 {
			http.Error(w, "This address belongs to a running Quire window. Start Quire from your applications menu instead.", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+s.addr {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			hd.Set("Cache-Control", "no-cache")
		}
		h.ServeHTTP(w, r)
	})
}

func body(r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 64<<20)).Decode(v)
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		code := http.StatusBadRequest
		out := map[string]any{"error": err.Error()}
		if errors.Is(err, engine.ErrPassword) {
			out["code"], code = "password", http.StatusUnauthorized
		} else if errors.Is(err, errRestricted) {
			out["code"], code = "restricted", http.StatusForbidden
			out["error"] = "This document is protected against changes"
		}
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(out)
		return
	}
	if v == nil {
		v = map[string]any{}
	}
	json.NewEncoder(w).Encode(v)
}

func (s *Server) doc(id string) *doc {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.docs[id]
}

func (s *Server) page(r *http.Request) (*base, int, error) {
	d := s.doc(r.PathValue("id"))
	if d == nil {
		return nil, 0, errors.New("that document is no longer open")
	}
	d.mu.Lock()
	b := d.cur.base
	d.mu.Unlock()
	if v := r.FormValue("rev"); v != "" && v != strconv.FormatInt(b.rev, 10) {
		return nil, 0, errors.New("stale revision")
	}
	i, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || i < 0 || i >= len(b.pages) {
		return nil, 0, errors.New("no such page")
	}
	return b, i, nil
}

func (s *Server) takeBlob(id string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.blobs[id]
	delete(s.blobs, id)
	return b
}

func (s *Server) peekBlob(id string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.blobs[id]
}

func readFile(p string) ([]byte, error) {
	st, err := os.Stat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%s was moved or deleted", filepath.Base(p))
		}
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("that is not a file")
	}
	if st.Size() > 1<<30 {
		return nil, errors.New("files over 1 GB are not supported")
	}
	return os.ReadFile(p)
}

func baseName(p string) string { return filepath.Base(p) }

func (s *Server) open(r *http.Request) (any, error) {
	var q struct{ Path, Blob, Name, Password string }
	if err := body(r, &q); err != nil {
		return nil, err
	}
	d := &doc{id: newID(), path: q.Path, name: q.Name}
	var b []byte
	if q.Blob != "" {
		b = s.peekBlob(q.Blob)
	} else {
		var err error
		if q.Path, err = filepath.Abs(q.Path); err != nil {
			return nil, err
		}
		s.mu.Lock()
		for _, x := range s.docs {
			if x.path == q.Path {
				s.mu.Unlock()
				x.mu.Lock()
				defer x.mu.Unlock()
				return x.view(), nil
			}
		}
		s.mu.Unlock()
		if b, err = readFile(q.Path); err != nil {
			return nil, err
		}
		d.path, d.name = q.Path, baseName(q.Path)
	}
	if err := s.load(d, b, q.Password); err != nil {
		return nil, err
	}
	s.takeBlob(q.Blob)
	s.add(d)
	if d.path != "" {
		s.remember(d)
	}
	return d.view(), nil
}

func (s *Server) add(d *doc) {
	s.mu.Lock()
	s.docs[d.id] = d
	s.mu.Unlock()
}

// create makes a new, unsaved document: blank, or combined from files.
func (s *Server) create(r *http.Request) (any, error) {
	var q struct {
		Name  string
		W, H  float64
		Blobs []string
	}
	if err := body(r, &q); err != nil {
		return nil, err
	}
	var out []byte
	var err error
	if len(q.Blobs) == 0 {
		out, err = s.eng.InsertBlank(nil, 0, q.W, q.H)
	} else {
		var parts [][]byte
		for i, id := range q.Blobs {
			b := s.peekBlob(id)
			if b == nil {
				return nil, errors.New("a file is missing")
			}
			p, err := s.asPDF(b, "")
			if errors.Is(err, engine.ErrPassword) {
				err = errors.New("it needs a password; unlock it first")
			}
			if err != nil {
				return nil, fmt.Errorf("file %d: %w", i+1, err)
			}
			parts = append(parts, p)
		}
		if out, err = s.eng.Merge(parts); err == nil {
			for _, id := range q.Blobs {
				s.takeBlob(id)
			}
		}
	}
	if err != nil {
		return nil, err
	}
	d := &doc{id: newID(), name: q.Name}
	if err := s.load(d, out, ""); err != nil {
		return nil, err
	}
	d.savedSeq = -1 // never saved
	s.add(d)
	return d.view(), nil
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.clients++
	s.seen = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.clients--
		s.lastBye = time.Now()
		s.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	f := http.NewResponseController(w)
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		if _, err := io.WriteString(w, ": hi\n\n"); err != nil {
			return
		}
		f.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) dialog(r *http.Request) (any, error) {
	var q struct {
		Kind, Title, Name string
		Images, Multiple  bool
	}
	if err := body(r, &q); err != nil {
		return nil, err
	}
	if q.Kind == "save" {
		if s.Host.SaveDialog == nil {
			return map[string]any{"unsupported": true}, nil
		}
		p, err := s.Host.SaveDialog(q.Title, q.Name)
		return map[string]any{"path": filepath.ToSlash(p)}, err
	}
	if s.Host.OpenDialog == nil {
		return map[string]any{"unsupported": true}, nil
	}
	p, err := s.Host.OpenDialog(q.Title, q.Images, q.Multiple)
	for i := range p {
		p[i] = filepath.ToSlash(p[i])
	}
	return map[string]any{"paths": p}, err
}

type entry struct {
	Name string    `json:"name"`
	Path string    `json:"path"`
	Dir  bool      `json:"dir"`
	Size int64     `json:"size"`
	Time time.Time `json:"time"`
}

func listDir(dir string, images bool) (any, error) {
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil, errors.New("cannot open that folder")
	}
	out := []entry{}
	for _, e := range es {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		ext := strings.ToLower(filepath.Ext(p))
		if !st.IsDir() && ext != ".pdf" && !(images && (ext == ".png" || ext == ".jpg" || ext == ".jpeg")) && !(ext == ".p12" || ext == ".pfx") {
			continue
		}
		out = append(out, entry{e.Name(), filepath.ToSlash(p), st.IsDir(), st.Size(), st.ModTime()})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return map[string]any{"dir": filepath.ToSlash(dir), "parent": filepath.ToSlash(filepath.Dir(dir)), "entries": out}, nil
}
