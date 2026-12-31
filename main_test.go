package main

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestOptions(t *testing.T) {
	prev, _ := parse([]string{"-data-dir", "/x", "-listen", "0.0.0.0:1", "-insecure-http"})
	if got := prev.settings(); len(got) != 2 || got[0] != [2]string{"listen", "0.0.0.0:1"} || got[1] != [2]string{"https", "false"} {
		t.Error(got)
	}
	o, _ := parse([]string{"title", "My server"})
	if !slices.Equal(o.rest, []string{"title", "My server"}) || o.settings() != nil || o.places() != nil {
		t.Errorf("%+v", o)
	}
	o.inherit(prev)
	if !slices.Equal(o.places(), []string{"-data-dir", absolute("/x")}) || o.configPath() != filepath.Join("/x", "config.conf") {
		t.Error(o.places(), o.configPath())
	}
	o, _ = parse([]string{"-config", "/c"})
	o.inherit(prev)
	if o.set["data-dir"] || o.configPath() != "/c" {
		t.Errorf("%+v", o)
	}
}
