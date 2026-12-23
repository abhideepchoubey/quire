package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"quire/internal/engine"
)

type client struct {
	t    *testing.T
	s    *Server
	http *http.Client
	url  string
	dir  string
}

func start(t *testing.T) *client {
	t.Helper()
	dir := t.TempDir()
	cache, _ := os.UserCacheDir()
	eng, err := engine.New(filepath.Join(cache, "quire-test"))
	if err != nil {
		t.Fatal(err)
	}
	s := New(eng, Dirs{dir + "/c", dir + "/d", dir + "/k", dir + "/s"}, fstest.MapFS{"index.html": {Data: []byte("hi")}}, nil)
	u, err := s.Listen()
	if err != nil {
		t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	c := &client{t, s, &http.Client{Jar: jar}, strings.Split(u, "/?")[0], dir}
	r, err := c.http.Get(u)
	if err != nil || r.StatusCode != 200 {
		t.Fatal(err, r)
	}
	r.Body.Close()
	return c
}

func (c *client) call(method, path string, in any) (map[string]any, int) {
	c.t.Helper()
	b, _ := json.Marshal(in)
	if raw, ok := in.([]byte); ok {
		b = raw
	}
	q, _ := http.NewRequest(method, c.url+"/api/"+path, bytes.NewReader(b))
	r, err := c.http.Do(q)
	if err != nil {
		c.t.Fatal(err)
	}
	defer r.Body.Close()
	body, _ := io.ReadAll(r.Body)
	var out map[string]any
	json.Unmarshal(body, &out)
	return out, r.StatusCode
}

func (c *client) ok(method, path string, in any) map[string]any {
	c.t.Helper()
	v, code := c.call(method, path, in)
	if code != 200 {
		c.t.Fatalf("%s %s: %d %v", method, path, code, v)
	}
	return v
}

type m = map[string]any

// fixture copies a sample into the client's folder, so tests never touch it.
func (c *client) fixture(name string) string {
	c.t.Helper()
	b, err := os.ReadFile("../../testdata/" + name)
	if err != nil {
		c.t.Fatal(err)
	}
	p := filepath.Join(c.dir, name)
	os.WriteFile(p, b, 0o640)
	return p
}

func (c *client) open(name string) (id, path string) {
	c.t.Helper()
	path = c.fixture(name)
	return c.ok("POST", "open", m{"Path": path})["id"].(string), path
}

func TestAccess(t *testing.T) {
	c := start(t)
	r, _ := http.Get(c.url + "/api/start")
	if r.StatusCode != 403 {
		t.Error("API answers without the cookie:", r.StatusCode)
	}
	for _, h := range [][2]string{{"Origin", "http://evil.example"}, {"Host", "evil.example"}} {
		q, _ := http.NewRequest("GET", c.url+"/api/start", nil)
		q.Header.Set(h[0], h[1])
		if h[0] == "Host" {
			q.Host = h[1]
		}
		if r, err := c.http.Do(q); err != nil || r.StatusCode != 403 {
			t.Error("accepted foreign", h[0])
		}
	}
	if _, code := c.call("POST", "openurl", m{"URL": "file:///etc/passwd"}); code == 200 {
		t.Error("opened a file URL")
	}
}

func TestEditSaveUndo(t *testing.T) {
	c := start(t)
	id, path := c.open("contract.pdf")
	orig, _ := os.ReadFile(path)
	c.ok("POST", "doc/"+id+"/save", m{})
	if b, _ := os.ReadFile(path); !bytes.Equal(b, orig) {
		t.Error("saving an untouched document changed it")
	}
	a := m{"id": "a1", "page": 1, "type": "rect", "color": "#ff0000", "width": 1, "rect": []int{50, 50, 100, 100}, "note": "look"}
	v := c.ok("POST", "doc/"+id+"/do", m{"op": "annots", "put": []any{a}, "label": "Rectangle"})
	if v["dirty"] != true || v["undo"] != "Rectangle" {
		t.Fatal(v["dirty"], v["undo"])
	}
	v = c.ok("POST", "doc/"+id+"/do", m{"op": "movePages", "pages": []int{1}, "to": 3})
	if p := v["annots"].([]any)[0].(m)["page"]; p != 3.0 {
		t.Error("markup did not follow its page:", p)
	}
	v = c.ok("POST", "doc/"+id+"/do", m{"op": "deletePages", "pages": []int{3}})
	if len(v["annots"].([]any)) != 0 || len(v["pages"].([]any)) != 5 {
		t.Error("delete left markup or pages behind")
	}
	c.ok("POST", "doc/"+id+"/do", m{"op": "undo"})
	v = c.ok("POST", "doc/"+id+"/do", m{"op": "undo"})
	if p := v["annots"].([]any)[0].(m)["page"]; p != 1.0 || len(v["pages"].([]any)) != 6 {
		t.Error("undo failed")
	}
	c.ok("POST", "doc/"+id+"/save", m{})
	c.ok("DELETE", "doc/"+id, nil)
	v = c.ok("POST", "open", m{"Path": path})
	as := v["annots"].([]any)
	if len(as) != 1 || as[0].(m)["note"] != "look" || v["dirty"] != false {
		t.Error("markup lost in the saved file", as)
	}
	if st, _ := os.Stat(path); runtime.GOOS != "windows" && st.Mode().Perm() != 0o640 {
		t.Error("file mode changed to", st.Mode())
	}
	id = v["id"].(string)
	if _, code := c.call("POST", "doc/"+id+"/do", m{"op": "rotate", "pages": []int{99}, "deg": 90}); code == 200 {
		t.Error("accepted a page that does not exist")
	}
	if _, code := c.call("POST", "doc/"+id+"/do", m{"op": "drop", "index": []int{0}, "rev": 1}); code == 200 {
		t.Error("accepted a stale revision")
	}
}

func TestProtection(t *testing.T) {
	c := start(t)
	id, path := c.open("contract.pdf")
	c.ok("POST", "doc/"+id+"/do", m{"op": "protect", "security": m{"user": "open", "owner": "boss", "print": true}})
	c.ok("POST", "doc/"+id+"/save", m{})
	c.ok("DELETE", "doc/"+id, nil)
	if v, code := c.call("POST", "open", m{"Path": path}); code != 401 || v["code"] != "password" {
		t.Fatal("opened without a password", code, v)
	}
	v := c.ok("POST", "open", m{"Path": path, "Password": "open"})
	id = v["id"].(string)
	if s := v["security"].(m); s["restricted"] != true || s["copy"] != false || s["print"] != true {
		t.Error(s)
	}
	for _, o := range []string{"rotate", "unprotect", "annots", "flatten"} {
		if _, code := c.call("POST", "doc/"+id+"/do", m{"op": o, "deg": 90}); code != 403 {
			t.Error(o, "allowed on a restricted document")
		}
	}
	if _, code := c.call("POST", "doc/"+id+"/export", m{"Kind": "txt", "Path": c.dir + "/x.txt"}); code != 403 {
		t.Error("export allowed without the right to copy")
	}
	if _, code := c.call("POST", "doc/"+id+"/unlock", m{"Password": "open"}); code == 200 {
		t.Error("the open password lifted restrictions")
	}
	c.ok("POST", "doc/"+id+"/unlock", m{"Password": "boss"})
	c.ok("POST", "doc/"+id+"/do", m{"op": "unprotect"})
	c.ok("POST", "doc/"+id+"/save", m{})
	c.ok("DELETE", "doc/"+id, nil)
	if v := c.ok("POST", "open", m{"Path": path}); v["security"].(m)["locked"] != false {
		t.Error("still locked")
	}
}

func TestSignThenEdit(t *testing.T) {
	c := start(t)
	id, _ := c.open("contract.pdf")
	who := c.ok("POST", "ids", m{"Name": "Åsa Lind", "Password": "secret1"})["id"]
	out := c.dir + "/signed.pdf"
	if _, code := c.call("POST", "doc/"+id+"/sign", m{"id": who, "password": "nope", "path": out}); code == 200 {
		t.Error("signed with the wrong password")
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a failed signing wrote a file")
	}
	v := c.ok("POST", "doc/"+id+"/sign", m{"id": who, "password": "secret1", "path": out})
	s := v["signatures"].([]any)[0].(m)
	if s["valid"] != true || s["own"] != true || s["covers"] != true || v["sigsStale"] != false {
		t.Error(s)
	}
	v = c.ok("POST", "doc/"+id+"/do", m{"op": "rotate", "pages": []int{0}, "deg": 90})
	if v["sigsStale"] != true {
		t.Error("edits do not flag the signature")
	}
	v = c.ok("POST", "doc/"+id+"/do", m{"op": "undo"})
	if v["sigsStale"] != false {
		t.Error("undo should make the signature good again")
	}
}

func TestRedactExportSearch(t *testing.T) {
	c := start(t)
	id, _ := c.open("contract.pdf")
	find := func() []any {
		r, err := c.http.Get(c.url + "/api/doc/" + id + "/search?q=INVOICE")
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var l []any
		json.NewDecoder(r.Body).Decode(&l)
		return l
	}
	hits := find()
	if len(hits) == 0 {
		t.Fatal("search found nothing")
	}
	var put []any
	for i, h := range hits {
		q := h.(m)["quads"].([]any)[0].([]any)
		put = append(put, m{"id": string(rune('a' + i)), "page": h.(m)["page"], "type": "redact", "rect": []any{q[4], q[5], q[2], q[3]}})
	}
	c.ok("POST", "doc/"+id+"/do", m{"op": "annots", "put": put})
	c.ok("POST", "doc/"+id+"/do", m{"op": "redact"})
	if n := len(find()); n != 0 {
		t.Error(n, "matches survive redaction")
	}
	for _, k := range []string{"pdf", "txt", "docx", "png", "jpg", "split"} {
		p := filepath.Join(c.dir, "out."+k)
		c.ok("POST", "doc/"+id+"/export", m{"Kind": k, "Path": p, "Pages": []int{0}, "DPI": 72})
		if k == "split" {
			p = c.dir + "/out-1.pdf"
		}
		b, err := os.ReadFile(p)
		if err != nil || len(b) < 100 {
			t.Error(k, err, len(b))
		}
		if k == "txt" && bytes.Contains(bytes.ToLower(b), []byte("invoice")) {
			t.Error("redacted text exported")
		}
	}
}

func TestCreateInsertRecover(t *testing.T) {
	c := start(t)
	read := func(n string) []byte { b, _ := os.ReadFile("../../testdata/" + n); return b }
	blob := func(n string) any { return c.ok("POST", "blob", read(n))["blob"] }
	v := c.ok("POST", "create", m{"Name": "Mix.pdf", "Blobs": []any{blob("form.pdf"), blob("pic.png"), blob("pic.jpg")}})
	if len(v["pages"].([]any)) != 3 || v["dirty"] != true || v["path"] != "" {
		t.Fatal(v["pages"], v["dirty"])
	}
	id := v["id"].(string)
	v = c.ok("POST", "doc/"+id+"/do", m{"op": "insert", "at": 1, "blob": blob("contract.pdf")})
	if len(v["pages"].([]any)) != 9 {
		t.Error("insert gave", len(v["pages"].([]any)))
	}
	if _, code := c.call("POST", "doc/"+id+"/save", m{}); code == 200 {
		t.Error("saved without a path")
	}
	// A crashed session leaves this behind.
	os.MkdirAll(c.s.recoveryDir(), 0o700)
	os.WriteFile(filepath.Join(c.s.recoveryDir(), "dead.pdf"), read("contract.pdf"), 0o600)
	os.WriteFile(filepath.Join(c.s.recoveryDir(), "dead.json"), []byte(`{"id":"dead","pid":999999999,"name":"Old.pdf"}`), 0o600)
	if l := c.ok("GET", "start", nil)["recovery"].([]any); len(l) != 1 {
		t.Fatal("recovery list", l)
	}
	if v := c.ok("POST", "recovery", m{"ID": "dead"}); v["dirty"] != true || v["name"] != "Old.pdf" {
		t.Error("recovered as", v["name"], v["dirty"])
	}
	if l := c.ok("GET", "start", nil)["recovery"].([]any); len(l) != 0 {
		t.Error("offered twice")
	}
}

// Moving content on a stamped page makes PDFium forget a graphics state.
func TestContentStates(t *testing.T) {
	c := start(t)
	id, path := c.open("contract.pdf")
	do := "doc/" + id + "/do"
	c.ok("POST", do, m{"op": "stamp", "stamp": m{"text": "DRAFT", "family": "sans", "opacity": 0.2, "color": "#ff0000", "pos": "mc", "size": 40}})
	c.ok("POST", do, m{"op": "place", "page": 0, "index": []int{0}, "from": []int{0, 0, 10, 10}, "dest": []int{5, 5, 15, 15}})
	c.ok("POST", "doc/"+id+"/save", m{})
	p, err := exec.LookPath("pdftoppm")
	if err != nil {
		t.Skip("needs poppler")
	}
	if out, _ := exec.Command(p, "-r", "30", path, filepath.Join(c.dir, "x")).CombinedOutput(); len(out) > 0 {
		t.Errorf("%s", out)
	}
}
