package store

import (
	"strings"
	"testing"

	"github.com/guyka2212/server-dashboard/internal/model"
)

func TestStore(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if a, err := s.Account(); err != nil || a.Check("", "") {
		t.Error("signed in without an account", err)
	}
	pw := RandomPassword()
	if err := s.SetAccount("anna", pw); err != nil || len(pw) < 16 {
		t.Fatal(err)
	}
	if a, err := s.Account(); err != nil || !a.Check("anna", pw) || a.Check("anna", pw+"x") || a.Check("bob", pw) || strings.Contains(a.Hash, pw) {
		t.Error("wrong answer for a username and password", err)
	}
	if s.SetAccount("anna", "") == nil || s.SetAccount(" ", pw) == nil || s.SetAccount("", pw) == nil {
		t.Error("accepted a bad username or password")
	}
	if err := s.SetAccount("anna", "1"); err != nil {
		t.Error("refused a short password", err)
	}
	if err := s.Update(func(d *Data) { d.Limits["x"] = Saved{Name: "X", Limit: model.Limit{CPUPercent: 5}} }); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.View(func(d *Data) {
		if d.Limits["x"].Limit.CPUPercent != 5 {
			t.Errorf("%+v", d)
		}
	})
}
