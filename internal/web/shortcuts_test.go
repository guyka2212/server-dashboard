package web

import (
	"net/http"
	"net/http/httptest"
	"os/user"
	"strings"
	"testing"

	"github.com/guyka2212/server-dashboard/internal/limits"
	"github.com/guyka2212/server-dashboard/internal/monitor"
	"github.com/guyka2212/server-dashboard/internal/shortcuts"
	"github.com/guyka2212/server-dashboard/internal/store"
)

func TestShortcuts(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range []string{"", me.Username} {
		st, err := store.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if err := st.SetAccount("anna", "secret"); err != nil {
			t.Fatal(err)
		}
		short, err := shortcuts.New(st.Dir(), nil)
		if err != nil {
			t.Fatal(err)
		}
		conf := testConfig(t, "https = false\nshortcuts_user = "+account)
		s := New(monitor.New(st, limits.New(), conf), st, conf, nil, short, nil)
		do := func(method, path, body, cookies string) *httptest.ResponseRecorder {
			r := httptest.NewRequest(method, path, strings.NewReader(body))
			r.Header.Set("Cookie", cookies)
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			return w
		}
		for _, c := range []string{"GET ", "POST ", "DELETE /x", "POST /x/start", "POST /x/stop", "GET /x/output", "POST /x/open"} {
			method, path, _ := strings.Cut(c, " ")
			if w := do(method, "/api/shortcuts"+path, "{}", ""); w.Code != http.StatusUnauthorized {
				t.Errorf("%s: %d", c, w.Code)
			}
		}
		login := httptest.NewRecorder()
		acc, _ := st.Account()
		s.start(login, acc)
		session := cookie + "=" + login.Result().Cookies()[0].Value

		// The ServerDash password alone must not be enough to choose commands,
		// unless config.conf says so. Nothing listens on port 1.
		w := do("POST", "/api/shortcuts", `{"name":"x","commands":"id","username":"`+strings.ReplaceAll(me.Username, `\`, `\\`)+`","password":"wrong","ssh_port":1}`, session)
		list, err := shortcuts.List(st.Dir())
		if err != nil {
			t.Fatal(err)
		}
		if account == "" && (w.Code != http.StatusBadRequest || len(list) != 0) {
			t.Errorf("saved without the password of the account: %d %v", w.Code, list)
		}
		if account != "" && (w.Code != http.StatusOK || len(list) != 1 || list[0].User != account) {
			t.Errorf("not saved for the account in config.conf: %d %s %v", w.Code, w.Body, list)
		}
	}
}
