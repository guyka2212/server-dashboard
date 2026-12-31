package shortcuts

import (
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func me(t *testing.T) string {
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	return u.Username
}

func waitFor(t *testing.T, what string, f func() bool) {
	t.Helper()
	for range 300 {
		if f() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("waited too long: " + what)
}

func TestSave(t *testing.T) {
	dir := t.TempDir()
	for _, s := range []Shortcut{{Name: "", Commands: "ls"}, {Name: "x"}, {Name: strings.Repeat("x", 31), Commands: "ls"}, {Name: "x", Commands: "a\x1bb"}, {Name: "x", Commands: "ls", Port: 70000}, {ID: "nope", Name: "x", Commands: "ls"}} {
		s.User = me(t)
		if _, err := Save(dir, s); err == nil {
			t.Errorf("accepted %+v", s)
		}
	}
	if runtime.GOOS == "linux" {
		if _, err := Save(dir, Shortcut{Name: "x", Commands: "ls", User: "no-such-user"}); err == nil {
			t.Error("accepted an unknown account")
		}
	}
	a, err := Save(dir, Shortcut{Name: " Project ", Commands: "cd /x\r\nnpm start\n", User: me(t)})
	if err != nil || a.Name != "Project" || a.Commands != "cd /x\nnpm start" {
		t.Fatal(a, err)
	}
	if _, err := Save(dir, Shortcut{Name: "project", Commands: "ls", User: me(t)}); err == nil {
		t.Error("accepted the same name twice")
	}
	a.Port = 3000
	if _, err := Save(dir, a); err != nil {
		t.Error(err)
	}
	if l, err := List(dir); err != nil || len(l) != 1 || l[0] != a {
		t.Error(l, err)
	}
	if err := Delete(dir, a.ID); err != nil {
		t.Error(err)
	}
	if err := Delete(dir, a.ID); err == nil {
		t.Error("deleted twice")
	}
}

func TestRun(t *testing.T) {
	dir, work := t.TempDir(), t.TempDir()
	open := func() *Manager {
		m, err := New(dir, func(used map[int]bool) int { return 18990 })
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := open()
	add := func(name, commands string) string {
		s, err := Save(dir, Shortcut{Name: name, Commands: commands, User: me(t), Port: 3000})
		if err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	status := func(m *Manager, id string) Status {
		l, err := m.Status()
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range l {
			if s.ID == id {
				return s
			}
		}
		t.Fatal("missing")
		return Status{}
	}

	id := add("short", "cd '"+work+"'\necho hello > made.txt\necho done")
	if err := m.Start(id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the end", func() bool { return status(m, id).Code != nil })
	out, _ := m.Output(id)
	if s := status(m, id); s.Running || *s.Code != 0 || !strings.Contains(out, "done") || strings.Contains(out, "job control") || s.Window != 18990 {
		t.Errorf("%+v %q", s, out)
	}
	if _, err := os.Stat(filepath.Join(work, "made.txt")); err != nil {
		t.Error("did not run in the folder:", err)
	}

	id = add("wrong", "cd /does-not-exist\necho wrong")
	if err := m.Start(id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the end", func() bool { return status(m, id).Code != nil })
	if out, _ := m.Output(id); *status(m, id).Code == 0 || strings.Contains(out, "\nwrong") {
		t.Errorf("went on after a mistake: %q", out)
	}

	// The second process belongs to the first, as with npm start.
	sleep := `sh -c 'echo $$ > child; sleep 300; true'`
	if runtime.GOOS == "windows" {
		sleep = `powershell -Command "Set-Content child $PID; Start-Sleep 300"`
	}
	id = add("long", "cd '"+work+"'\n"+sleep)
	if err := m.Start(id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the child", func() bool { b, _ := os.ReadFile(filepath.Join(work, "child")); return len(b) > 0 })
	if err := m.Start(id); err == nil {
		t.Error("started twice")
	}
	again := open() // ServerDash was restarted
	if s := status(again, id); !s.Running {
		t.Errorf("forgot it: %+v", s)
	}
	if err := again.Stop(id); err != nil {
		t.Error(err)
	}
	if status(again, id).Running || status(m, id).Running {
		t.Error("still running")
	}
	if runtime.GOOS == "linux" {
		b, _ := os.ReadFile(filepath.Join(work, "child"))
		if _, err := os.Stat("/proc/" + strings.TrimSpace(string(b))); err == nil {
			t.Error("the child is still running")
		}
	}
	if err := again.Delete(id); err != nil {
		t.Error(err)
	}
}

func TestShorten(t *testing.T) {
	name := filepath.Join(t.TempDir(), "x.log")
	os.WriteFile(name, []byte(strings.Repeat("a", keepLog*2)+"end"), 0o600)
	shorten(name)
	if b, _ := os.ReadFile(name); len(b) != keepLog || !strings.HasSuffix(string(b), "end") {
		t.Error(len(b))
	}
}
