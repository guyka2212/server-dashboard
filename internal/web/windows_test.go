package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/guyka2212/server-dashboard/internal/installs"
	"github.com/guyka2212/server-dashboard/internal/limits"
	"github.com/guyka2212/server-dashboard/internal/monitor"
	"github.com/guyka2212/server-dashboard/internal/store"
)

func TestWindow(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetAccount("anna", "secret"); err != nil {
		t.Fatal(err)
	}
	conf := testConfig(t, "https = false")
	inst, err := installs.New(st.Dir(), t.TempDir(), "127.0.0.1", 18900, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := New(monitor.New(st, limits.New(), conf), st, conf, inst, nil, nil)

	var got *http.Request
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		w.Header().Add("Set-Cookie", "theirs=1")
		w.Header().Add("Set-Cookie", "serverdash_session=evil")
		w.Write([]byte("the app"))
	}))
	defer app.Close()
	win := s.windowHandler(installs.Window{App: "open-webui", Target: strings.TrimPrefix(app.URL, "http://"), Path: "/start"})
	other := s.windowHandler(installs.Window{App: "gitea", Target: strings.TrimPrefix(app.URL, "http://"), Path: "/"})
	get := func(h http.Handler, path, cookies string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Host = "server.test:8800"
		r.Header.Set("Cookie", cookies)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	// Without a sign-in nothing reaches the app, whatever the cookies say.
	login := httptest.NewRecorder()
	acc, _ := st.Account()
	s.start(login, acc)
	session := login.Result().Cookies()[0].Value
	for _, c := range []string{"", "serverdash_app_open_webui=x", "serverdash_session=" + session} {
		if w := get(win, "/", c); w.Code != http.StatusUnauthorized || got != nil {
			t.Errorf("%q: %d", c, w.Code)
		}
	}

	// A ticket works once, and only for its app.
	if w := get(other, openPath+"?ticket="+s.ticket("open-webui", session), ""); w.Code != http.StatusUnauthorized {
		t.Error("ticket of another app:", w.Code)
	}
	ticket := s.ticket("open-webui", session)
	w := get(win, openPath+"?ticket="+ticket, "")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/start" {
		t.Fatal(w.Code, w.Header())
	}
	pass := strings.Split(w.Header().Get("Set-Cookie"), ";")[0]
	if w := get(win, openPath+"?ticket="+ticket, ""); w.Code != http.StatusUnauthorized {
		t.Error("the ticket worked twice")
	}

	w = get(win, "/x", pass+"; serverdash_session="+session+"; theirs=1")
	if w.Code != 200 || w.Body.String() != "the app" {
		t.Fatal(w.Code, w.Body)
	}
	if c := got.Header.Get("Cookie"); c != "theirs=1" {
		t.Error("the app got the cookies", c)
	}
	h := w.Header()
	if csp := strings.Join(h["Content-Security-Policy"], "|"); h.Get("X-Frame-Options") != "" || csp != "default-src 'self'|frame-ancestors http://server.test:* https://server.test:*" {
		t.Error(h)
	}
	if c := h["Set-Cookie"]; len(c) != 1 || c[0] != "theirs=1" {
		t.Error("cookies of the app:", c)
	}
	if name := strings.Split(pass, "=")[0]; get(other, "/", strings.Replace(pass, name, "serverdash_app_gitea", 1)).Code != http.StatusUnauthorized {
		t.Error("the pass of one app opens another")
	}

	// Signing out closes the windows as well.
	s.mu.Lock()
	delete(s.sessions, session)
	s.mu.Unlock()
	if w := get(win, "/x", pass); w.Code != http.StatusUnauthorized {
		t.Error("still open after signing out:", w.Code)
	}
}

func TestInstallsNeedLogin(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inst, _ := installs.New(st.Dir(), t.TempDir(), "127.0.0.1", 18900, nil)
	conf := testConfig(t, "")
	s := New(monitor.New(st, limits.New(), conf), st, conf, inst, nil, nil)
	for _, c := range []string{"GET /api/installs", "POST /api/installs/docker", "GET /api/installs/mysql/secrets", "GET /api/installs/mysql/ports", "PUT /api/installs/mysql",
		"POST /api/installs/mysql/remove", "POST /api/installs/mysql/run", "GET /api/installs/mysql/logs", "POST /api/installs/mysql/command", "POST /api/installs/mysql/open"} {
		method, path, _ := strings.Cut(c, " ")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader("{}")))
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d", c, w.Code)
		}
	}
}
