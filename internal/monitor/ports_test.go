package monitor

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/guyka2212/server-dashboard/internal/model"
	"github.com/guyka2212/server-dashboard/internal/store"
)

func TestPorts(t *testing.T) {
	m, _, _ := setup(t)
	dir := m.store.Dir()
	ssh := &model.App{Name: "sshd", Ports: []uint32{22}}
	shop := &model.App{Name: "shop", Ports: []uint32{3000, 3001}, Mine: true}
	ids := func(want map[uint32]int) {
		t.Helper()
		got, err := store.Ports(dir)
		if err != nil || len(got) != len(want) {
			t.Fatalf("%+v %v", got, err)
		}
		for port, id := range want {
			if got[port].ID != id {
				t.Errorf("port %d: %+v, want ID %d", port, got[port], id)
			}
		}
	}
	m.namePorts([]*model.App{ssh, shop})
	ids(map[uint32]int{3000: 1, 3001: 2, 22: 3})

	if len(shop.PortIDs) != 2 || shop.PortIDs[3000] != 1 || shop.PortIDs[3001] != 2 {
		t.Error(shop.PortIDs)
	}

	// Names, the newest wins; at most 30 characters, not bytes.
	long := strings.Repeat("א", 30)
	if p, err := store.NamePort(dir, 1, " "+long+" "); err != nil || p != 3000 {
		t.Fatal(p, err)
	}
	for _, bad := range []string{long + "x", "a\nb", "a\x1b[31m", "\xff"} {
		if _, err := store.NamePort(dir, 1, bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err := store.NamePort(dir, 9, "x"); err == nil {
		t.Error("accepted an unknown ID")
	}
	if got, want := m.namePorts(nil), []Port{{1, 3000, long, false}}; !slices.Equal(got, want) {
		t.Errorf("only the port with a name stays on the list: %+v", got)
	}
	if got, want := m.namePorts([]*model.App{shop}), []Port{{1, 3000, long, true}, {2, 3001, "shop", true}}; !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
	if shop.Label != long || shop.Title() != long || ssh.Title() != "sshd" {
		t.Errorf("%+v", shop)
	}
	time.Sleep(time.Millisecond)
	store.NamePort(dir, 2, "API")
	m.namePorts([]*model.App{shop})
	if shop.Label != "API" {
		t.Error(shop.Label)
	}
	store.NamePort(dir, 2, "")

	// IDs last: after a restart, while closed, and when the port comes back.
	m.portIDs = nil
	m.namePorts(nil)
	ids(map[uint32]int{3000: 1, 3001: 2, 22: 3})
	db := &model.App{Name: "db", Ports: []uint32{5432}, Mine: true}
	m.namePorts([]*model.App{db})
	m.portIDs = nil
	m.namePorts([]*model.App{ssh, shop, db})
	ids(map[uint32]int{3000: 1, 3001: 2, 22: 3, 5432: 4})
}
