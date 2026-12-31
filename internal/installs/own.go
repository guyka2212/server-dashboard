package installs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// The user's own apps and tools are folders with an app.json. An app runs with
// Docker and is installed like those of the catalog. A tool is a page that
// extends ServerDash itself. HOWTOMAKEYOUROWNAPPS.md describes the file.

const (
	definitionFile = "app.json"
	webDir         = "web"
	// OwnCategory is used if app.json does not name one.
	OwnCategory = "My apps"
)

// Permissions a page can ask for in app.json.
var Permissions = []string{"status", "limits", "shortcuts"}

type definition struct {
	Name        string              `json:"name"`
	Text        string              `json:"text"`
	Category    string              `json:"category"`
	Site        string              `json:"site"`
	Note        string              `json:"note"`
	Fields      []fieldDef          `json:"fields"`
	Ports       []portDef           `json:"ports"`
	Page        string              `json:"page"`
	Path        string              `json:"path"`
	Public      bool                `json:"public"`
	Console     []string            `json:"console"`
	ConsoleHint string              `json:"console_hint"`
	Services    []serviceDef        `json:"services"`
	Permissions []string            `json:"permissions"`
	User        string              `json:"user"`
	Commands    map[string][]string `json:"commands"`
	serviceDef
}

type fieldDef struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Hint     string   `json:"hint"`
	Type     string   `json:"type"`
	Default  string   `json:"default"`
	Options  []string `json:"options"`
	Required bool     `json:"required"`
	Fixed    bool     `json:"fixed"`
	Random   bool     `json:"random"`
	Min      int      `json:"min"`
	Max      int      `json:"max"`
}

type portDef struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Container int    `json:"container"`
	Server    int    `json:"server"`
	Protocol  string `json:"protocol"`
}

type serviceDef struct {
	// Service is the name of an additional container.
	Service     string            `json:"service"`
	Image       string            `json:"image"`
	Build       string            `json:"build"`
	Args        []string          `json:"args"`
	Env         map[string]string `json:"env"`
	Folders     []folderDef       `json:"folders"`
	GPU         bool              `json:"gpu"`
	Shm         string            `json:"shm"`
	HostNetwork bool              `json:"host_network"`
}

type folderDef struct {
	Name     string `json:"name"`   // inside the folder of the app
	Media    bool   `json:"media"`  // or the shared media folder
	Server   string `json:"server"` // or any folder of the server
	In       string `json:"in"`
	ReadOnly bool   `json:"read_only"`
	Owner    int    `json:"owner"`
}

// Own is an app or a tool that the user made.
type Own struct {
	App
	Dir         string
	Tool        bool
	Logo        string // file name, or empty
	Permissions []string
	User        string
	Commands    map[string][]string
}

// Problem is a folder whose app.json has a mistake.
type Problem struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// Folder reads the user's own apps. Changes are seen after a moment.
type Folder struct {
	Dir string

	mu       sync.Mutex
	read     time.Time
	own      []*Own
	problems []Problem
}

// List returns what is in the folder, sorted by ID.
func (f *Folder) List() ([]*Own, []Problem) {
	if f == nil {
		return nil, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if time.Since(f.read) < 2*time.Second {
		return f.own, f.problems
	}
	f.own, f.problems, f.read = nil, nil, time.Now()
	entries, err := os.ReadDir(f.Dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		f.problems = append(f.problems, Problem{Text: err.Error()})
	}
	for _, e := range entries {
		dir := filepath.Join(f.Dir, e.Name())
		if i, err := os.Stat(dir); err != nil || !i.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		o, err := Load(dir)
		if err != nil {
			f.problems = append(f.problems, Problem{e.Name(), err.Error()})
			continue
		}
		f.own = append(f.own, o)
	}
	return f.own, f.problems
}

// Get returns an app or a tool, or nil.
func (f *Folder) Get(id string) *Own {
	list, _ := f.List()
	for _, o := range list {
		if o.ID == id {
			return o
		}
	}
	return nil
}

var (
	idRe     = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)
	keyRe    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,30}$`)
	envRe    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
	folderRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
	shmRe    = regexp.MustCompile(`^[0-9]+[kmg]?$`)
	holeRe   = regexp.MustCompile(`\{([a-z][a-z0-9_]*)\}`)
)

// CheckID reports whether an app may have this ID, which is the name of its
// folder.
func CheckID(id string) error {
	if !idRe.MatchString(id) || strings.HasSuffix(id, "-") {
		return errors.New("the name of the folder may only have small letters, digits and -, and at most 31 of them")
	}
	if id == "media" || id == "docker" || strings.HasPrefix(id, "shortcut-") || strings.HasPrefix(id, "own-") {
		return errors.New("this folder name is reserved, choose another one")
	}
	for i := range Catalog {
		if Catalog[i].ID == id || slices.Contains(names(&Catalog[i]), "serverdash-"+id) {
			return fmt.Errorf("%s in Fast installs already uses this folder name, choose another one", Catalog[i].Name)
		}
	}
	return nil
}

// Load reads the app or tool in a folder and finds mistakes.
func Load(dir string) (*Own, error) {
	id := filepath.Base(dir)
	if err := CheckID(id); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(dir, definitionFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New("there is no " + definitionFile + " in this folder")
	}
	if err != nil {
		return nil, err
	}
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	d, err := decode(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", definitionFile, err)
	}
	if err := d.check(dir); err != nil {
		return nil, fmt.Errorf("%s: %w", definitionFile, err)
	}
	o := &Own{App: d.app(id, dir), Dir: dir, Tool: !d.docker(), Permissions: d.Permissions, User: d.User, Commands: d.Commands}
	o.Definition = string(b)
	for _, n := range []string{"logo.svg", "logo.png"} {
		if i, err := os.Stat(filepath.Join(dir, n)); err == nil && i.Mode().IsRegular() {
			o.Logo = n
			break
		}
	}
	return o, nil
}

func decode(b []byte) (*definition, error) {
	var d definition
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	err := dec.Decode(&d)
	if err == nil {
		if _, e := dec.Token(); e != io.EOF {
			err = errors.New("there is more text after the last }")
		}
	}
	line := func(at int64) int { return 1 + bytes.Count(b[:min(max(at, 0), int64(len(b)))], []byte("\n")) }
	var syntax *json.SyntaxError
	var kind *json.UnmarshalTypeError
	switch {
	case err == nil:
		return &d, nil
	case errors.As(err, &syntax):
		return nil, fmt.Errorf("line %d: %s. Look for a missing or extra comma or quote there or one line above", line(syntax.Offset-1), syntax)
	case errors.As(err, &kind):
		want := map[string]string{"string": `text in "quotes"`, "int": "a whole number without quotes", "bool": "true or false without quotes", "slice": "a list in [ ]", "map": "a group in { }", "struct": "a group in { }"}
		k := kind.Type.Kind().String()
		if want[k] != "" {
			k = want[k]
		}
		return nil, fmt.Errorf("line %d: %q has to be %s", line(kind.Offset), kind.Field, k)
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return nil, errors.New("the file ends too early, a } is missing")
	}
	return nil, errors.New(strings.TrimPrefix(err.Error(), "json: "))
}

func (d *definition) docker() bool { return d.Image != "" || d.Build != "" }

func control(s string) bool { return strings.ContainsFunc(s, unicode.IsControl) }

func (d *definition) check(dir string) error {
	short := func(name, v string, most int, need bool) error {
		if need && strings.TrimSpace(v) == "" {
			return fmt.Errorf("%q is missing", name)
		}
		if utf8.RuneCountInString(v) > most || control(v) {
			return fmt.Errorf("%q is one line with at most %d characters", name, most)
		}
		return nil
	}
	if err := errors.Join(short("name", d.Name, 30, true), short("text", d.Text, 200, false), short("category", d.Category, 30, false),
		short("note", d.Note, 500, false), short("console_hint", d.ConsoleHint, 100, false)); err != nil {
		return err
	}
	if d.Site != "" && (!strings.HasPrefix(d.Site, "https://") && !strings.HasPrefix(d.Site, "http://") || control(d.Site)) {
		return errors.New(`"site" has to start with https://`)
	}
	for _, p := range d.Permissions {
		if !slices.Contains(Permissions, p) {
			return fmt.Errorf("there is no permission %q, only %s", p, strings.Join(Permissions, ", "))
		}
	}
	for name, c := range d.Commands {
		if !folderRe.MatchString(name) || len(c) == 0 || c[0] == "" {
			return fmt.Errorf(`the command %q has to be a list such as ["df", "-h"], and its name may only have letters, digits, - and _`, name)
		}
	}
	if len(d.Commands) > 0 && d.User == "" && runtime.GOOS != "windows" {
		return errors.New(`"user" is missing: the account of this server that runs the commands`)
	}
	if !d.docker() {
		if d.Service != "" || len(d.Services)+len(d.Ports)+len(d.Fields)+len(d.Env)+len(d.Folders)+len(d.Args)+len(d.Console) > 0 || d.Page != "" {
			return errors.New(`"image" or "build" is missing. Without them this is a tool, and a tool has no containers, ports, fields, folders or page setting`)
		}
		if i, err := os.Stat(filepath.Join(dir, webDir, "index.html")); err != nil || !i.Mode().IsRegular() {
			return errors.New(`an app needs "image" or "build", and a tool needs the file web/index.html`)
		}
		return nil
	}
	known := map[string]bool{"tz": true}
	for _, f := range d.Fields {
		if !keyRe.MatchString(f.Key) || known[f.Key] {
			return fmt.Errorf(`the field key %q has to be unique, with small letters, digits and _ only; "tz" is taken`, f.Key)
		}
		known[f.Key] = true
		if err := errors.Join(short("label", f.Label, 60, true), short("hint", f.Hint, 200, false)); err != nil {
			return fmt.Errorf("field %q: %w", f.Key, err)
		}
		switch f.Type {
		case "", "text", "check":
		case "password":
			if f.Default != "" {
				return fmt.Errorf(`field %q: a password has no default; write "random": true to make one up`, f.Key)
			}
		case "number":
			if f.Max <= f.Min {
				return fmt.Errorf(`field %q: a number needs "min" and a larger "max"`, f.Key)
			}
		case "select":
			if !slices.Contains(f.Options, f.Default) || slices.Contains(f.Options, "") {
				return fmt.Errorf(`field %q: "default" has to be one of "options"`, f.Key)
			}
		default:
			return fmt.Errorf("field %q: the type is text, password, number, select or check", f.Key)
		}
		if f.Random && f.Type != "password" {
			return fmt.Errorf(`field %q: "random" is only for passwords`, f.Key)
		}
	}
	ports, seen := map[string]string{}, map[string]bool{}
	for _, p := range d.Ports {
		if !keyRe.MatchString(p.Key) || ports[p.Key] != "" {
			return fmt.Errorf("the port key %q has to be unique, with small letters, digits and _ only", p.Key)
		}
		if p.Protocol != "" && p.Protocol != "tcp" && p.Protocol != "udp" {
			return fmt.Errorf(`port %q: "protocol" is tcp or udp`, p.Key)
		}
		if p.Container < 1 || p.Container > 65535 || p.Server < 0 || p.Server > 65535 {
			return fmt.Errorf(`port %q: "container" is the port inside the container, a number from 1 to 65535`, p.Key)
		}
		if err := short("label", p.Label, 60, false); err != nil {
			return fmt.Errorf("port %q: %w", p.Key, err)
		}
		ports[p.Key] = p.Protocol + "."
	}
	if d.Page != "" && (ports[d.Page] == "" || ports[d.Page] == "udp.") {
		return fmt.Errorf(`"page" has to be the key of a tcp port, and there is no such port %q`, d.Page)
	}
	if control(d.Path) {
		return errors.New(`"path" cannot be used`)
	}
	if d.HostNetwork && len(d.Ports) > 0 {
		return errors.New(`with "host_network" the app opens its ports itself, so leave out "ports" and "page"`)
	}
	if d.Service != "" {
		return errors.New(`"service" is only for the entries of "services"`)
	}
	for i, s := range append([]serviceDef{d.serviceDef}, d.Services...) {
		where := "the app"
		if i > 0 {
			if !idRe.MatchString(s.Service) || seen[s.Service] {
				return errors.New(`every entry of "services" needs its own name in "service", with small letters, digits and - only`)
			}
			seen[s.Service] = true
			where = "service " + s.Service
			if s.HostNetwork {
				return errors.New(where + `: "host_network" is only for the main container`)
			}
		}
		if err := s.check(dir, known); err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
	}
	return nil
}

func (s serviceDef) check(dir string, known map[string]bool) error {
	if (s.Image == "") == (s.Build == "") {
		return errors.New(`write either "image" or "build"`)
	}
	if strings.HasPrefix(s.Image, "-") || strings.ContainsFunc(s.Image, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return fmt.Errorf("the image %q cannot be used", s.Image)
	}
	if s.Build != "" {
		if !filepath.IsLocal(s.Build) {
			return errors.New(`"build" is a folder inside the folder of the app; "." is the folder itself`)
		}
		if _, err := os.Stat(filepath.Join(dir, s.Build, "Dockerfile")); err != nil {
			return fmt.Errorf("there is no Dockerfile in the folder %q", s.Build)
		}
	}
	if s.Shm != "" && !shmRe.MatchString(s.Shm) {
		return errors.New(`"shm" is a size such as 128m`)
	}
	for k, v := range s.Env {
		if !envRe.MatchString(k) || control(v) {
			return fmt.Errorf("the variable %q cannot be used", k)
		}
		for _, m := range holeRe.FindAllStringSubmatch(v, -1) {
			if !known[m[1]] {
				return fmt.Errorf("the variable %s uses {%s}, but there is no field with this key", k, m[1])
			}
		}
	}
	for _, f := range s.Folders {
		n := 0
		for _, is := range []bool{f.Name != "", f.Media, f.Server != ""} {
			if is {
				n++
			}
		}
		if n != 1 {
			return errors.New(`every folder needs one of "name", "media" or "server"`)
		}
		if f.Name != "" && !folderRe.MatchString(f.Name) {
			return fmt.Errorf("the folder name %q may only have letters, digits, - _ and .", f.Name)
		}
		// Docker separates the parts of a mount with commas.
		if f.Server != "" && (!filepath.IsAbs(f.Server) || strings.ContainsAny(f.Server, ",\"") || control(f.Server)) {
			return fmt.Errorf("the server folder %q has to be a full path without a comma", f.Server)
		}
		if !strings.HasPrefix(f.In, "/") || f.In == "/" || strings.ContainsAny(f.In, ",\"") || control(f.In) {
			return errors.New(`every folder needs "in", the full path inside the container, such as /data`)
		}
		if f.Owner < 0 {
			return errors.New(`"owner" is the number of a user`)
		}
	}
	return nil
}

func (d *definition) app(id, dir string) App {
	a := App{ID: id, Name: strings.TrimSpace(d.Name), Text: d.Text, Category: d.Category, Site: d.Site, Note: d.Note,
		Public: d.Public, Web: d.Page, Path: d.Path, Command: d.Console, Hint: d.ConsoleHint, Own: true}
	if a.Category == "" {
		a.Category = OwnCategory
	}
	for _, f := range d.Fields {
		if f.Type == "" {
			f.Type = "text"
		}
		if f.Random && f.Hint == "" {
			f.Hint = "Empty = make up a strong one."
		}
		a.Fields = append(a.Fields, Field{Key: f.Key, Label: f.Label, Hint: f.Hint, Type: f.Type, Default: f.Default, Options: f.Options,
			Required: f.Required, Fixed: f.Fixed, Random: f.Random, Min: f.Min, Max: f.Max})
	}
	for _, p := range d.Ports {
		if p.Protocol == "" {
			p.Protocol = "tcp"
		}
		if p.Label == "" {
			p.Label = "Port"
		}
		if p.Server == 0 {
			p.Server = p.Container
		}
		a.Ports = append(a.Ports, port(p.Key, p.Label, p.Container, p.Server, p.Protocol))
	}
	if !d.docker() {
		return a
	}
	for i, s := range append([]serviceDef{d.serviceDef}, d.Services...) {
		sv := Service{Image: s.Image, Args: s.Args, Env: s.Env, GPU: s.GPU, Shm: s.Shm, Host: s.HostNetwork}
		if i > 0 {
			sv.Name = s.Service
		}
		if s.Build != "" {
			sv.Build = filepath.Join(dir, s.Build)
			sv.Image = "serverdash-own/" + id
			if sv.Name != "" {
				sv.Image += "-" + sv.Name
			}
		}
		for _, f := range s.Folders {
			v := Volume{Dir: f.Name, Path: f.In, ReadOnly: f.ReadOnly, UID: f.Owner, Server: f.Server}
			if f.Media {
				v.Dir = "/media"
			}
			sv.Volumes = append(sv.Volumes, v)
		}
		a.Services = append(a.Services, sv)
	}
	return a
}

// restore makes the app again that was installed, even if its folder has
// changed or is gone.
func restore(id, dir, text string) *App {
	var d definition
	if json.Unmarshal([]byte(text), &d) != nil || !d.docker() {
		return nil
	}
	a := d.app(id, filepath.Join(dir, id))
	a.Definition = text
	return &a
}
