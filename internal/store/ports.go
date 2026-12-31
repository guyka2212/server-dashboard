package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The running dashboard writes ports.json, and the command line only writes
// names.json. So neither can overwrite what the other one just saved.
const (
	portsFile = "ports.json"
	namesFile = "names.json"
)

// MaxPortName is how many characters a name may have.
const MaxPortName = 30

// Port is a port that an app listens on, or once did.
type Port struct {
	ID     int    `json:"id"`
	App    string `json:"app"`
	Detail string `json:"detail"`
}

// PortName is a name the user chose. The newest one counts for an app that
// has several.
type PortName struct {
	Name string `json:"name"`
	Set  int64  `json:"set"` // Unix time in nanoseconds
}

func readMap[V any](dir, file string) (map[uint32]V, error) {
	m := map[uint32]V{}
	b, err := os.ReadFile(filepath.Join(dir, file))
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err == nil {
		if err = json.Unmarshal(b, &m); err != nil {
			err = fmt.Errorf("%s is damaged: %w", file, err)
		}
	}
	return m, err
}

func writeMap[V any](dir, file string, m map[uint32]V) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(dir, file), b)
}

// Ports returns the known ports.
func Ports(dir string) (map[uint32]Port, error) { return readMap[Port](dir, portsFile) }

// SavePorts replaces the known ports.
func SavePorts(dir string, m map[uint32]Port) error { return writeMap(dir, portsFile, m) }

// PortNames returns the names the user chose, by port.
func PortNames(dir string) (map[uint32]PortName, error) { return readMap[PortName](dir, namesFile) }

// NamePort sets the name for the port with this ID and returns the port. An
// empty name removes it.
func NamePort(dir string, id int, name string) (uint32, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n > MaxPortName {
		return 0, fmt.Errorf("the name has %d characters; %d is the most", n, MaxPortName)
	}
	if !utf8.ValidString(name) || strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return 0, errors.New("the name contains characters that cannot be shown")
	}
	ports, err := Ports(dir)
	if err != nil {
		return 0, err
	}
	for port, p := range ports {
		if p.ID != id {
			continue
		}
		names, err := PortNames(dir)
		if err != nil {
			return 0, err
		}
		if name == "" {
			delete(names, port)
		} else {
			names[port] = PortName{name, time.Now().UnixNano()}
		}
		return port, writeMap(dir, namesFile, names)
	}
	return 0, fmt.Errorf(`there is no ID %d; "serverdash id list" shows them`, id)
}
