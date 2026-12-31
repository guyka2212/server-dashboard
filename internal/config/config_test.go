package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTemplate(t *testing.T) {
	c, err := Parse("")
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:8787" || c.RefreshSeconds != 2 || !c.Terminal || !c.AllowLimits || c.Hide != nil || c.Secure() {
		t.Errorf("%+v", c)
	}
	for key := range c.setters() {
		if !strings.Contains(template, "\n"+key+" =") {
			t.Errorf("%s is missing in the template", key)
		}
	}
}

func TestParse(t *testing.T) {
	c, err := Parse("\ufeffLISTEN=0.0.0.0:9000\r\n# x\r\nhide = a b, c=d ,\r\nterminal = no\r\ntitle = Shop #1\r\n")
	if err != nil || c.Listen != "0.0.0.0:9000" || len(c.Hide) != 2 || c.Hide[1] != "c=d" || c.Terminal || c.Title != "Shop #1" || !c.Secure() {
		t.Errorf("%+v %v", c, err)
	}
	for in, want := range map[string]string{
		"\nport = 1": "line 2: there is no setting", "listen": "line 1: expected", "listen = 8787": "must be an address",
		"refresh_seconds = 0": "from 1 to 60", "gpu = maybe": "on or off", "gpu = on\ngpu = off": "already set in line 1",
		"tls_cert = x": "belong together", "https = x": "auto, on or off"} {
		if _, err := Parse(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", in, err)
		}
	}
}

func TestSet(t *testing.T) {
	name := filepath.Join(t.TempDir(), "sub", "config.conf")
	if err := Set(name, [2]string{"listen", "0.0.0.0:1"}, [2]string{"title", "X"}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(name)
	if want := strings.Replace(strings.Replace(template, "listen = 127.0.0.1:8787", "listen = 0.0.0.0:1", 1), "title =", "title = X", 1); string(b) != want {
		t.Errorf("got\n%s", b)
	}
	if Set(name, [2]string{"listen", "nope"}) == nil || Set(name, [2]string{"title", "a\nb"}) == nil || Set(name, [2]string{"nope", "1"}) == nil {
		t.Error("accepted a bad value")
	}
	if after, _ := os.ReadFile(name); string(after) != string(b) {
		t.Error("a bad value changed the file")
	}
	os.WriteFile(name, []byte("title = a"), 0o644) // no final line end, setting absent
	if err := Set(name, [2]string{"gpu", "off"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(name); string(b) != "title = a\ngpu = off\n" {
		t.Errorf("%q", b)
	}
}
