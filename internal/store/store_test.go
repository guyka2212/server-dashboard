package store

import (
	"testing"

	"github.com/guyka2212/server-dashboard/internal/model"
)

func TestStore(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.CheckPassword("") {
		t.Error("signed in without a password being set")
	}
	pw, err := s.GeneratePassword()
	if err != nil || len(pw) < 16 || !s.CheckPassword(pw) || s.CheckPassword(pw+"x") {
		t.Errorf("generated password: %v", err)
	}
	if again, _ := s.GeneratePassword(); again != "" {
		t.Error("replaced an existing password")
	}
	if s.SetPassword("short") == nil {
		t.Error("accepted a short password")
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
