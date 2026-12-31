package update

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestUpdate(t *testing.T) {
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte("program")))
	mux := http.NewServeMux()
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/tag/v1.2.3", http.StatusFound) })
	mux.HandleFunc("/download/v1.2.3/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "SHA256SUMS") {
			ext := ""
			if runtime.GOOS == "windows" {
				ext = ".exe"
			}
			fmt.Fprintf(w, "%s  serverdash-%s-%s%s\n", sum, runtime.GOOS, runtime.GOARCH, ext)
			return
		}
		fmt.Fprint(w, "program")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	tag, err := Latest(srv.URL)
	if err != nil || tag != "v1.2.3" {
		t.Fatal(tag, err)
	}
	dir := t.TempDir()
	name, err := Download(srv.URL, tag, dir)
	if b, _ := os.ReadFile(name); err != nil || string(b) != "program" {
		t.Fatal(string(b), err)
	}
	sum = strings.Repeat("0", 64)
	if _, err := Download(srv.URL, tag, dir); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Error("accepted a wrong checksum:", err)
	}
	if _, err := os.Stat(name); err == nil {
		t.Error("the damaged file was kept")
	}
	if _, err := Latest(srv.URL + "/download/v1.2.3"); err == nil {
		t.Error("no error without a redirect")
	}
}
