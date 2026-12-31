// Package shortcuts runs commands that the user saved under a name.
package shortcuts

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/shirou/gopsutil/v4/process"

	"github.com/guyka2212/server-dashboard/internal/store"
)

// InputError is a mistake of the user, not of the server.
type InputError string

func (e InputError) Error() string { return string(e) }

const errGone = InputError("This shortcut does not exist any more.")

// Shortcut is a name for some commands.
type Shortcut struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Commands string `json:"commands"`
	User     string `json:"user"`           // account on the server that runs them
	Port     int    `json:"port,omitempty"` // of the web page it starts
}

func file(dir string) string { return filepath.Join(dir, "shortcuts.json") }

func load(name string, v any) error {
	b, err := os.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func write(name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteFile(name, b)
}

// List returns the shortcuts, sorted by name.
func List(dir string) ([]Shortcut, error) {
	list := []Shortcut{}
	err := load(file(dir), &list)
	slices.SortStableFunc(list, func(a, b Shortcut) int {
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return list, err
}

// Check corrects small things and finds mistakes. It does not look at the user.
func (s *Shortcut) Check() error {
	s.Name = strings.TrimSpace(s.Name)
	s.Commands = strings.TrimSpace(strings.ReplaceAll(s.Commands, "\r\n", "\n"))
	bad := func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }
	switch {
	case s.Name == "" || utf8.RuneCountInString(s.Name) > 30 || strings.ContainsFunc(s.Name, unicode.IsControl):
		return InputError("Choose a name with at most 30 characters.")
	case s.Commands == "":
		return InputError("Write at least one command.")
	case len(s.Commands) > 20_000 || strings.ContainsFunc(s.Commands, bad):
		return InputError("These commands cannot be saved: they are too long or contain special characters.")
	case s.Port < 0 || s.Port > 65535:
		return InputError("The port is a number from 1 to 65535.")
	}
	return nil
}

// Save adds a shortcut, or changes the one with the same ID.
func Save(dir string, s Shortcut) (Shortcut, error) {
	if err := s.Check(); err != nil {
		return s, err
	}
	if err := checkUser(s.User); err != nil {
		return s, err
	}
	list, err := List(dir)
	if err != nil {
		return s, err
	}
	at := slices.IndexFunc(list, func(o Shortcut) bool { return o.ID == s.ID })
	if s.ID != "" && at < 0 {
		return s, errGone
	}
	if slices.ContainsFunc(list, func(o Shortcut) bool { return o.ID != s.ID && strings.EqualFold(o.Name, s.Name) }) {
		return s, InputError("There is already a shortcut with this name.")
	}
	if s.ID == "" {
		if len(list) >= 200 {
			return s, InputError("There are too many shortcuts.")
		}
		s.ID = strings.ToLower(rand.Text()[:10])
		list = append(list, s)
	} else {
		list[at] = s
	}
	return s, write(file(dir), list)
}

// Delete removes a shortcut. It does not stop what it started.
func Delete(dir, id string) error {
	list, err := List(dir)
	if err != nil {
		return err
	}
	next := slices.DeleteFunc(slices.Clone(list), func(s Shortcut) bool { return s.ID == id })
	if len(next) == len(list) {
		return errGone
	}
	return write(file(dir), next)
}

// run is the last time a shortcut was started.
type run struct {
	PID     int32     `json:"pid,omitempty"`
	Created int64     `json:"created,omitempty"` // of the process, so that another one with its number is not mistaken for it
	Started time.Time `json:"started,omitzero"`
	Code    *int      `json:"code,omitempty"`
	Window  int       `json:"window,omitempty"`
}

func (r run) running() bool {
	if r.PID == 0 || r.Code != nil {
		return false
	}
	p, err := process.NewProcess(r.PID)
	if err != nil {
		return false
	}
	at, err := p.CreateTime()
	return err == nil && at == r.Created
}

// Manager starts and stops shortcuts. What it started goes on when ServerDash
// restarts.
type Manager struct {
	dir      string
	freePort func(used map[int]bool) int

	mu   sync.Mutex
	runs map[string]run
}

// New reads what was started before. freePort finds a port for a window.
func New(dir string, freePort func(used map[int]bool) int) (*Manager, error) {
	m := &Manager{dir: dir, freePort: freePort, runs: map[string]run{}}
	if err := os.MkdirAll(filepath.Join(dir, "shortcuts"), 0o700); err != nil {
		return nil, err
	}
	return m, load(m.runsFile(), &m.runs)
}

func (m *Manager) runsFile() string           { return filepath.Join(m.dir, "shortcut-runs.json") }
func (m *Manager) path(id, ext string) string { return filepath.Join(m.dir, "shortcuts", id+ext) }

func (m *Manager) save() {
	if err := write(m.runsFile(), m.runs); err != nil {
		log.Print("shortcuts: ", err)
	}
}

// Status is a shortcut as the page shows it.
type Status struct {
	Shortcut
	Running bool      `json:"running"`
	Started time.Time `json:"started,omitzero"`
	Code    *int      `json:"code,omitempty"` // how it ended, if that is known
	Window  int       `json:"-"`
}

// Status returns all shortcuts, and gives those with a page a window.
func (m *Manager) Status() ([]Status, error) {
	list, err := List(m.dir)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	changed, known, used := false, map[string]bool{}, map[int]bool{}
	for _, s := range list {
		known[s.ID] = true
	}
	for id, r := range m.runs {
		used[r.Window] = true
		if !known[id] && !r.running() { // deleted
			delete(m.runs, id)
			os.Remove(m.path(id, ".log"))
			os.Remove(m.path(id, ".ps1"))
			changed = true
		}
	}
	out := []Status{}
	for _, s := range list {
		r := m.runs[s.ID]
		if s.Port > 0 && r.Window == 0 && m.freePort != nil {
			if r.Window = m.freePort(used); r.Window > 0 {
				used[r.Window], changed = true, true
				m.runs[s.ID] = r
			}
		}
		st := Status{Shortcut: s, Running: r.running(), Started: r.Started, Code: r.Code}
		if s.Port > 0 {
			st.Window = r.Window
		}
		out = append(out, st)
	}
	if changed {
		m.save()
	}
	return out, nil
}

func (m *Manager) find(id string) (Shortcut, error) {
	list, err := List(m.dir)
	if err != nil {
		return Shortcut{}, err
	}
	for _, s := range list {
		if s.ID == id {
			return s, nil
		}
	}
	return Shortcut{}, errGone
}

// Save adds or changes a shortcut.
func (m *Manager) Save(s Shortcut) (Shortcut, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return Save(m.dir, s)
}

// Start runs a shortcut.
func (m *Manager) Start(id string) error {
	s, err := m.find(id)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.runs[id]
	if r.running() {
		return InputError(s.Name + " is already running.")
	}
	os.Remove(m.path(id, ".log"))
	out, err := os.OpenFile(m.path(id, ".log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	cmd, err := command(s, m.path(id, ".ps1"), out)
	if err != nil {
		return err
	}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		return err
	}
	r = run{PID: int32(cmd.Process.Pid), Started: time.Now(), Window: r.Window}
	if p, err := process.NewProcess(r.PID); err == nil {
		r.Created, _ = p.CreateTime()
	}
	m.runs[id] = r
	m.save()
	go func() {
		cmd.Wait()
		m.mu.Lock()
		defer m.mu.Unlock()
		if now := m.runs[id]; now.PID == r.PID && now.Created == r.Created {
			code := cmd.ProcessState.ExitCode()
			now.Code = &code
			m.runs[id] = now
			m.save()
		}
	}()
	return nil
}

// Stop ends everything a shortcut started. It may take a few seconds.
func (m *Manager) Stop(id string) error {
	m.mu.Lock()
	r := m.runs[id]
	m.mu.Unlock()
	if !r.running() {
		return nil
	}
	return stop(int(r.PID), func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.runs[id].running()
	})
}

// Delete stops a shortcut and removes it.
func (m *Manager) Delete(id string) error {
	if _, err := m.find(id); err != nil {
		return err
	}
	if err := m.Stop(id); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return Delete(m.dir, id)
}

const (
	maxLog  = 5 << 20
	keepLog = 100_000
)

// noise is what bash says when it has no terminal. It means nothing here.
var noise = regexp.MustCompile(`(?m)^\S*bash: (cannot set terminal process group|no job control in this shell).*\n`)

// Output returns the last part of what a shortcut printed.
func (m *Manager) Output(id string) (string, error) {
	if _, err := m.find(id); err != nil {
		return "", err
	}
	b, err := tail(m.path(id, ".log"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return noise.ReplaceAllString(string(b), ""), err
}

func tail(name string) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil {
		return nil, err
	}
	b := make([]byte, min(i.Size(), keepLog))
	n, err := f.ReadAt(b, i.Size()-int64(len(b)))
	if n > 0 {
		err = nil
	}
	return b[:n], err
}

// Run keeps the files with the output small until stop is closed.
func (m *Manager) Run(stop <-chan struct{}) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		names, _ := filepath.Glob(m.path("*", ".log"))
		for _, n := range names {
			if i, err := os.Stat(n); err == nil && i.Size() > maxLog {
				shorten(n)
			}
		}
	}
}

// shorten keeps the end of a file that a program is still adding to.
func shorten(name string) {
	b, err := tail(name)
	if err == nil {
		err = os.Truncate(name, 0)
	}
	if err == nil {
		var f *os.File
		if f, err = os.OpenFile(name, os.O_WRONLY|os.O_APPEND, 0); err == nil {
			_, err = f.Write(b)
			f.Close()
		}
	}
	if err != nil {
		log.Print("shorten the output of a shortcut: ", err)
	}
}
