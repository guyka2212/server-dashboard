package monitor

import (
	"cmp"
	"log"
	"maps"
	"slices"

	"github.com/guyka2212/server-dashboard/internal/model"
	"github.com/guyka2212/server-dashboard/internal/store"
)

// Port is a line of the list of ports, the same as in "serverdash id list".
type Port struct {
	ID   int    `json:"id"`
	Port uint32 `json:"port"`
	Name string `json:"name"`
	Open bool   `json:"open"`
}

// namePorts gives every port an ID and the apps the names the user chose. It
// returns the ports in use and those with a name.
func (m *Monitor) namePorts(apps []*model.App) []Port {
	dir := m.store.Dir()
	names, err := store.PortNames(dir)
	if err != nil {
		log.Print("read the names of ports: ", err)
		return nil
	}
	for _, a := range apps {
		var newest int64
		for _, p := range a.Ports {
			if n, ok := names[p]; ok && n.Set > newest {
				a.Label, newest = n.Name, n.Set
			}
		}
	}
	if m.portIDs == nil {
		ids, err := store.Ports(dir)
		if err != nil { // never replace them, they are meant to last
			log.Print("read the IDs of ports: ", err)
			return nil
		}
		m.portIDs = ids
	}
	next := numberPorts(m.portIDs, apps)
	if m.OwnPorts != nil {
		for port, name := range m.OwnPorts() {
			if p, ok := next[port]; ok {
				p.App, p.Detail = name, "Shown by ServerDash"
				next[port] = p
			}
		}
	}
	if !maps.Equal(next, m.portIDs) {
		if err := store.SavePorts(dir, next); err != nil {
			log.Print("save the IDs of ports: ", err)
			return nil // try again next time
		}
		m.portIDs = next
	}
	open := map[uint32]bool{}
	for _, a := range apps {
		a.PortIDs = make(map[uint32]int, len(a.Ports))
		for _, p := range a.Ports {
			a.PortIDs[p], open[p] = next[p].ID, true
		}
	}
	list := []Port{}
	for port, p := range next {
		name := names[port].Name
		if name == "" && !open[port] {
			continue
		}
		list = append(list, Port{p.ID, port, cmp.Or(name, p.App), open[port]})
	}
	slices.SortFunc(list, func(a, b Port) int { return cmp.Compare(a.ID, b.ID) })
	return list
}

// numberPorts adds new ports. A port keeps its ID forever, also while nothing
// uses it, and no other port gets that ID.
func numberPorts(old map[uint32]store.Port, apps []*model.App) map[uint32]store.Port {
	owner := map[uint32]*model.App{}
	for _, a := range apps {
		for _, p := range a.Ports {
			// Docker's own helper listens on the port of a container, too.
			if o := owner[p]; o == nil || a.Mine && !o.Mine {
				owner[p] = a
			}
		}
	}
	next, last := map[uint32]store.Port{}, 0
	for port, p := range old {
		next[port], last = p, max(last, p.ID)
	}
	// The user's own apps get the low numbers.
	order := slices.SortedFunc(maps.Keys(owner), func(a, b uint32) int {
		if owner[a].Mine != owner[b].Mine {
			if owner[a].Mine {
				return -1
			}
			return 1
		}
		return int(a) - int(b)
	})
	for _, port := range order {
		p := next[port]
		if p.ID == 0 {
			last++
			p.ID = last
		}
		p.App, p.Detail = owner[port].Name, owner[port].Detail
		next[port] = p
	}
	return next
}
