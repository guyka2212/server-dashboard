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

// Resume starts the installed service, now and at every boot.
func Resume() error { return systemctl("enable", "--now", "serverdash") }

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
func Install(args []string) error {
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
	for _, c := range [][]string{{"daemon-reload"}, {"enable", "serverdash"}, {"restart", "serverdash"}} {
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

// IsInstalledCopy reports whether file is the program the service uses.
func IsInstalledCopy(file string) bool { return file == binPath }
