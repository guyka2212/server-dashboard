package procs

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/guyka2212/server-dashboard/internal/model"
)

var pageSize = uint64(os.Getpagesize())

type static struct {
	start uint64
	proc  model.Proc
}

// Lister lists processes, remembering what does not change between calls.
type Lister struct{ cache map[int32]static }

// List returns all user-space processes.
func (l *Lister) List() ([]*model.Proc, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	next := make(map[int32]static, len(l.cache))
	var out []*model.Proc
	for _, e := range entries {
		n, err := strconv.ParseInt(e.Name(), 10, 32)
		if err != nil {
			continue
		}
		dir := "/proc/" + e.Name()
		raw, err := os.ReadFile(dir + "/stat")
		if err != nil {
			continue // it exited meanwhile
		}
		p, err := parseStat(string(raw))
		if err != nil || p.PID == 2 || p.PPID == 2 { // kernel threads
			continue
		}
		s, ok := l.cache[int32(n)]
		// The program changes on exec, which keeps the PID and start time.
		if !ok || s.start != p.Start || s.proc.Name != p.Name {
			s = static{start: p.Start, proc: model.Proc{Name: p.Name}}
			if exe, err := os.Readlink(dir + "/exe"); err == nil {
				s.proc.Exe = exe
			}
			s.proc.Cwd, _ = os.Readlink(dir + "/cwd")
			if b, err := os.ReadFile(dir + "/cmdline"); err == nil && len(b) > 0 {
				s.proc.Args = strings.Split(string(bytes.TrimRight(b, "\x00")), "\x00")
			}
			s.proc.Exe = calledAs(s.proc.Exe, s.proc.Args)
		}
		next[p.PID] = s
		p.Exe, p.Cwd, p.Args = s.proc.Exe, s.proc.Cwd, s.proc.Args
		if b, err := os.ReadFile(dir + "/cgroup"); err == nil {
			p.Cgroup = parseCgroup(string(b))
		}
		if b, err := os.ReadFile(dir + "/statm"); err == nil {
			if f := strings.Fields(string(b)); len(f) > 2 {
				rss, _ := strconv.ParseUint(f[1], 10, 64)
				shared, _ := strconv.ParseUint(f[2], 10, 64)
				p.RSS, p.Shared = rss*pageSize, shared*pageSize
			}
		}
		out = append(out, p)
	}
	l.cache = next
	return out, nil
}

// calledAs returns the name a program was started by when one file has several:
// redis-server, for example, is often a link to redis-check-rdb.
func calledAs(exe string, args []string) string {
	if exe == "" || len(args) == 0 {
		return exe
	}
	word, _, _ := strings.Cut(args[0], " ")
	other := filepath.Join(filepath.Dir(exe), filepath.Base(strings.TrimSuffix(word, ":")))
	a, err1 := os.Stat(exe)
	b, err2 := os.Stat(other)
	if err1 == nil && err2 == nil && !a.IsDir() && os.SameFile(a, b) {
		return other
	}
	return exe
}

func parseStat(s string) (*model.Proc, error) {
	// The name is in brackets and may itself contain spaces and brackets.
	open, end := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if open < 0 || end < open {
		return nil, errors.New("bad stat line")
	}
	f := strings.Fields(s[end+1:])
	if len(f) < 20 {
		return nil, errors.New("short stat line")
	}
	pid, err := strconv.ParseInt(strings.TrimSpace(s[:open]), 10, 32)
	if err != nil {
		return nil, err
	}
	ppid, _ := strconv.ParseInt(f[1], 10, 32)
	ut, _ := strconv.ParseFloat(f[11], 64)
	st, _ := strconv.ParseFloat(f[12], 64)
	start, _ := strconv.ParseUint(f[19], 10, 64)
	return &model.Proc{PID: int32(pid), PPID: int32(ppid), Name: s[open+1 : end], Start: start,
		CPUSeconds: (ut + st) / 100}, nil // USER_HZ is 100 on every Linux platform Go supports
}

// parseCgroup picks the most telling path of /proc/PID/cgroup.
func parseCgroup(s string) string {
	paths := map[string]string{}
	for _, line := range strings.Split(s, "\n") {
		if f := strings.SplitN(line, ":", 3); len(f) == 3 && f[2] != "/" {
			paths[f[1]] = f[2]
		}
	}
	for _, k := range []string{"", "name=systemd", "memory"} {
		if paths[k] != "" {
			return paths[k]
		}
	}
	return ""
}

// Services is only meaningful on Windows.
func Services() (map[int32][]WinService, error) { return nil, nil }

// LocalUnit reports whether a unit file was written by the administrator, as
// opposed to coming with a package.
func LocalUnit(unit string) bool {
	st, err := os.Lstat(filepath.Join("/etc/systemd/system", filepath.Base(unit)))
	return err == nil && st.Mode().IsRegular()
}

// Elevated reports whether we may manage other users' processes.
func Elevated() bool { return os.Geteuid() == 0 }
