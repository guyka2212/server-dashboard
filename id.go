package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"

	psnet "github.com/shirou/gopsutil/v4/net"

	"github.com/guyka2212/server-dashboard/internal/procs"
	"github.com/guyka2212/server-dashboard/internal/store"
)

// portIDs is "serverdash id list" and "serverdash id set ID NAME".
func portIDs(o *options, fl *flag.FlagSet) error {
	ports, err := store.Ports(o.dataDir)
	if !procs.Elevated() && (errors.Is(err, fs.ErrPermission) || err == nil && len(ports) == 0) {
		return errors.New("run this as root (sudo serverdash id ...) or administrator")
	}
	if err != nil {
		return err
	}
	switch {
	case len(o.rest) == 0 || len(o.rest) == 1 && o.rest[0] == "list":
		return listPorts(o.dataDir, ports)
	case len(o.rest) >= 3 && o.rest[0] == "set":
		id, err := strconv.Atoi(o.rest[1])
		if err != nil {
			return fmt.Errorf(`%q is not an ID; "serverdash id list" shows them`, o.rest[1])
		}
		name := strings.TrimSpace(strings.Join(o.rest[2:], " "))
		port, err := store.NamePort(o.dataDir, id, name)
		if err != nil {
			return err
		}
		if name == "" {
			fmt.Printf("ID %d (port %d) has its original name again.\n", id, port)
		} else {
			fmt.Printf("ID %d (port %d) is now called %q. The website shows it in a few seconds.\n", id, port, name)
		}
		return nil
	}
	fl.Usage()
	os.Exit(2)
	return nil
}

func listPorts(dir string, ports map[uint32]store.Port) error {
	if len(ports) == 0 {
		fmt.Println("No ports are known yet. Start ServerDash with \"serverdash start\" and try again after a few seconds.")
		return nil
	}
	names, err := store.PortNames(dir)
	if err != nil {
		return err
	}
	conns, err := psnet.Connections("tcp")
	if err != nil {
		return err
	}
	open := map[uint32]bool{}
	for _, c := range conns {
		if c.Status == "LISTEN" {
			open[c.Laddr.Port] = true
		}
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "ID\tPORT\tNAME\tPROGRAM")
	for _, port := range slices.SortedFunc(maps.Keys(ports), func(a, b uint32) int { return cmp.Compare(ports[a].ID, ports[b].ID) }) {
		p, name := ports[port], names[port].Name
		if !open[port] && name == "" {
			continue
		}
		if name == "" {
			name = p.App
		}
		detail := p.Detail
		if !open[port] {
			detail = "not running"
		}
		fmt.Fprintf(w, "%d\t%d\t%s\t%s\n", p.ID, port, printable(name), printable(detail))
	}
	return w.Flush()
}

// printable makes text that other programs chose safe for a terminal.
func printable(s string) string {
	r := []rune(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, s))
	if len(r) > 60 {
		return string(r[:59]) + "…"
	}
	return string(r)
}
