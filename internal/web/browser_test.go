package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/guyka2212/server-dashboard/internal/installs"
	"github.com/guyka2212/server-dashboard/internal/limits"
	"github.com/guyka2212/server-dashboard/internal/monitor"
	"github.com/guyka2212/server-dashboard/internal/store"
)

func TestBrowserAddresses(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// 18900 is the port the tool would get, but an app has it and does not use it yet.
	records, _ := json.Marshal(map[string]installs.Record{"jellyfin": {Ports: map[string]int{"web": 18096}, Window: 18900}})
	os.WriteFile(filepath.Join(st.Dir(), "installs.json"), records, 0o600)
	os.WriteFile(filepath.Join(st.Dir(), "tools.json"), []byte(`{"my-tool":18900}`), 0o600) // from a version that did not notice
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "my-tool", "web"), 0o755)
	os.WriteFile(filepath.Join(dir, "my-tool", "app.json"), []byte(`{"name":"My tool"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "my-tool", "web", "index.html"), []byte("x"), 0o644)
	own := &installs.Folder{Dir: dir}
	conf := testConfig(t, "https = false\ninstalls_port = 18900")
	inst, err := installs.New(st.Dir(), t.TempDir(), "127.0.0.1", 18900, own)
	if err != nil {
		t.Fatal(err)
	}
	s := New(monitor.New(st, limits.New(), conf), st, conf, inst, nil, own)
	got, err := s.pageOf("jellyfin", "x")
	if err != nil || !strings.HasPrefix(got, "http://jellyfin.localhost:18096/") {
		t.Error(got, err)
	}
	got, err = s.pageOf("my-tool", "x")
	if err != nil || !strings.HasPrefix(got, "http://localhost:18901"+openPath+"?ticket=") {
		t.Error(got, err)
	}
	if got, err := s.pageOf("plex", "x"); err == nil {
		t.Error("an app that is not installed:", got)
	}
}

func TestBrowserNeedsLogin(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, setting := range []struct {
		conf string
		want int
	}{{"", http.StatusUnauthorized}, {"browser = false", http.StatusNotFound}} {
		conf := testConfig(t, setting.conf)
		s := New(monitor.New(st, limits.New(), conf), st, conf, nil, nil, nil)
		for _, c := range []string{"GET /api/browser", "POST /api/browser/install", "GET /api/browser/connect"} {
			method, path, _ := strings.Cut(c, " ")
			w := httptest.NewRecorder()
			s.ServeHTTP(w, httptest.NewRequest(method, path, nil))
			if w.Code != setting.want && !(setting.want == http.StatusNotFound && w.Code == http.StatusMethodNotAllowed) {
				t.Errorf("%q %s: %d", setting.conf, c, w.Code)
			}
		}
	}
}
