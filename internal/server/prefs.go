package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func (s *Server) prefFile() string { return filepath.Join(s.dirs.Config, "settings.json") }

func (s *Server) readPrefs() map[string]any {
	p := map[string]any{}
	if b, err := os.ReadFile(s.prefFile()); err == nil {
		json.Unmarshal(b, &p)
	}
	return p
}

func (s *Server) prefs() map[string]any {
	s.prefMu.Lock()
	defer s.prefMu.Unlock()
	p := s.readPrefs()
	recent := []any{}
	if l, ok := p["recent"].([]any); ok {
		for _, x := range l {
			if m, ok := x.(map[string]any); ok {
				path, _ := m["path"].(string)
				if _, err := os.Stat(path); err == nil {
					recent = append(recent, m)
				}
			}
		}
	}
	p["recent"] = recent
	return p
}

func (s *Server) updatePrefs(fn func(map[string]any)) error {
	s.prefMu.Lock()
	defer s.prefMu.Unlock()
	p := s.readPrefs()
	fn(p)
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dirs.Config, 0o700); err != nil {
		return err
	}
	t := s.prefFile() + ".new"
	if err := os.WriteFile(t, b, 0o600); err != nil {
		return err
	}
	return os.Rename(t, s.prefFile())
}

func (s *Server) remember(d *doc) {
	s.updatePrefs(func(p map[string]any) {
		out := []any{map[string]any{"path": d.path, "name": d.name, "time": time.Now().UTC().Format(time.RFC3339), "pages": len(d.cur.base.pages), "locked": d.cur.sec.User != "" || d.password != ""}}
		if l, ok := p["recent"].([]any); ok {
			for _, x := range l {
				if m, ok := x.(map[string]any); ok && m["path"] != d.path && len(out) < 24 {
					out = append(out, m)
				}
			}
		}
		p["recent"] = out
	})
}

// thumb previews a recent file; anything else is refused.
func (s *Server) thumb(r *http.Request) (any, error) {
	path := r.FormValue("path")
	for _, x := range s.prefs()["recent"].([]any) {
		m := x.(map[string]any)
		if m["path"] != path || m["locked"] == true {
			continue
		}
		b, err := readFile(path)
		if err != nil {
			return nil, err
		}
		png, err := s.eng.Render("thumb"+newID(), b, 0, 280)
		if err != nil {
			return nil, err
		}
		return map[string]any{"png": png}, nil
	}
	return nil, fmt.Errorf("no preview")
}

// Crash recovery: unsaved work is written to the state folder now and then.

type recoverMeta struct {
	ID   string    `json:"id"`
	PID  int       `json:"pid"`
	Name string    `json:"name"`
	Path string    `json:"path"`
	Time time.Time `json:"time"`
}

func (s *Server) recoveryDir() string { return filepath.Join(s.dirs.State, "recovery") }

func (s *Server) autosave() {
	for range time.Tick(20 * time.Second) {
		s.mu.Lock()
		ds := make([]*doc, 0, len(s.docs))
		for _, d := range s.docs {
			ds = append(ds, d)
		}
		s.mu.Unlock()
		for _, d := range ds {
			d.mu.Lock()
			if d.dirty() && d.recovery != d.cur.seq {
				if b, err := d.export(); err == nil && os.MkdirAll(s.recoveryDir(), 0o700) == nil {
					f := filepath.Join(s.recoveryDir(), d.id)
					m, _ := json.Marshal(recoverMeta{d.id, os.Getpid(), d.name, d.path, time.Now()})
					if os.WriteFile(f+".pdf", b, 0o600) == nil && os.WriteFile(f+".json", m, 0o600) == nil {
						d.recovery = d.cur.seq
					}
				}
			}
			d.mu.Unlock()
		}
	}
}

func (s *Server) dropRecovery(d *doc) { s.dropFiles(d.id) }

func (s *Server) dropFiles(id string) {
	f := filepath.Join(s.recoveryDir(), id)
	os.Remove(f + ".pdf")
	os.Remove(f + ".json")
}

func (s *Server) recoverable() []recoverMeta {
	out := []recoverMeta{}
	fs, _ := filepath.Glob(filepath.Join(s.recoveryDir(), "*.json"))
	for _, f := range fs {
		var m recoverMeta
		if b, err := os.ReadFile(f); err != nil || json.Unmarshal(b, &m) != nil || m.ID != strings.TrimSuffix(filepath.Base(f), ".json") {
			continue
		}
		if m.PID != os.Getpid() {
			if c, err := os.ReadFile("/proc/" + strconv.Itoa(m.PID) + "/comm"); err == nil && strings.HasPrefix(string(c), "quire") {
				continue // another window is still working on it
			}
		}
		out = append(out, m)
	}
	return out
}

func (s *Server) recover(r *http.Request) (any, error) {
	var q struct {
		ID, Password string
		Discard      bool
	}
	if err := body(r, &q); err != nil {
		return nil, err
	}
	for _, m := range s.recoverable() {
		if m.ID != q.ID {
			continue
		}
		if q.Discard {
			s.dropFiles(m.ID)
			return nil, nil
		}
		b, err := os.ReadFile(filepath.Join(s.recoveryDir(), m.ID+".pdf"))
		if err != nil {
			return nil, err
		}
		d := &doc{id: newID(), name: m.Name, path: m.Path}
		if err := s.load(d, b, q.Password); err != nil {
			return nil, err
		}
		d.savedSeq, d.recovery = -1, -1
		s.add(d)
		s.dropFiles(m.ID)
		return d.view(), nil
	}
	return nil, fmt.Errorf("nothing to recover")
}
