// Package osservice installs ServerDash as a service that starts at boot.
package osservice

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	binPath  = "/usr/local/bin/serverdash"
	unitPath = "/etc/systemd/system/serverdash.service"
)

// DataDir is the default data directory.
func DataDir() string {
	if os.Geteuid() == 0 {
		return "/var/lib/serverdash"
	}
	d, err := os.UserConfigDir()
	if err != nil {
		d = "."
	}
	return filepath.Join(d, "serverdash")
}

func quote(s string) string {
	s = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%", "$", "$$").Replace(s)
	return `"` + s + `"`
}

// unquote is the reverse of quote, for several values separated by spaces.
func unquote(s string) []string {
	var out []string
	var cur strings.Builder
	in := false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"':
			if in {
				out = append(out, cur.String())
				cur.Reset()
			}
			in = !in
		case !in:
		case (c == '\\' || c == '%' || c == '$') && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
		default:
			cur.WriteByte(c)
		}
	}
	return out
}

func unit(args []string) string {
	line := binPath
	for _, a := range append([]string{"run"}, args...) {
		line += " " + quote(a)
	}
	return fmt.Sprintf(`[Unit]
Description=ServerDash server dashboard
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=%s
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
`, line)
}

func systemctl(args ...string) error {
	out, err := exec.Command("systemctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %s: %s", strings.Join(args, " "), strings.TrimSpace(string(out)))
	}
	return nil
}

// HasServices reports whether this system can run ServerDash as a service.
func HasServices() bool {
	_, err := os.Stat("/run/systemd/system")
	return err == nil
}

// Check reports why the service cannot be managed, if so.
func Check() error {
	if HasServices() && os.Geteuid() != 0 {
		return errors.New("run this as root, for example with sudo")
	}
	return nil
}

// Installed reports whether the service exists.
func Installed() bool {
	_, err := os.Stat(unitPath)
	return err == nil && HasServices()
}

// PreviousArgs returns the options ServerDash was started with last time.
func PreviousArgs(dataDir string) []string {
	if !HasServices() {
		return savedArgs(dataDir)
	}
	b, _ := os.ReadFile(unitPath)
	for _, line := range strings.Split(string(b), "\n") {
		if cmd, ok := strings.CutPrefix(line, "ExecStart="+binPath+" "); ok {
			if a := unquote(cmd); len(a) > 0 {
				return a[1:] // without "run"
			}
		}
	}
	return nil
}

// ConfigPath is where config.conf is by default.
func ConfigPath() string {
	const system = "/etc/serverdash/config.conf"
	own := filepath.Join(DataDir(), "config.conf")
	if os.Geteuid() == 0 {
		return system
	}
	if _, err := os.Stat(own); err != nil {
		if _, err := os.Stat(system); err == nil {
			return system
		}
	}
	return own
}

// Stop stops ServerDash until the next start of the server. It reports
// whether it was running.
func Stop(dataDir string) (bool, error) {
	if err := Check(); err != nil {
		return false, err
	}
	if Installed() {
		running := systemctl("is-active", "--quiet", "serverdash") == nil
		return running, systemctl("stop", "serverdash")
	}
	return stopBackground(dataDir)
}

// Install copies the program and starts it as a service.
func Install(args []string, atBoot bool) error {
	if err := Check(); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := copyFile(self, binPath); err != nil {
		return err
	}
	if err := os.WriteFile(unitPath, []byte(unit(args)), 0o644); err != nil {
		return err
	}
	boot := "enable"
	if !atBoot {
		boot = "disable"
	}
	for _, c := range [][]string{{"daemon-reload"}, {boot, "serverdash"}, {"restart", "serverdash"}} {
		if err := systemctl(c...); err != nil {
			return err
		}
	}
	return nil
}

// Uninstall removes the service and the program but keeps the settings.
func Uninstall(dataDir string) error {
	if os.Geteuid() != 0 {
		return errors.New("run this as root, for example with sudo")
	}
	if Installed() {
		if err := systemctl("disable", "--now", "serverdash"); err != nil {
			return err
		}
		if err := errors.Join(os.Remove(unitPath), systemctl("daemon-reload")); err != nil {
			return err
		}
	}
	if _, err := stopBackground(dataDir); err != nil {
		return err
	}
	for _, f := range []string{cronPath, binPath} {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func copyFile(from, to string) error {
	if from == to {
		return nil
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	// Write beside it and rename: a running program cannot be overwritten.
	tmp := to + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err := errors.Join(err, out.Close()); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, to)
}

// Run calls f and closes its channel when the system asks us to stop.
func Run(f func(stop <-chan struct{}) error) error {
	stop := make(chan struct{})
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() { <-sig; close(stop) }()
	return f(stop)
}
