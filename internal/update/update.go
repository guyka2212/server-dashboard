// Package update finds and downloads new releases.
package update

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Releases is where releases are published.
const Releases = "https://github.com/guyka2212/server-dashboard/releases"

var tagRe = regexp.MustCompile(`^v[0-9][0-9A-Za-z.\-]*$`)

// Latest returns the version of the newest release.
func Latest(releases string) (string, error) {
	c := &http.Client{Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := c.Get(releases + "/latest") // redirects to .../tag/VERSION
	if err != nil {
		return "", err
	}
	r.Body.Close()
	tag := path.Base(r.Header.Get("Location"))
	if r.StatusCode/100 != 3 || !tagRe.MatchString(tag) {
		return "", fmt.Errorf("could not find the newest version (%s)", r.Status)
	}
	return tag, nil
}

func get(url string, to io.Writer, limit int64) error {
	c := &http.Client{Timeout: 10 * time.Minute}
	r, err := c.Get(url)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: %s", url, r.Status)
	}
	n, err := io.Copy(to, io.LimitReader(r.Body, limit+1))
	if err == nil && n > limit {
		err = errors.New("the download is too large")
	}
	return err
}

// Download saves the program of a release in dir, after checking that it
// arrived undamaged, and returns its name.
func Download(releases, tag, dir string) (string, error) {
	file := "serverdash-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		file += ".exe"
	}
	base := releases + "/download/" + tag + "/"
	var sums strings.Builder
	if err := get(base+"SHA256SUMS", &sums, 1<<20); err != nil {
		return "", err
	}
	want := ""
	for _, line := range strings.Split(sums.String(), "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[1] == file {
			want = f[0]
		}
	}
	if want == "" {
		return "", fmt.Errorf("release %s has no program for this system", tag)
	}
	name := filepath.Join(dir, file)
	out, err := os.OpenFile(name, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	err = errors.Join(get(base+file, io.MultiWriter(out, h), 200<<20), out.Close())
	if err == nil && !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), want) {
		err = errors.New("the download is damaged; try again")
	}
	if err != nil {
		os.Remove(name)
		return "", err
	}
	return name, nil
}
