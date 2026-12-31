package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/guyka2212/server-dashboard/internal/installs"
	"github.com/guyka2212/server-dashboard/internal/limits"
	"github.com/guyka2212/server-dashboard/internal/monitor"
	"github.com/guyka2212/server-dashboard/internal/shortcuts"
	"github.com/guyka2212/server-dashboard/internal/store"
)

func TestTools(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetAccount("anna", "secret"); err != nil {
		t.Fatal(err)
	}
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	put := func(name, text string) {
		p := filepath.Join(dir, "mine", name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// "go" is on every machine that runs this test, on any system.
	put("app.json", `{"name": "Mine", "user": `+strconv.Quote(me.Username)+`, "permissions": ["shortcuts"], "commands": {"version": ["go", "version"], "bad": ["go", "nope"], "none": ["does-not-exist-x"]}}`)
	put("web/index.html", "my page")
	put("logo.svg", "<svg/>")
	conf := testConfig(t, "https = false\ninstalls_port = 18950")
	short, err := shortcuts.New(st.Dir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	s := New(monitor.New(st, limits.New(), conf), st, conf, nil, short, &installs.Folder{Dir: dir})
	s.ShowWindows(nil)
	defer func() {
		s.windowMu.Lock()
		defer s.windowMu.Unlock()
		for _, w := range s.windows {
			w.srv.Close()
		}
	}()
	s.windowMu.Lock()
	win := s.windows["mine"]
	s.windowMu.Unlock()
	if win == nil {
		t.Fatal("the tool has no window")
	}
	login := httptest.NewRecorder()
	acc, _ := st.Account()
	s.start(login, acc)
	word := login.Result().Cookies()[0].Value
	pass := ""
	do := func(method, path, body string, head ...string) (int, string) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Cookie", pass)
		for i := 0; i < len(head); i += 2 {
			r.Header.Set(head[i], head[i+1])
		}
		w := httptest.NewRecorder()
		win.srv.Handler.ServeHTTP(w, r)
		if c := w.Result().Cookies(); len(c) > 0 {
			pass = c[0].Name + "=" + c[0].Value
		}
		return w.Code, w.Body.String()
	}
	const api = "/.serverdash/api/"
	for _, p := range []string{"/", "/.serverdash/tool.js", api + "shortcuts", api + "run/version"} {
		if code, _ := do("GET", p, ""); code != http.StatusUnauthorized {
			t.Errorf("%s without signing in: %d", p, code)
		}
	}
	if code, _ := do("POST", api+"run/version", ""); code != http.StatusUnauthorized {
		t.Error("ran a command without signing in", code)
	}
	if code, _ := do("GET", openPath+"?ticket="+s.ticket("mine", word), ""); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	for _, c := range []struct {
		method, path string
		code         int
		want         string
	}{
		{"GET", "/", 200, "my page"},
		{"GET", "/app.json", 404, ""},
		{"GET", "/../app.json", 404, ""},
		{"GET", "/.serverdash/tool.js", 200, "ServerDash"},
		{"GET", "/.serverdash/tool.css", 200, "body"},
		{"GET", api + "shortcuts", 200, "[]"},
		{"GET", api + "status", 403, "status"},
		{"POST", api + "limit", 403, "limits"},
		{"POST", api + "run/version", 200, "go version"},
		{"POST", api + "run/bad", 200, `"code":2`},
		{"POST", api + "run/none", 400, "could not start"},
		{"POST", api + "run/other", 404, ""},
		{"GET", "/.serverdash/nope", 404, ""},
	} {
		if code, body := do(c.method, c.path, ""); code != c.code || !strings.Contains(body, c.want) {
			t.Errorf("%s %s: %d %.200s", c.method, c.path, code, body)
		}
	}
	// Another app on this server has another port, which is the same site.
	for _, from := range []string{"same-site", "cross-site"} {
		if code, _ := do("POST", api+"run/version", "", "Sec-Fetch-Site", from); code != http.StatusForbidden {
			t.Errorf("a %s page ran a command: %d", from, code)
		}
	}
	// Taking it away works at once, without a restart.
	put("app.json", `{"name": "Mine"}`)
	time.Sleep(2100 * time.Millisecond)
	if code, _ := do("POST", api+"run/version", ""); code != http.StatusNotFound {
		t.Error("ran a command that is gone", code)
	}
	if code, _ := do("GET", api+"shortcuts", ""); code != http.StatusForbidden {
		t.Error("used a permission that is gone", code)
	}
	s.mu.Lock()
	clear(s.sessions)
	s.mu.Unlock()
	if code, _ := do("GET", "/", ""); code != http.StatusUnauthorized {
		t.Error("open after signing out", code)
	}
}
