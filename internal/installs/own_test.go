package installs

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func put(t *testing.T, dir, name, text string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCreateOwn(t *testing.T) {
	dir := t.TempDir()
	for _, tool := range []bool{false, true} {
		name := "My \"first\" app"
		if tool {
			name = "Tool 1"
		}
		to, err := Create(dir, name, tool, "guy")
		if err != nil {
			t.Fatal(err)
		}
		o, err := Load(to)
		if err != nil || o.Name != name || o.Tool != tool {
			t.Fatal(o, err)
		}
		if _, err := Create(dir, name, tool, "guy"); err == nil {
			t.Error("overwrote an app")
		}
	}
	for _, name := range []string{"", "Jellyfin", "media", "???", "1st", strings.Repeat("x", 31), "Immich redis"} {
		if _, err := Create(dir, name, false, "guy"); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
}

func TestLoadMistakes(t *testing.T) {
	for text, want := range map[string]string{
		`{"name": "x", "image": "a"}`:                                                           "",
		"{\n\"name\": \"x\"\n\"image\": \"a\"}":                                                 "line 3",
		"{\n\"name\": \"x\",\n\"image\": 5}":                                                    "line 3",
		`{"name": "x", "image": "a"`:                                                            "too early",
		`{"name": "x", "image": "a"} x`:                                                         "",
		`{"name": "x", "imgae": "a"}`:                                                           "imgae",
		`{"image": "a"}`:                                                                        "name",
		`{"name": "x"}`:                                                                         "web/index.html",
		`{"name": "x", "image": "--privileged"}`:                                                "image",
		`{"name": "x", "image": "a", "build": "."}`:                                             "either",
		`{"name": "x", "build": "../y"}`:                                                        "inside",
		`{"name": "x", "build": "."}`:                                                           "Dockerfile",
		`{"name": "x", "image": "a", "site": "javascript:alert(1)"}`:                            "https",
		`{"name": "x", "image": "a", "page": "web"}`:                                            "page",
		`{"name": "x", "image": "a", "env": {"A": "{nope}"}}`:                                   "nope",
		`{"name": "x", "image": "a", "folders": [{"name": "../..", "in": "/x"}]}`:               "folder",
		`{"name": "x", "image": "a", "folders": [{"server": "/a,readonly", "in": "/x"}]}`:       "comma",
		`{"name": "x", "image": "a", "permissions": ["all"]}`:                                   "permission",
		`{"name": "x", "image": "a", "fields": [{"key": "a", "label": "A", "type": "number"}]}`: "min",
		`{"name": "x", "image": "a", "services": [{"image": "b"}]}`:                             "service",
	} {
		dir := filepath.Join(t.TempDir(), "mine")
		put(t, dir, definitionFile, text)
		_, err := Load(dir)
		bad := want != "" || strings.HasSuffix(text, "} x")
		if (err != nil) != bad || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%s\n%v", text, err)
		}
	}
	dir := filepath.Join(t.TempDir(), "mine")
	put(t, dir, "web/index.html", "hi")
	put(t, dir, definitionFile, `{"name": "x", "commands": {"a": ["ls"]}}`)
	if _, err := Load(dir); runtime.GOOS != "windows" && err == nil {
		t.Error("commands without a user")
	}
}

// An installed app has to stay usable when its folder changes or is gone.
func TestOwnChanges(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "mine/app.json", `{"name": "Mine", "image": "a", "page": "web", "ports": [{"key": "web", "container": 80, "server": 45580}],
		"fields": [{"key": "word", "label": "Word", "default": "hi"}], "env": {"WORD": "{word}"}}`)
	open := func() *Manager {
		m, err := New(t.TempDir(), t.TempDir(), "127.0.0.1", 18800, &Folder{Dir: dir})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := open()
	look := func() Status {
		m.own.read = m.own.read.AddDate(-1, 0, 0)
		for _, s := range m.Overview().Apps {
			if s.ID == "mine" {
				return s
			}
		}
		return Status{}
	}
	if s := look(); s.Name != "Mine" || s.Installed || !s.Own || s.Category != OwnCategory {
		t.Fatalf("%+v", s)
	}
	r, err := m.check(m.current("mine"), Request{Values: map[string]string{"word": "yes"}, Ports: map[string]int{"web": 45580}}, Record{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.save("mine", &r); err != nil {
		t.Fatal(err)
	}
	if s := look(); !s.Installed || s.Changed || s.Values["word"] != "yes" || len(m.Windows()) != 1 {
		t.Fatalf("%+v", s)
	}
	put(t, dir, "mine/app.json", `{"name": "Mine 2", "image": "b"}`)
	if s := look(); !s.Changed || s.Name != "Mine 2" || len(m.Windows()) != 1 {
		t.Errorf("%+v", s)
	}
	put(t, dir, "mine/app.json", `{`)
	if s := look(); !s.Installed || s.Name != "Mine" {
		t.Errorf("lost an app with a mistake: %+v", s)
	}
	if _, p := m.own.List(); len(p) != 1 {
		t.Error("the mistake is not shown")
	}
	os.RemoveAll(filepath.Join(dir, "mine"))
	if s := look(); !s.Installed || s.Name != "Mine" {
		t.Errorf("lost an app without a folder: %+v", s)
	}
	if a, _, err := m.installed("mine"); err != nil || a.Services[0].Image != "a" {
		t.Error(a, err)
	}
}
