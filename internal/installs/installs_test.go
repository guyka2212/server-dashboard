package installs

import (
	"context"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCatalog(t *testing.T) {
	seen := map[string]bool{}
	hosts := map[string]string{}
	hole := regexp.MustCompile(`\{(\w+)\}`)
	for _, a := range Catalog {
		if seen[a.ID] || !regexp.MustCompile(`^[a-z][a-z0-9-]*$`).MatchString(a.ID) || a.ID == "media" || a.Name == "" || a.Text == "" || !strings.HasPrefix(a.Site, "https://") {
			t.Errorf("%s: bad entry", a.ID)
		}
		seen[a.ID] = true
		keys := map[string]bool{"tz": true}
		for _, f := range a.Fields {
			keys[f.Key] = true
			if f.Type == "select" && !slices.Contains(f.Options, f.Default) || f.Type == "number" && f.Max <= f.Min {
				t.Errorf("%s: bad field %s", a.ID, f.Key)
			}
		}
		for _, p := range a.Ports {
			at := p.Proto + strconv.Itoa(p.Host)
			if hosts[at] != "" {
				t.Errorf("%s and %s both suggest port %d", a.ID, hosts[at], p.Host)
			}
			hosts[at] = a.ID
		}
		if a.Web != "" && !slices.ContainsFunc(a.Ports, func(p Port) bool { return p.Key == a.Web }) {
			t.Errorf("%s: no port for the page", a.ID)
		}
		for i, s := range a.Services {
			if (i == 0) != (s.Name == "") {
				t.Errorf("%s: only the first service is the main one", a.ID)
			}
			for k, v := range s.Env {
				for _, m := range hole.FindAllStringSubmatch(v, -1) {
					if !keys[m[1]] {
						t.Errorf("%s: %s uses the unknown field %s", a.ID, k, m[1])
					}
				}
			}
		}
	}
}

func manager(t *testing.T) *Manager {
	t.Helper()
	m, err := New(t.TempDir(), t.TempDir(), "127.0.0.1", 18800, nil)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestCheck(t *testing.T) {
	m := manager(t)
	mc := find("minecraft")
	good := func() Request {
		return Request{Values: map[string]string{"eula": "true", "type": "PAPER", "version": "LATEST", "memory": "2", "players": "5", "difficulty": "easy"}, Ports: map[string]int{"game": 45565}}
	}
	if _, err := m.check(mc, good(), Record{}, false); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"eula": "false", "type": "x", "memory": "0", "players": "many", "version": "", "motd": "a\nb"} {
		in := good()
		in.Values[k] = v
		if _, err := m.check(mc, in, Record{}, false); err == nil {
			t.Errorf("accepted %s = %q", k, v)
		}
	}
	in := good()
	in.Ports["game"] = 0
	if _, err := m.check(mc, in, Record{}, false); err == nil {
		t.Error("accepted port 0")
	}

	// Passwords: made up, never sent back, and kept when the field is empty.
	db := find("mysql")
	r, err := m.check(db, Request{Ports: map[string]int{"db": 43306}}, Record{}, false)
	if err != nil || len(r.Values["password"]) < 20 {
		t.Fatal(r, err)
	}
	again, err := m.check(db, Request{Values: map[string]string{"password": "new"}, Ports: map[string]int{"db": 43306}}, r, true)
	if err != nil || again.Values["password"] != r.Values["password"] {
		t.Error("changed a password that is fixed", err)
	}
	if err := m.save("mysql", &r); err != nil {
		t.Fatal(err)
	}
	for _, s := range m.Overview().Apps {
		if _, ok := s.Values["password"]; ok {
			t.Error("the overview contains a password")
		}
	}
	args, env, err := m.create(db, db.Services[0], r, false)
	if line := strings.Join(args, " "); err != nil || strings.Contains(line, r.Values["password"]) || !strings.Contains(line, "-p 127.0.0.1:43306:3306/tcp") {
		t.Error(line, err)
	}
	if !slices.Contains(env, "MYSQL_ROOT_PASSWORD="+r.Values["password"]) {
		t.Error("the password is missing")
	}
	reopened, err := New(m.dataDir, m.dir, "", 1, nil)
	if got, ok := reopened.record("mysql"); err != nil || !ok || got.Ports["db"] != 43306 {
		t.Error("not saved", err)
	}
	for _, f := range []error{m.Install("nope", Request{}), m.Remove("nope", true), m.Run("jellyfin", "start"), m.Command("mysql", "x"), m.Run("mysql", "rm")} {
		if f == nil {
			t.Error("accepted a bad request")
		}
	}
}

func TestPlain(t *testing.T) {
	if got := Plain("\x1b[32mok\x1b[0m\r\npulling 1%\rpulling 2%\rdone\nx\x07"); got != "ok\ndone\nx" {
		t.Errorf("%q", got)
	}
}

func wait(t *testing.T, m *Manager, id string) Status {
	t.Helper()
	for range 1200 {
		for _, s := range m.Overview().Apps {
			if s.ID == id && s.Action == "" {
				return s
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatal(id, "takes too long")
	return Status{}
}

// Installs the apps named in SERVERDASH_TEST_INSTALLS with the real Docker.
func TestInstalls(t *testing.T) {
	ids := strings.Fields(os.Getenv("SERVERDASH_TEST_INSTALLS"))
	if len(ids) == 0 {
		t.Skip("SERVERDASH_TEST_INSTALLS is not set")
	}
	m := manager(t)
	// "my-app" is the one that "serverdash app new" makes.
	m.own = &Folder{Dir: t.TempDir()}
	if _, err := Create(m.own.Dir, "My app", false, ""); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		a := m.current(id)
		in := Request{Values: map[string]string{}}
		for _, f := range a.Fields {
			in.Values[f.Key] = f.Default
			if f.Type == "check" {
				in.Values[f.Key] = "true"
			}
		}
		var err error
		if in.Ports, err = m.Suggest(id); err != nil {
			t.Fatal(err)
		}
		if err := m.Install(id, in); err != nil {
			t.Errorf("%s: %v", id, err)
			continue
		}
		if s := wait(t, m, id); s.Error != "" || !s.Installed {
			t.Errorf("%s: %+v", id, s)
			continue
		}
		t.Cleanup(func() {
			m.Remove(id, true)
			if s := wait(t, m, id); s.Error != "" || s.Installed {
				t.Errorf("remove %s: %+v", id, s)
			}
		})
		if a.Web == "" {
			continue
		}
		url := "http://127.0.0.1:" + strconv.Itoa(in.Ports[a.Web]) + a.Path
		code, body := 0, ""
		for i := range 90 {
			if s := wait(t, m, id); i > 5 && s.State == "broken" {
				break
			}
			if r, err := http.Get(url); err == nil {
				b, _ := io.ReadAll(r.Body)
				r.Body.Close()
				if code, body = r.StatusCode, string(b); code == 200 {
					break
				}
			}
			time.Sleep(time.Second)
		}
		if code != 200 || !strings.Contains(strings.ToLower(body), "<html") {
			logs, _, _, _ := m.Logs(context.Background(), id)
			t.Errorf("%s: status %d\n%s", id, code, logs[max(0, len(logs)-1500):])
		} else {
			t.Logf("%s answers", id)
		}
	}

	// A change that fails must leave the app as it was.
	a := m.current(ids[0])
	before, _ := m.record(a.ID)
	broken := *a
	broken.Services = slices.Clone(a.Services)
	broken.Services[0].Image = "serverdash.invalid/none:none"
	if err := m.replace(context.Background(), &broken, before, func(string) {}); err == nil {
		t.Error("no error for an image that does not exist")
	}
	m.look(true)
	if s := wait(t, m, a.ID); s.State == "broken" || s.State == "stopped" {
		t.Errorf("not put back: %+v", s)
	}
	if err := m.Update(a.ID); err != nil {
		t.Error(err)
	}
	if s := wait(t, m, a.ID); s.Error != "" || s.State == "broken" || s.State == "stopped" {
		t.Errorf("update: %+v", s)
	}
}
