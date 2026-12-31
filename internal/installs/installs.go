package installs

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/guyka2212/server-dashboard/internal/procs"
	"github.com/guyka2212/server-dashboard/internal/store"
)

// InputError is a mistake of the user, not of the server.
type InputError string

func (e InputError) Error() string { return string(e) }

// Record is what is remembered about an installed app.
type Record struct {
	Values map[string]string `json:"values"`
	Ports  map[string]int    `json:"ports"`
	Public bool              `json:"public"`
	Window int               `json:"window,omitempty"` // the port ServerDash shows the page on
	// Definition is the app.json of an app that the user made, as it was when
	// the app was installed.
	Definition string `json:"definition,omitempty"`
}

type job struct {
	action, step, err string
	running           bool
}

type console struct {
	text    string
	running bool
}

// Manager installs and runs the apps.
type Manager struct {
	dataDir, dir string
	host         string // address the windows listen on
	firstPort    int
	changed      func()
	own          *Folder // may be nil

	mu       sync.Mutex
	records  map[string]Record
	pending  map[string]Record // being installed; their ports are taken
	jobs     map[string]*job
	consoles map[string]*console

	installMu sync.Mutex

	seenMu sync.Mutex
	seen   time.Time
	engine Engine
	list   []container
}

// DefaultDir is where the apps keep their files.
func DefaultDir() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(os.Getenv("ProgramData"), "ServerDash", "apps")
	}
	return "/srv/serverdash"
}

// New reads which apps are installed. own are the apps of the user, or nil.
func New(dataDir, dir, host string, firstPort int, own *Folder) (*Manager, error) {
	if dir == "" {
		dir = DefaultDir()
	}
	m := &Manager{dataDir: dataDir, dir: dir, host: host, firstPort: firstPort, own: own, changed: func() {},
		records: map[string]Record{}, pending: map[string]Record{}, jobs: map[string]*job{}, consoles: map[string]*console{}}
	b, err := os.ReadFile(m.file())
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &m.records)
	}
	return m, err
}

// OnChange sets what is called after an app was installed or removed.
func (m *Manager) OnChange(f func()) { m.changed = f }

func (m *Manager) file() string { return filepath.Join(m.dataDir, "installs.json") }

// save stores the record of an app, or removes it if r is nil.
func (m *Manager) save(id string, r *Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := map[string]Record{}
	for k, v := range m.records {
		next[k] = v
	}
	if r == nil {
		delete(next, id)
	} else {
		next[id] = *r
	}
	b, err := json.MarshalIndent(next, "", "  ")
	if err == nil {
		err = store.WriteFile(m.file(), b)
	}
	if err == nil {
		m.records = next
	}
	return err
}

func (m *Manager) record(id string) (Record, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.records[id]
	return r, ok
}

// current returns the app as it would be installed now.
func (m *Manager) current(id string) *App {
	if a := find(id); a != nil {
		return a
	}
	if o := m.own.Get(id); o != nil && !o.Tool {
		return &o.App
	}
	return nil
}

// app returns the app that belongs to a record.
func (m *Manager) app(id string, r Record) *App {
	if r.Definition != "" {
		dir := ""
		if m.own != nil {
			dir = m.own.Dir
		}
		return restore(id, dir, r.Definition)
	}
	return find(id)
}

func (m *Manager) installed(id string) (*App, Record, error) {
	r, ok := m.record(id)
	if !ok {
		return nil, r, errNotInstalled
	}
	if a := m.app(id, r); a != nil {
		return a, r, nil
	}
	return nil, r, errNotInstalled
}

// Window is a page that ServerDash shows for an app.
type Window struct {
	App    string
	Title  string
	Listen string
	Target string
	Path   string
	Tool   bool // ServerDash itself serves the page
}

// Windows lists the pages of all installed apps.
func (m *Manager) Windows() []Window {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Window
	for id, r := range m.records {
		if a := m.app(id, r); a != nil && a.Web != "" && r.Window > 0 {
			out = append(out, Window{App: id, Title: a.Name, Listen: net.JoinHostPort(m.host, strconv.Itoa(r.Window)),
				Target: net.JoinHostPort("127.0.0.1", strconv.Itoa(r.Ports[a.Web])), Path: "/" + strings.TrimPrefix(a.Path, "/")})
		}
	}
	return out
}

// PortField is a port the user can choose.
type PortField struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Proto   string `json:"proto"`
	Default int    `json:"default"`
}

// Status is an app as the page shows it.
type Status struct {
	App
	Ports     []PortField       `json:"ports"`
	Installed bool              `json:"installed"`
	State     string            `json:"state,omitempty"` // running, starting, stopped or broken
	Detail    string            `json:"detail,omitempty"`
	HasPage   bool              `json:"has_page"`
	Console   bool              `json:"console"`
	Folder    string            `json:"folder,omitempty"`
	Media     string            `json:"media,omitempty"`
	Values    map[string]string `json:"values,omitempty"`
	Chosen    map[string]int    `json:"chosen,omitempty"`
	IsPublic  bool              `json:"is_public"`
	Logo      bool              `json:"logo,omitempty"`
	Changed   bool              `json:"changed,omitempty"` // app.json is not the one that was installed
	Action    string            `json:"action,omitempty"`  // what is being done
	Step      string            `json:"step,omitempty"`
	Error     string            `json:"error,omitempty"`
}

// Overview is the whole page.
type Overview struct {
	Docker Engine   `json:"docker"`
	Action string   `json:"action,omitempty"` // Docker itself is being installed
	Step   string   `json:"step,omitempty"`
	Error  string   `json:"error,omitempty"`
	Apps   []Status `json:"apps"`
}

func (m *Manager) look(force bool) (Engine, []container) {
	m.seenMu.Lock()
	defer m.seenMu.Unlock()
	if force || time.Since(m.seen) > 4*time.Second {
		m.engine, m.list = CheckEngine(), nil
		if m.engine.OK {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			var err error
			if m.list, err = containers(ctx); err != nil {
				m.engine = Engine{Reason: "Docker does not answer: " + err.Error()}
			}
		}
		m.seen = time.Now()
	}
	return m.engine, m.list
}

// Overview describes all apps. It leaves out secrets.
func (m *Manager) Overview() Overview {
	e, list := m.look(false)
	m.mu.Lock()
	defer m.mu.Unlock()
	o := Overview{Docker: e}
	if j := m.jobs[""]; j != nil {
		o.Error = j.err
		if j.running {
			o.Action, o.Step = j.action, j.step
		}
	}
	apps, logo := slices.Clone(Catalog), map[string]bool{}
	list2, _ := m.own.List()
	for _, own := range list2 {
		if !own.Tool {
			apps, logo[own.ID] = append(apps, own.App), own.Logo != ""
		}
	}
	for id, r := range m.records { // its folder is gone or has a mistake
		if !slices.ContainsFunc(apps, func(a App) bool { return a.ID == id }) {
			if a := m.app(id, r); a != nil {
				apps = append(apps, *a)
			}
		}
	}
	slices.SortStableFunc(apps[len(Catalog):], func(a, b App) int { return strings.Compare(a.ID, b.ID) })
	for _, a := range apps {
		r, ok := m.records[a.ID]
		s := Status{App: a, Installed: ok, HasPage: a.Web != "", Console: len(a.Command) > 0, Ports: []PortField{}}
		if s.Fields == nil {
			s.Fields = []Field{}
		}
		for _, p := range a.Ports {
			s.Ports = append(s.Ports, PortField{p.Key, p.Label, p.Proto, p.Host})
		}
		for _, sv := range a.Services {
			for _, v := range sv.Volumes {
				if v.Dir == "/media" {
					s.Media = m.media()
				}
			}
		}
		s.Logo, s.Changed = logo[a.ID], ok && a.Definition != r.Definition
		if ok {
			was := &a
			if s.Changed {
				was = cmp.Or(m.app(a.ID, r), was)
			}
			s.State, s.Detail = state(*was, list, e.OK)
			s.Folder, s.Chosen, s.IsPublic = filepath.Join(m.dir, a.ID), r.Ports, r.Public
			s.Values = map[string]string{}
			for _, f := range a.Fields {
				if f.Type != "password" {
					s.Values[f.Key] = r.Values[f.Key]
				}
			}
		}
		if j := m.jobs[a.ID]; j != nil {
			s.Error = j.err
			if j.running {
				s.Action, s.Step = j.action, j.step
			}
		}
		o.Apps = append(o.Apps, s)
	}
	return o
}

func state(a App, list []container, ok bool) (string, string) {
	if !ok {
		return "stopped", "Docker is not running"
	}
	n, worst, detail := 0, "running", ""
	for _, c := range list {
		if c.App != a.ID {
			continue
		}
		n++
		s := "running"
		switch {
		case c.State == "restarting":
			s = "broken"
		case c.State != "running":
			s = "stopped"
		case strings.Contains(c.Status, "health: starting"):
			s = "starting"
		case strings.Contains(c.Status, "unhealthy"):
			s = "broken"
		}
		rank := []string{"running", "starting", "stopped", "broken"}
		if slices.Index(rank, s) > slices.Index(rank, worst) {
			worst = s
		}
		if c.Service == "" {
			detail = c.Status
		}
	}
	if n < len(a.Services) {
		return "broken", "A part of the app is missing. Save its settings to repair it."
	}
	return worst, detail
}

// Secrets returns the passwords of an installed app.
func (m *Manager) Secrets(id string) (map[string]string, error) {
	a, r, err := m.installed(id)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, f := range a.Fields {
		if f.Type == "password" {
			out[f.Key] = r.Values[f.Key]
		}
	}
	return out, nil
}

const errNotInstalled = InputError("This app is not installed.")

// begin runs f in the background. Only one job per app runs at a time.
func (m *Manager) begin(id, action string, f func(ctx context.Context, step func(string)) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j := m.jobs[id]; j != nil && j.running {
		return InputError("Wait until ServerDash has finished: " + j.action + ".")
	}
	j := &job{action: action, step: action, running: true}
	m.jobs[id] = j
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
		defer cancel()
		err := f(ctx, func(s string) {
			m.mu.Lock()
			j.step = s
			m.mu.Unlock()
		})
		m.look(true)
		m.mu.Lock()
		j.running = false
		if err != nil {
			j.err = err.Error()
			log.Printf("%s %s: %v", action, id, err)
		}
		m.mu.Unlock()
	}()
	return nil
}

// InstallDocker installs Docker itself.
func (m *Manager) InstallDocker() error {
	if e := CheckEngine(); e.OK || !e.CanInstall {
		return InputError("ServerDash cannot install Docker here.")
	}
	return m.begin("", "Installing Docker", func(ctx context.Context, step func(string)) error {
		return installDocker(ctx, m.dataDir, step)
	})
}

// Request is what the user chose.
type Request struct {
	Values map[string]string `json:"values"`
	Ports  map[string]int    `json:"ports"`
	Public bool              `json:"public"`
}

func (m *Manager) check(a *App, in Request, old Record, installed bool) (Record, error) {
	r := Record{Values: map[string]string{}, Ports: map[string]int{}, Public: in.Public, Window: old.Window, Definition: a.Definition}
	for _, f := range a.Fields {
		v := strings.TrimSpace(in.Values[f.Key])
		if was, ok := old.Values[f.Key]; ok && installed && (f.Fixed || f.Type == "password" && v == "") {
			r.Values[f.Key] = was // an empty password means unchanged
			continue
		}
		if v == "" && f.Random {
			v = rand.Text()
		}
		if utf8.RuneCountInString(v) > 4000 || strings.ContainsFunc(v, unicode.IsControl) {
			return r, InputError(f.Label + ": this text cannot be used.")
		}
		switch f.Type {
		case "number":
			if n, err := strconv.Atoi(v); err != nil || n < f.Min || n > f.Max {
				return r, InputError(fmt.Sprintf("%s: a whole number from %d to %d.", f.Label, f.Min, f.Max))
			}
		case "select":
			if !slices.Contains(f.Options, v) {
				return r, InputError(f.Label + ": choose one from the list.")
			}
		case "check":
			if v != "true" {
				v = "false"
			}
			if f.Agree != "" && v != "true" {
				return r, InputError("You have to agree first: " + f.Label + ".")
			}
		}
		if f.Required && v == "" {
			return r, InputError(f.Label + " is missing.")
		}
		r.Values[f.Key] = v
	}
	for _, p := range a.Ports {
		n := in.Ports[p.Key]
		if n < 1 || n > 65535 {
			return r, InputError(p.Label + ": a number from 1 to 65535.")
		}
		for _, q := range a.Ports {
			if v, ok := r.Ports[q.Key]; ok && v == n && q.Proto == p.Proto {
				return r, InputError("Choose a different port for each.")
			}
		}
		if (!installed || old.Ports[p.Key] != n) && !Free(p.Proto, n) {
			return r, InputError(fmt.Sprintf("Port %d is already in use. Choose another one.", n))
		}
		r.Ports[p.Key] = n
	}
	if a.Web != "" && r.Window == 0 {
		if r.Window = m.freeWindow(r); r.Window == 0 {
			return r, errors.New("there is no free port for the window")
		}
	}
	return r, nil
}

// Free reports whether nothing listens on a port.
func Free(proto string, n int) bool {
	at := ":" + strconv.Itoa(n)
	if proto == "udp" {
		c, err := net.ListenPacket("udp", at)
		if err == nil {
			c.Close()
		}
		return err == nil
	}
	l, err := net.Listen("tcp", at)
	if err == nil {
		l.Close()
	}
	return err == nil
}

// Taken adds the ports of all apps, also of those that are only being
// installed and do not use them yet.
func (m *Manager) Taken(used map[int]bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, list := range []map[string]Record{m.records, m.pending} {
		for _, r := range list {
			used[r.Window] = true
			for _, p := range r.Ports {
				used[p] = true
			}
		}
	}
}

func (m *Manager) freeWindow(own Record) int {
	used := map[int]bool{}
	for _, p := range own.Ports {
		used[p] = true
	}
	m.Taken(used)
	for n := m.firstPort; n < min(m.firstPort+200, 65536); n++ {
		if !used[n] && Free("tcp", n) {
			return n
		}
	}
	return 0
}

// Suggest returns ports that are free now, for the installation form.
func (m *Manager) Suggest(id string) (map[string]int, error) {
	a := m.current(id)
	if a == nil {
		return nil, InputError("There is no such app.")
	}
	out, taken := map[string]int{}, map[int]bool{}
	for _, p := range a.Ports {
		n := p.Host
		for n < 65535 && (taken[n] || !Free(p.Proto, n)) {
			n++
		}
		out[p.Key], taken[n] = n, true
	}
	return out, nil
}

// Install installs an app, or changes the settings of an installed one.
func (m *Manager) Install(id string, in Request) error {
	a := m.current(id)
	if a == nil { // its folder is gone, but it may be installed
		if a, _, _ = m.installed(id); a == nil {
			return InputError("There is no such app.")
		}
	}
	if e, _ := m.look(true); !e.OK {
		return InputError(e.Reason)
	}
	m.installMu.Lock() // one choice of ports at a time
	defer m.installMu.Unlock()
	old, installed := m.record(id)
	r, err := m.check(a, in, old, installed)
	if err != nil {
		return err
	}
	action := "Installing"
	if installed {
		action = "Changing the settings"
	}
	if err := m.taken(a, r); err != nil {
		return err
	}
	return m.begin(id, action, func(ctx context.Context, step func(string)) error {
		defer func() {
			m.mu.Lock()
			delete(m.pending, id)
			m.mu.Unlock()
		}()
		if err := fetch(ctx, a, !installed, step); err != nil {
			return err
		}
		return m.replace(ctx, a, r, step)
	})
}

// Update downloads the newest images and starts the app with them.
func (m *Manager) Update(id string) error {
	a, r, err := m.installed(id)
	if err != nil {
		return err
	}
	if next := m.current(id); next != nil && next.Definition != r.Definition {
		// app.json has changed. New fields and ports get what it suggests.
		m.installMu.Lock()
		defer m.installMu.Unlock()
		in := Request{Values: map[string]string{}, Public: r.Public}
		if in.Ports, err = m.Suggest(id); err != nil {
			return err
		}
		for _, f := range next.Fields {
			in.Values[f.Key] = f.Default
			if v, ok := r.Values[f.Key]; ok {
				in.Values[f.Key] = v
			}
		}
		for _, p := range next.Ports {
			if n, ok := r.Ports[p.Key]; ok {
				in.Ports[p.Key] = n
			}
		}
		if r, err = m.check(next, in, r, true); err != nil {
			return InputError("app.json has changed. Choose the new settings below. " + err.Error())
		}
		a = next
	}
	return m.begin(id, "Updating", func(ctx context.Context, step func(string)) error {
		if err := fetch(ctx, a, true, step); err != nil {
			return err
		}
		return m.replace(ctx, a, r, step)
	})
}

// taken reserves the ports of an app, unless another app is about to use them.
func (m *Manager) taken(a *App, r Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j := m.jobs[a.ID]; j != nil && j.running {
		return nil // begin says so
	}
	for _, p := range a.Ports {
		for id, other := range m.pending {
			o := m.app(id, other)
			if o == nil {
				continue
			}
			for _, q := range o.Ports {
				if q.Proto == p.Proto && other.Ports[q.Key] == r.Ports[p.Key] || p.Proto == "tcp" && other.Window == r.Ports[p.Key] {
					return InputError(fmt.Sprintf("Port %d is for %s, which is being installed. Choose another one.", r.Ports[p.Key], o.Name))
				}
			}
		}
	}
	m.pending[a.ID] = r
	return nil
}

func names(a *App) []string {
	var out []string
	for _, s := range a.Services {
		out = append(out, containerName(a, s))
	}
	return out
}

func containerName(a *App, s Service) string {
	if s.Name == "" {
		return "serverdash-" + a.ID
	}
	return "serverdash-" + a.ID + "-" + strings.TrimPrefix(s.Name, a.ID+"-")
}

// replace starts the containers of an app. If that fails, the ones from
// before are put back.
func (m *Manager) replace(ctx context.Context, a *App, r Record, step func(string)) (err error) {
	const suffix = "-before"
	have := map[string]bool{}
	list, err := containers(ctx)
	if err != nil {
		return err
	}
	for _, c := range list {
		if c.App == a.ID {
			have[c.Name] = true
		}
	}
	step("Starting")
	for _, n := range names(a) {
		if have[n+suffix] { // left over after a crash
			if have[n] {
				_, err = docker(ctx, nil, "rm", "-f", "-v", n+suffix)
			} else {
				_, err = docker(ctx, nil, "rename", n+suffix, n)
				have[n] = true
			}
			if err != nil {
				return err
			}
		}
	}
	var moved, made []string
	defer func() {
		// Also when ctx is over, the old ones have to come back.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if err == nil {
			for i := range moved {
				moved[i] += suffix
			}
			for n := range have { // no longer a part of the app
				if !strings.HasSuffix(n, suffix) && !slices.Contains(names(a), n) {
					moved = append(moved, n)
				}
			}
			for _, n := range moved {
				if _, e := docker(ctx, nil, "rm", "-f", "-v", n); e != nil {
					log.Print("remove the old container: ", e)
				}
			}
			return
		}
		for _, n := range made {
			docker(ctx, nil, "rm", "-f", "-v", n)
		}
		for _, n := range moved {
			_, e := docker(ctx, nil, "rename", n+suffix, n)
			if e == nil {
				_, e = docker(ctx, nil, "start", n)
			}
			if e != nil {
				log.Print("put the old container back: ", e)
			}
		}
	}()
	for _, n := range names(a) {
		if !have[n] {
			continue
		}
		if _, err := docker(ctx, nil, "stop", "-t", "60", n); err != nil {
			return err
		}
		if _, err := docker(ctx, nil, "rename", n, n+suffix); err != nil {
			docker(ctx, nil, "start", n)
			return err
		}
		moved = append(moved, n)
	}
	if err := ensureNetwork(ctx, network); err != nil {
		return err
	}
	private := network + "-" + a.ID
	if len(a.Services) > 1 {
		if err := ensureNetwork(ctx, private); err != nil {
			return err
		}
	}
	e, _ := m.look(false)
	for i := len(a.Services) - 1; i >= 0; i-- { // the main one last
		s := a.Services[i]
		args, env, err := m.create(a, s, r, e.NVIDIA)
		if err != nil {
			return err
		}
		n := containerName(a, s)
		made = append(made, n)
		if _, err := docker(ctx, env, args...); err != nil {
			made = made[:len(made)-1]
			return err
		}
		if s.Name == "" && len(a.Services) > 1 {
			if _, err := docker(ctx, nil, "network", "connect", private, n); err != nil {
				return err
			}
		}
		if _, err := docker(ctx, nil, "start", n); err != nil {
			return err
		}
	}
	if err := m.save(a.ID, &r); err != nil {
		return err
	}
	m.changed()
	return nil
}

func (m *Manager) media() string { return filepath.Join(m.dir, "media") }

// create returns the arguments that make a container.
func (m *Manager) create(a *App, s Service, r Record, nvidia bool) (args, env []string, err error) {
	title := a.Name
	if s.Name != "" {
		title += " " + strings.ReplaceAll(strings.TrimPrefix(s.Name, a.ID+"-"), "-", " ")
	}
	args = []string{"create", "--name", containerName(a, s), "--restart", "unless-stopped",
		"--label", label + "=" + a.ID, "--label", "serverdash.service=" + s.Name, "--label", procs.TitleLabel + "=" + title, "--log-opt", "max-size=10m", "--log-opt", "max-file=3"}
	if s.Shm != "" {
		args = append(args, "--shm-size", s.Shm)
	}
	if s.Build != "" {
		// Without it, simple programs do not hear that they should stop.
		args = append(args, "--init")
	}
	if s.GPU && nvidia {
		args = append(args, "--gpus", "all")
	}
	switch {
	case s.Host:
		args = append(args, "--network", "host")
	case s.Name == "":
		args = append(args, "--network", network, "--network-alias", a.ID)
		at := "127.0.0.1"
		if r.Public {
			at = "0.0.0.0"
		}
		for _, p := range a.Ports {
			args = append(args, "-p", fmt.Sprintf("%s:%d:%d/%s", at, r.Ports[p.Key], p.Container, p.Proto))
		}
	default:
		args = append(args, "--network", network+"-"+a.ID, "--network-alias", s.Name)
	}
	own := filepath.Join(m.dir, a.ID)
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return nil, nil, err
	}
	// Other users of the server have no business in there.
	if err := os.MkdirAll(own, 0o700); err != nil {
		return nil, nil, err
	}
	for _, v := range s.Volumes {
		dir := filepath.Join(own, v.Dir)
		owner := v.UID
		if v.Dir == "/media" {
			dir, owner = m.media(), 1000
		}
		if v.Server != "" {
			if dir = v.Server; !exists(dir) {
				return nil, nil, InputError(fmt.Sprintf("The folder %s does not exist on this server.", dir))
			}
		}
		if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, nil, err
			}
			if owner != 0 && runtime.GOOS != "windows" {
				if err := os.Chown(dir, owner, owner); err != nil {
					return nil, nil, err
				}
			}
		}
		mount := "type=bind,source=" + dir + ",target=" + v.Path
		if v.ReadOnly {
			mount += ",readonly"
		}
		args = append(args, "--mount", mount)
	}
	pairs := []string{"{tz}", timezone()}
	for k, v := range r.Values {
		pairs = append(pairs, "{"+k+"}", v)
	}
	fill := strings.NewReplacer(pairs...)
	for k, v := range s.Env {
		if v = fill.Replace(v); v != "" {
			args = append(args, "-e", k) // the value comes from the environment
			env = append(env, k+"="+v)
		}
	}
	return append(append(args, s.Image), s.Args...), env, nil
}

func exists(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}

func timezone() string {
	if b, err := os.ReadFile("/etc/timezone"); err == nil {
		if s := strings.TrimSpace(string(b)); s != "" {
			return s
		}
	}
	if l, err := os.Readlink("/etc/localtime"); err == nil {
		if _, s, ok := strings.Cut(l, "zoneinfo/"); ok {
			return s
		}
	}
	return "Etc/UTC"
}

// Run starts, stops or restarts an installed app.
func (m *Manager) Run(id, what string) error {
	a, _, err := m.installed(id)
	if err != nil {
		return err
	}
	action := map[string]string{"start": "Starting", "stop": "Stopping", "restart": "Restarting"}[what]
	if action == "" {
		return InputError("The request is not valid.")
	}
	return m.begin(id, action, func(ctx context.Context, _ func(string)) error {
		list := names(a)
		if what != "stop" {
			slices.Reverse(list) // databases first
		}
		args := []string{what}
		if what != "start" {
			args = append(args, "-t", "60")
		}
		_, err := docker(ctx, nil, append(args, list...)...)
		return err
	})
}

// Remove uninstalls an app and, if asked to, deletes its files. The shared
// media folder is never deleted.
func (m *Manager) Remove(id string, files bool) error {
	a, _, err := m.installed(id)
	if err != nil {
		return err
	}
	return m.begin(id, "Uninstalling", func(ctx context.Context, _ func(string)) error {
		list, err := containers(ctx)
		if err != nil {
			return err
		}
		for _, c := range list {
			if c.App != id {
				continue
			}
			docker(ctx, nil, "stop", "-t", "60", c.Name) // lets it save; rm works either way
			if _, err := docker(ctx, nil, "rm", "-f", "-v", c.Name); err != nil {
				return err
			}
		}
		if len(a.Services) > 1 {
			docker(ctx, nil, "network", "rm", network+"-"+id)
		}
		if files {
			if err := os.RemoveAll(filepath.Join(m.dir, id)); err != nil {
				return err
			}
		}
		if err := m.save(id, nil); err != nil {
			return err
		}
		m.mu.Lock()
		delete(m.consoles, id)
		m.mu.Unlock()
		m.changed()
		return nil
	})
}

// Logs returns the last lines of an app and of its console.
func (m *Manager) Logs(ctx context.Context, id string) (logs, answer string, busy bool, err error) {
	a, _, err := m.installed(id)
	if err != nil {
		return "", "", false, err
	}
	var b strings.Builder
	for _, s := range a.Services {
		n := containerName(a, s)
		cmd := exec.CommandContext(ctx, "docker", "logs", "--tail", "200", n)
		cmd.WaitDelay = time.Second
		out, err := cmd.CombinedOutput()
		if err != nil && ctx.Err() != nil {
			return "", "", false, ctx.Err()
		}
		if len(a.Services) > 1 {
			fmt.Fprintf(&b, "── %s ──\n", strings.TrimPrefix(n, "serverdash-"))
		}
		b.WriteString(Plain(string(out[max(0, len(out)-100_000):])))
		b.WriteString("\n")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if c := m.consoles[id]; c != nil {
		answer, busy = Plain(c.text), c.running
	}
	return strings.ToValidUTF8(b.String(), "?"), strings.ToValidUTF8(answer, "?"), busy, nil
}

// Command runs a line typed in the console of an app.
func (m *Manager) Command(id, line string) error {
	a, _, err := m.installed(id)
	if err != nil || len(a.Command) == 0 {
		return errNotInstalled
	}
	words := strings.Fields(line)
	if len(words) == 0 || len(line) > 2000 || strings.ContainsFunc(line, unicode.IsControl) {
		return InputError("Type a command first.")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.consoles[id]
	if c == nil {
		c = &console{}
		m.consoles[id] = c
	}
	if c.running {
		return InputError("The last command is still running.")
	}
	c.running = true
	c.text += "> " + strings.Join(words, " ") + "\n"
	args := append(append([]string{"exec", containerName(a, a.Services[0])}, a.Command...), words...)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Hour) // models are large
		defer cancel()
		cmd := exec.CommandContext(ctx, "docker", args...)
		cmd.WaitDelay = 5 * time.Second
		w := &consoleWriter{m, c}
		cmd.Stdout, cmd.Stderr = w, w
		err := cmd.Run()
		m.mu.Lock()
		defer m.mu.Unlock()
		if err != nil {
			c.text += "\n(" + err.Error() + ")"
		}
		c.text += "\n"
		c.running = false
	}()
	return nil
}

type consoleWriter struct {
	m *Manager
	c *console
}

func (w *consoleWriter) Write(p []byte) (int, error) {
	w.m.mu.Lock()
	defer w.m.mu.Unlock()
	w.c.text += string(p)
	if len(w.c.text) > 40_000 {
		w.c.text = Plain(w.c.text) // progress that was written over is most of it
		w.c.text = w.c.text[max(0, len(w.c.text)-20_000):]
	}
	return len(p), nil
}
