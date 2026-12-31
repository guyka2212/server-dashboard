// Package browser runs Chromium on the server and shows its pages elsewhere, as
// pictures. That way the dashboard can show pages which only the server can
// reach, or which do not allow to be shown inside another page.
package browser

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/guyka2212/server-dashboard/internal/installs"
)

//go:embed Dockerfile
var dockerfile string

//go:embed page.js
var pageScript string

const (
	name     = "serverdash-browser" // of the image, the container and the volume
	label    = "serverdash.browser"
	idleTime = 2 * time.Minute     // without a view, until Chromium stops
	maxAge   = 14 * 24 * time.Hour // of the image, until a newer Chromium is fetched
)

var version = func() string { h := sha256.Sum256([]byte(dockerfile)); return hex.EncodeToString(h[:6]) }()

// Browser is the Chromium of this server. It runs while there are views.
type Browser struct {
	// Trust is the public key hash of the certificate that ServerDash made
	// itself, or empty.
	Trust string
	// Program is used instead of Docker, with its files in Dir. For tests.
	Program, Dir string

	startMu sync.Mutex

	mu         sync.Mutex
	ready      bool
	step, fail string // of the installation
	pipe       *pipe  // nil while it does not run
	stop       func()
	views      map[*View]bool
	idle       *time.Timer
}

// New looks in the background whether the browser is installed.
func New() *Browser {
	b := &Browser{views: map[*View]bool{}}
	go b.check()
	return b
}

// Status is what the page shows before the browser can be used.
type Status struct {
	Ready  bool            `json:"ready"`
	Step   string          `json:"step,omitempty"` // set while it is being installed
	Error  string          `json:"error,omitempty"`
	Docker installs.Engine `json:"docker"`
}

// Ready is the last known answer to whether the browser is installed.
func (b *Browser) Ready() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ready
}

func (b *Browser) Status() Status {
	s := Status{}
	b.mu.Lock()
	s.Step = b.step
	b.mu.Unlock()
	if s.Step == "" {
		if s.Docker = installs.CheckEngine(); s.Docker.OK {
			b.check()
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	s.Ready, s.Error = b.ready, b.fail
	return s
}

func docker(ctx context.Context, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "docker", args...).Output()
	return strings.TrimSpace(string(out)), err
}

// check returns when the image was made.
func (b *Browser) check() (made time.Time) {
	ok := b.Program != ""
	if !ok {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		out, err := docker(ctx, "image", "inspect", "--format", `{{index .Config.Labels "`+label+`"}} {{.Created}}`, name)
		got, when, _ := strings.Cut(out, " ")
		ok = err == nil && got == version
		made, _ = time.Parse(time.RFC3339Nano, when)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ready = ok
	return made
}

// Install makes the image in the background.
func (b *Browser) Install() error {
	if e := installs.CheckEngine(); !e.OK {
		return installs.InputError(e.Reason)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.step != "" {
		return nil
	}
	b.step, b.fail = "Downloading the browser. This takes a few minutes", ""
	go func() {
		err := build()
		b.check()
		b.mu.Lock()
		defer b.mu.Unlock()
		b.step = ""
		if err != nil {
			log.Print("browser: ", err)
			b.fail = err.Error()
		}
	}()
	return nil
}

func build(more ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", append([]string{"build", "-t", name, "--label", label + "=" + version}, append(more, "-")...)...)
	cmd.Stdin = strings.NewReader(dockerfile)
	cmd.WaitDelay = 5 * time.Second
	if out, err := cmd.CombinedOutput(); err != nil {
		text := strings.TrimSpace(strings.ToValidUTF8(installs.Plain(string(out)), "?"))
		return fmt.Errorf("the browser could not be installed: %s", text[max(0, len(text)-600):])
	}
	docker(ctx, "image", "prune", "-f", "--filter", "label="+label) // the one it replaces
	return nil
}

// refresh gets a newer Chromium when the current one is old.
func (b *Browser) refresh() {
	made := b.check()
	if made.IsZero() || time.Since(made) < maxAge {
		return
	}
	b.mu.Lock()
	busy := b.step != "" || b.pipe != nil
	b.mu.Unlock()
	if busy {
		return
	}
	if err := build("--pull", "--no-cache"); err != nil {
		log.Print("browser: update: ", err)
	}
}

// command starts Chromium with its control pipes on standard input and output.
func (b *Browser) command(scale int) *exec.Cmd {
	flags := []string{"--headless=new", "--remote-debugging-pipe", "--no-first-run", "--no-default-browser-check", "--disable-gpu",
		"--disable-background-networking", "--disable-component-update", "--disable-sync", "--mute-audio",
		"--no-sandbox", // needs rights that the container does not have; the container is the sandbox
		fmt.Sprintf("--force-device-scale-factor=%d", scale)}
	if b.Trust != "" {
		flags = append(flags, "--ignore-certificate-errors-spki-list="+b.Trust)
	}
	const script = `rm -f "$1"/Singleton*; d=$1; shift; p=$1; shift; exec "$p" "--user-data-dir=$d" "$@" 3<&0 4>&1 </dev/null >/dev/null`
	if b.Program != "" {
		return exec.Command("sh", append([]string{"-c", script, "sh", b.Dir, b.Program}, flags...)...)
	}
	args := []string{"run", "--rm", "-i", "--init", "--name", name, "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--shm-size", "512m", "--memory", "2g", "--pids-limit", "2000", "-v", name + ":/data"}
	if runtime.GOOS == "linux" {
		args = append(args, "--network", "host")
	} else { // Docker Desktop: the server is another computer
		flags = append(flags, "--host-resolver-rules=MAP localhost host.docker.internal, MAP *.localhost host.docker.internal, MAP 127.0.0.1 host.docker.internal")
	}
	args = append(args, name, "sh", "-c", script, "sh", "/data", "chromium")
	return exec.Command("docker", append(args, flags...)...)
}

// start makes sure that Chromium runs.
func (b *Browser) start(ctx context.Context, scale int) (*pipe, error) {
	b.startMu.Lock()
	defer b.startMu.Unlock()
	b.mu.Lock()
	p := b.pipe
	b.mu.Unlock()
	if p != nil {
		return p, nil
	}
	if b.Program == "" { // one that was left behind
		docker(ctx, "rm", "-f", name)
	}
	cmd := b.command(scale)
	in, err1 := cmd.StdinPipe()
	out, err2 := cmd.StdoutPipe()
	var problem tail
	cmd.Stderr = &problem
	if err := errors.Join(err1, err2); err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p = newPipe(in)
	go func() {
		p.read(out, func(m message) { b.event(p, m) })
		in.Close()
		cmd.Wait()
		b.ended(p)
	}()
	stop := func() {
		in.Close() // Chromium ends when nobody controls it
		select {
		case <-p.done:
		case <-time.After(10 * time.Second):
			if b.Program == "" {
				docker(context.Background(), "rm", "-f", name)
			}
			cmd.Process.Kill()
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	err := p.call(ctx, "", "Target.setDiscoverTargets", obj{"discover": true}, nil)
	if err != nil {
		stop()
		text := problem.String()
		log.Printf("browser: %v: %s", err, text)
		return nil, fmt.Errorf("the browser did not start: %s", firstNonEmpty(text, err.Error()))
	}
	p.send("", "Browser.setDownloadBehavior", obj{"behavior": "deny", "eventsEnabled": true})
	b.mu.Lock()
	b.pipe, b.stop = p, stop
	b.mu.Unlock()
	return p, nil
}

func firstNonEmpty(a, b string) string {
	if a = strings.TrimSpace(a); a != "" {
		return a
	}
	return b
}

// ended closes the views of a Chromium that is gone.
func (b *Browser) ended(p *pipe) {
	b.mu.Lock()
	var left []*View
	if b.pipe == p {
		b.pipe, b.stop = nil, nil
	}
	for v := range b.views {
		if v.pipe == p {
			left = append(left, v)
		}
	}
	b.mu.Unlock()
	for _, v := range left {
		v.end(errStopped)
	}
}

// Stop ends Chromium.
func (b *Browser) Stop() {
	b.mu.Lock()
	stop := b.stop
	b.pipe, b.stop = nil, nil
	b.mu.Unlock()
	if stop != nil {
		stop()
	}
}

func (b *Browser) add(v *View) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.views[v] = true
	if b.idle != nil {
		b.idle.Stop()
	}
}

func (b *Browser) remove(v *View) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.views[v] {
		return
	}
	delete(b.views, v)
	if len(b.views) > 0 {
		return
	}
	if b.idle != nil {
		b.idle.Stop()
	}
	b.idle = time.AfterFunc(idleTime, func() {
		b.mu.Lock()
		used := len(b.views) > 0
		b.mu.Unlock()
		if !used {
			b.Stop()
			if b.Program == "" {
				b.refresh()
			}
		}
	})
}

// tail keeps the end of what is written to it.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	t.b = t.b[max(0, len(t.b)-600):]
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.ToValidUTF8(string(t.b), "?")
}

var _ io.Writer = (*tail)(nil)
