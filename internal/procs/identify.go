// Package procs lists processes and groups them into apps.
package procs

import (
	"cmp"
	"path"
	"regexp"
	"strings"

	"github.com/guyka2212/server-dashboard/internal/model"
)

// CgroupDir is the name of the cgroup ServerDash creates for plain processes.
const CgroupDir = "serverdash"

// Container describes a running Docker or Podman container.
type Container struct {
	ID, Name, Image, Runtime string
	Title                    string   // shown instead of the name
	Ports                    []uint32 // of the server, that lead to it
}

// WinService is a running Windows service.
type WinService struct {
	Name, Display string
}

// Context is what is needed, besides the processes, to name apps.
type Context struct {
	Windows    bool
	Containers map[string]Container   // by full container ID
	Services   map[int32][]WinService // by process ID
	// LocalUnit reports whether the administrator wrote this systemd unit.
	LocalUnit func(unit string) bool
	Ports     map[int32][]uint32
	SelfPID   int32
}

type identity struct {
	id, name, kind, detail, target, runtime, instance string
	image                                             string
	ports                                             []uint32
}

var (
	containerRe = regexp.MustCompile(`(?:^|[/:-])([0-9a-f]{64})(?:\.scope)?(?:$|/)`)
	versionRe   = regexp.MustCompile(`[0-9.]+$`)
)

// Programs that only run somebody else's code: the script is what matters.
var interpreters = map[string]bool{
	"node": true, "nodejs": true, "python": true, "pythonw": true, "java": true, "javaw": true,
	"ruby": true, "php": true, "perl": true, "bun": true, "deno": true, "dotnet": true, "pypy": true,
}

// Units that merely start other people's programs. Their children are listed
// (and limited) one by one instead of as a single lump.
func isSupervisor(unit string) bool {
	switch strings.TrimSuffix(unit, ".service") {
	case "supervisor", "supervisord", "cron", "crond", "atd", "ssh", "sshd", "rc-local":
		return true
	}
	return strings.HasPrefix(unit, "pm2-") || unit == "pm2.service"
}

func base(p string) string {
	p = strings.TrimSuffix(p, " (deleted)")
	p = strings.ReplaceAll(p, `\`, "/")
	return path.Base(p)
}

func exeName(p *model.Proc) string {
	n := p.Name
	if p.Exe != "" {
		n = base(p.Exe)
	}
	if strings.HasSuffix(strings.ToLower(n), ".exe") {
		n = n[:len(n)-4]
	}
	return n
}

func interpreter(p *model.Proc) string {
	n := versionRe.ReplaceAllString(strings.ToLower(exeName(p)), "")
	if interpreters[n] {
		return n
	}
	return ""
}

// script finds what an interpreter is running. It never returns arguments
// that follow the script, since those may contain passwords.
func script(interp string, args []string) string {
	takesValue := map[string]bool{"-r": true, "--require": true, "--import": true, "--loader": true,
		"-cp": true, "-classpath": true, "--class-path": true, "-p": true, "--module-path": true,
		"--add-opens": true, "--add-exports": true, "--add-modules": true,
		"-W": true, "-X": true, "-I": true, "-d": true}
	if interp != "java" && interp != "javaw" {
		delete(takesValue, "-p")
	}
	for i := 1; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "":
			continue
		case a == "-m" && strings.HasPrefix(interp, "py"), a == "-jar", a == "--module":
			if i+1 < len(args) {
				return args[i+1]
			}
			return ""
		case a == "-c" || a == "-e" || a == "--eval":
			return "" // inline code
		case takesValue[a]:
			i++
		case strings.HasPrefix(a, "-"):
			continue
		case (interp == "bun" || interp == "deno") && a == "run", interp == "dotnet" && a == "exec":
			continue
		default:
			return a
		}
	}
	return ""
}

// Tools that only start or install the real program, which is listed on its own.
var launchers = map[string]bool{"npm": true, "npx": true, "yarn": true, "yarnpkg": true, "pnpm": true, "pnpx": true,
	"corepack": true, "nodemon": true, "pm2": true, "cross-env": true, "concurrently": true, "npm-run-all": true,
	"run-s": true, "run-p": true, "turbo": true, "pip": true, "pipenv": true, "poetry": true, "composer": true}

// launcher returns the name of the tool if an interpreter runs one of them.
func launcher(interp string, args []string) string {
	s := script(interp, args)
	if s == "" && len(args) > 0 {
		// npm and others replace their command line by a title: "npm start".
		s, _, _ = strings.Cut(args[0], " ")
	}
	n := strings.ToLower(base(s))
	for _, ext := range []string{".js", ".cjs", ".mjs", ".py", ".phar"} {
		n = strings.TrimSuffix(n, ext)
	}
	n = strings.TrimSuffix(n, "-cli")
	if launchers[n] {
		return n
	}
	return ""
}

func isAbs(p string) bool {
	return strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\\`) || (len(p) > 2 && p[1] == ':')
}

func fromProcess(p *model.Proc) identity {
	interp := interpreter(p)
	if interp == "" {
		exe := strings.TrimSuffix(p.Exe, " (deleted)")
		if exe == "" {
			exe = p.Name
		}
		if strings.EqualFold(exeName(p), "w3wp") {
			for i, a := range p.Args { // one IIS worker per application pool
				if a == "-ap" && i+1 < len(p.Args) {
					pool := strings.Trim(p.Args[i+1], `"`)
					return identity{id: "iis:" + pool, name: pool + " (IIS)", kind: model.KindProcess, detail: "IIS application pool"}
				}
			}
		}
		return identity{id: "proc:" + exe, name: exeName(p), kind: model.KindProcess, detail: exe}
	}
	if l := launcher(interp, p.Args); l != "" {
		return identity{id: "tool:" + l, name: l, kind: model.KindProcess, detail: "Starts or installs other programs"}
	}
	s := script(interp, p.Args)
	if s == "" {
		n := interp
		if p.Cwd != "" && base(p.Cwd) != "/" {
			n = base(p.Cwd) + " (" + interp + ")"
		}
		return identity{id: "proc:" + interp + ":" + p.Cwd, name: n, kind: model.KindProcess, detail: strings.TrimSpace(interp + " in " + p.Cwd)}
	}
	full := s
	if !isAbs(s) && p.Cwd != "" {
		full = strings.TrimSuffix(strings.ReplaceAll(p.Cwd, `\`, "/"), "/") + "/" + strings.TrimPrefix(s, "./")
	}
	norm := strings.ReplaceAll(full, `\`, "/")
	name, id := base(s), "proc:"+interp+":"+full
	parent := base(path.Dir(norm))
	switch {
	case strings.Contains(norm, "/node_modules/") || strings.Contains(norm, "/bin/") || strings.Contains(norm, "/Scripts/"):
		// A launcher such as gunicorn or next: the folder tells sites apart.
		id += "@" + p.Cwd
		if p.Cwd != "" && base(p.Cwd) != "/" {
			name = base(p.Cwd) + " (" + name + ")"
		}
	case parent != "/" && parent != ".":
		name = parent + "/" + name
	}
	return identity{id: id, name: name, kind: model.KindProcess, detail: interp + " " + full}
}

func fromCgroup(p *model.Proc, ctx *Context) (identity, bool) {
	cg := p.Cgroup
	if cg == "" || cg == "/" || strings.HasPrefix(cg, "/"+CgroupDir+"/") {
		return identity{}, false
	}
	if m := containerRe.FindStringSubmatch(cg); m != nil {
		if c, ok := ctx.Containers[m[1]]; ok {
			return identity{id: "container:" + c.Name, name: cmp.Or(c.Title, c.Name), ports: c.Ports, kind: model.KindContainer, detail: c.Image,
				target: c.Name, runtime: c.Runtime, instance: c.ID, image: c.Image}, true
		}
		return identity{id: "container:" + m[1][:12], name: m[1][:12], kind: model.KindContainer, detail: "Unknown container"}, true
	}
	unit := ""
	for _, part := range strings.Split(cg, "/") {
		if strings.HasSuffix(part, ".service") {
			unit = part
		}
	}
	if unit == "" || isSupervisor(unit) || strings.HasPrefix(unit, "user@") {
		return identity{}, false
	}
	name := strings.TrimSuffix(unit, ".service")
	if strings.Contains(cg, "/user@") {
		return identity{id: "user-unit:" + cg, name: name, kind: model.KindSystemdUser, detail: "Per-user service " + unit}, true
	}
	return identity{id: "unit:" + unit, name: name, kind: model.KindSystemd, detail: unit, target: unit}, true
}

func fromWinService(p *model.Proc, all map[int32]*model.Proc, ctx *Context) (identity, bool) {
	// A service often starts helpers (postgres workers, a wrapped node.exe);
	// walk up until the owning service is found.
	cur := p
	for depth := 0; depth < 16 && cur != nil; depth++ {
		if s := ctx.Services[cur.PID]; len(s) > 0 {
			if strings.EqualFold(exeName(cur), "svchost") && cur != p {
				return identity{}, false
			}
			if len(s) > 1 || strings.EqualFold(exeName(cur), "svchost") {
				return identity{id: "proc:svchost:" + s[0].Name, name: s[0].Display, kind: model.KindProcess, detail: "Windows service host"}, true
			}
			return identity{id: "winsvc:" + s[0].Name, name: s[0].Display, kind: model.KindWinService,
				detail: "Service " + s[0].Name, target: s[0].Name}, true
		}
		parent := all[cur.PPID]
		if parent == nil || parent.Start > cur.Start || parent == cur {
			break // the real parent is gone and its PID was reused
		}
		cur = parent
	}
	return identity{}, false
}

// Group turns processes into apps.
func Group(list []*model.Proc, ctx *Context) []*model.App {
	byPID := make(map[int32]*model.Proc, len(list))
	for _, p := range list {
		byPID[p.PID] = p
	}
	type entry struct {
		app       *model.App
		ident     identity
		procs     []*model.Proc
		maxShared uint64
	}
	groups := map[string]*entry{}
	var order []string
	for _, p := range list {
		var id identity
		ok := false
		if ctx.Windows {
			id, ok = fromWinService(p, byPID, ctx)
		} else {
			id, ok = fromCgroup(p, ctx)
		}
		if p.PID == ctx.SelfPID {
			id, ok = identity{id: "self", name: "ServerDash", kind: model.KindProcess, detail: "This dashboard"}, true
		}
		if !ok {
			id = fromProcess(p)
		}
		e := groups[id.id]
		if e == nil {
			e = &entry{ident: id, app: &model.App{ID: id.id, Name: id.name, Kind: id.kind, Detail: id.detail,
				Target: id.target, Runtime: id.runtime, Instance: id.instance, Running: true, Ports: append([]uint32{}, id.ports...)}}
			groups[id.id] = e
			order = append(order, id.id)
		}
		e.procs = append(e.procs, p)
		a := e.app
		a.PIDs = append(a.PIDs, p.PID)
		a.CPUPercent += p.CPUPercent
		// Shared memory (Postgres buffers, forked workers) is counted once,
		// otherwise such apps would look many times bigger than they are.
		shared := min(p.Shared, p.RSS)
		a.Memory += p.RSS - shared
		e.maxShared = max(e.maxShared, shared)
		for _, port := range ctx.Ports[p.PID] {
			if !containsPort(a.Ports, port) {
				a.Ports = append(a.Ports, port)
			}
		}
	}
	out := make([]*model.App, 0, len(order))
	for _, id := range order {
		e := groups[id]
		e.app.Memory += e.maxShared
		e.app.Category = classify(e.app, e.ident, e.procs, ctx)
		e.app.Mine = e.app.Category != model.CatSystem
		e.app.Limitable, e.app.LimitNote = limitable(e.app, e.procs)
		out = append(out, e.app)
	}
	return out
}

func containsPort(l []uint32, p uint32) bool {
	for _, x := range l {
		if x == p {
			return true
		}
	}
	return false
}
