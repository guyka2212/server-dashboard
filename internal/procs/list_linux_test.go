package procs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCalledAs(t *testing.T) {
	d := t.TempDir()
	real, link := filepath.Join(d, "redis-check-rdb"), filepath.Join(d, "redis-server")
	os.WriteFile(real, nil, 0o755)
	os.Symlink(real, link)
	if got := calledAs(real, []string{"redis-server *:6379"}); got != link {
		t.Errorf("got %q", got)
	}
	if got := calledAs(real, []string{"something else"}); got != real {
		t.Errorf("got %q", got)
	}
}

func TestParseStat(t *testing.T) {
	p, err := parseStat("42 (a) b (c) S 7 1 1 0 -1 4194304 1 2 3 4 150 50 0 0 20 0 1 0 987 1 2 3")
	if err != nil || p.PID != 42 || p.PPID != 7 || p.Name != "a) b (c" || p.CPUSeconds != 2 || p.Start != 987 {
		t.Errorf("%+v %v", p, err)
	}
	if _, err := parseStat("garbage"); err == nil {
		t.Error("no error")
	}
}

func TestParseCgroup(t *testing.T) {
	for in, want := range map[string]string{
		"0::/system.slice/nginx.service\n":                      "/system.slice/nginx.service",
		"5:memory:/docker/x\n1:name=systemd:/a.service\n0::/\n": "/a.service",
		"5:memory:/docker/x\n1:name=systemd:/\n0::/\n":          "/docker/x",
		"0::/\n": "",
	} {
		if got := parseCgroup(in); got != want {
			t.Errorf("%q: got %q", in, got)
		}
	}
}
