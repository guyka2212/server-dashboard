package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/guyka2212/server-dashboard/internal/config"
	"github.com/guyka2212/server-dashboard/internal/limits"
	"github.com/guyka2212/server-dashboard/internal/monitor"
	"github.com/guyka2212/server-dashboard/internal/store"
)

func testConfig(t *testing.T, content string) config.Config {
	c, err := config.Parse(content)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAuth(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetAccount("anna", "correct horse"); err != nil {
		t.Fatal(err)
	}
	conf := testConfig(t, "https = true")
	h := New(monitor.New(st, limits.New(), conf), st, conf, nil, nil, nil)
	do := func(method, path, body, cookie string, header ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		if len(header) == 2 {
			r.Header.Set(header[0], header[1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, c := range [][2]string{{"GET", "/api/state"}, {"PUT", "/api/apps/limit"}, {"PUT", "/api/apps/mine"},
		{"PUT", "/api/gpu/power"}, {"PUT", "/api/password"}, {"POST", "/api/logout"}} {
		if w := do(c[0], c[1], "{}", ""); w.Code != http.StatusUnauthorized {
			t.Errorf("%v without login: %d", c, w.Code)
		}
	}
	if w := do("GET", "/", "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "ServerDash") {
		t.Errorf("page: %d", w.Code)
	}
	login := func(pw string) *httptest.ResponseRecorder {
		return do("POST", "/api/login", `{"username":"anna","password":"`+pw+`"}`, "")
	}
	w := login("correct horse")
	c := w.Header().Get("Set-Cookie")
	if w.Code != 200 || !strings.Contains(c, "HttpOnly") || !strings.Contains(c, "Secure") || !strings.Contains(c, "SameSite=Strict") {
		t.Fatalf("login: %d %q", w.Code, c)
	}
	c, _, _ = strings.Cut(c, ";")
	if w := do("GET", "/api/state", "", c); w.Code != http.StatusServiceUnavailable {
		t.Errorf("state before the first sample: %d", w.Code)
	}
	if w := do("PUT", "/api/apps/mine", `{"id":"x"}`, c, "Sec-Fetch-Site", "cross-site"); w.Code != http.StatusForbidden {
		t.Errorf("cross-site request: %d", w.Code)
	}
	if err := st.SetAccount("anna", "another password"); err != nil {
		t.Fatal(err)
	}
	if w := do("GET", "/api/state", "", c); w.Code != http.StatusUnauthorized {
		t.Errorf("old session after a password change: %d", w.Code)
	}
	for range conf.MaxLoginAttempts {
		if w := login("wrong"); w.Code != http.StatusUnauthorized {
			t.Errorf("wrong password: %d", w.Code)
		}
	}
	if w := login("another password"); w.Code != http.StatusTooManyRequests {
		t.Errorf("no lockout: %d", w.Code)
	}
}

func TestSelfSigned(t *testing.T) {
	dir := t.TempDir()
	a, err := SelfSigned(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := SelfSigned(dir)
	if err != nil || string(a.Certificate[0]) != string(b.Certificate[0]) {
		t.Error("the certificate is not reused", err)
	}
}
