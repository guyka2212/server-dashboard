package installs

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const (
	label   = "serverdash.app"
	network = "serverdash" // the apps reach each other here by their ID
)

// docker runs a command and returns what it prints. env is passed to the
// client, so that secrets do not show up in the list of processes.
func docker(ctx context.Context, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Env = append(os.Environ(), env...)
	cmd.WaitDelay = 5 * time.Second
	var errOut strings.Builder
	cmd.Stderr = &errOut
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(errOut.String())
		msg = strings.TrimPrefix(msg, "Error response from daemon: ")
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	return strings.TrimSpace(string(out)), nil
}

// Engine tells whether Docker can be used.
type Engine struct {
	OK     bool   `json:"ok"`
	Reason string `json:"reason,omitempty"`
	// CanInstall is whether ServerDash can install Docker itself.
	CanInstall bool `json:"can_install"`
	NVIDIA     bool `json:"nvidia"`
}

// CheckEngine asks Docker.
func CheckEngine() Engine {
	root := runtime.GOOS == "linux" && os.Geteuid() == 0
	if _, err := exec.LookPath("docker"); err != nil {
		reason := "Fast installs needs Docker, which is not installed on this server."
		if runtime.GOOS == "windows" {
			reason += " On Windows, install Docker Desktop with Linux containers."
		}
		return Engine{Reason: reason, CanInstall: root}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := docker(ctx, nil, "info", "--format", "{{.OSType}} {{json .Runtimes}}")
	if err != nil {
		return Engine{Reason: "Docker is installed but does not answer: " + err.Error()}
	}
	if !strings.HasPrefix(out, "linux") {
		return Engine{Reason: "Docker is set to Windows containers. These apps need Linux containers."}
	}
	return Engine{OK: true, NVIDIA: strings.Contains(out, `"nvidia"`)}
}

// installDocker runs Docker's own installation script.
func installDocker(ctx context.Context, dir string, step func(string)) error {
	step("Downloading Docker")
	r, err := (&http.Client{Timeout: time.Minute}).Get("https://get.docker.com")
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return fmt.Errorf("download get.docker.com: %s", r.Status)
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return err
	}
	name := filepath.Join(dir, "get-docker.sh")
	defer os.Remove(name)
	if err := os.WriteFile(name, b, 0o600); err != nil {
		return err
	}
	step("Installing Docker. This takes a few minutes")
	out, err := exec.CommandContext(ctx, "sh", name).CombinedOutput()
	if err != nil {
		text := strings.TrimSpace(string(out))
		return fmt.Errorf("Docker's installer failed: %s", text[max(0, len(text)-400):])
	}
	for range 15 {
		if CheckEngine().OK {
			return nil
		}
		time.Sleep(time.Second)
	}
	return errors.New("Docker is installed but did not start")
}

// pull downloads an image and reports how many of its parts are there.
func pull(ctx context.Context, image string, step func(string)) error {
	cmd := exec.CommandContext(ctx, "docker", "pull", image)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var errOut strings.Builder
	cmd.Stderr = &errOut
	if err := cmd.Start(); err != nil {
		return err
	}
	all, done := 0, 0
	for sc := bufio.NewScanner(out); sc.Scan(); {
		switch line := sc.Text(); {
		case strings.HasSuffix(line, ": Pulling fs layer"):
			all++
		case strings.HasSuffix(line, ": Pull complete"):
			done++
		}
		if all > 0 {
			step(fmt.Sprintf("Downloading %s, %d of %d parts", image, min(done, all), all))
		}
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("could not download %s: %s", image, strings.TrimSpace(errOut.String()))
	}
	return nil
}

// fetch gets the images of an app. Without all, it only makes those again that
// come from a Dockerfile; Docker itself downloads others that are missing.
func fetch(ctx context.Context, a *App, all bool, step func(string)) error {
	for _, s := range a.Services {
		var err error
		if s.Build != "" {
			step("Building " + a.Name)
			err = build(ctx, s.Image, s.Build)
		} else if all {
			step("Downloading " + s.Image)
			err = pull(ctx, s.Image, step)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func build(ctx context.Context, image, dir string) error {
	if !exists(filepath.Join(dir, "Dockerfile")) {
		return fmt.Errorf("there is no Dockerfile in %s", dir)
	}
	cmd := exec.CommandContext(ctx, "docker", "build", "-t", image, dir)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		text := strings.TrimSpace(strings.ToValidUTF8(Plain(string(out)), "?"))
		return fmt.Errorf("the Dockerfile has a problem: %s", text[max(0, len(text)-1500):])
	}
	return nil
}

type container struct {
	Name, State, Status string
	App, Service        string
}

// containers lists what belongs to Fast installs.
func containers(ctx context.Context) ([]container, error) {
	out, err := docker(ctx, nil, "ps", "-a", "--filter", "label="+label, "--format",
		`{"Name":{{json .Names}},"State":{{json .State}},"Status":{{json .Status}},"App":{{json (.Label "`+label+`")}},"Service":{{json (.Label "serverdash.service")}}}`)
	if err != nil || out == "" {
		return nil, err
	}
	var list []container
	for _, line := range strings.Split(out, "\n") {
		var c container
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, nil
}

func ensureNetwork(ctx context.Context, name string) error {
	if _, err := docker(ctx, nil, "network", "inspect", name); err == nil {
		return nil
	}
	_, err := docker(ctx, nil, "network", "create", "--label", label+"=", name)
	if err != nil { // another app may have made it just now
		if _, e := docker(ctx, nil, "network", "inspect", name); e == nil {
			return nil
		}
	}
	return err
}

var ansi = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]|\x1b\\][^\x07\x1b]*(\x07|\x1b\\\\)|\x1b[()][0-9A-Za-z]|\x1b.")

// Plain removes colours, and progress that was written over.
func Plain(s string) string {
	s = strings.ReplaceAll(ansi.ReplaceAllString(s, ""), "\r\n", "\n")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		l = strings.TrimRight(l, "\r")
		lines[i] = l[strings.LastIndexByte(l, '\r')+1:]
	}
	return strings.Map(func(r rune) rune {
		if r < ' ' && r != '\n' && r != '\t' || r == 0x7f {
			return -1
		}
		return r
	}, strings.Join(lines, "\n"))
}
