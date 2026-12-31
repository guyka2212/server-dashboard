// Package osservice installs ServerDash as a service that starts at boot.
package osservice

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
	"golang.org/x/sys/windows/svc/mgr"
)

const name = "ServerDash"

// DataDir is the default data directory.
func DataDir() string {
	if windows.GetCurrentProcessToken().IsElevated() {
		if d, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0); err == nil {
			return filepath.Join(d, name)
		}
	}
	d, err := os.UserConfigDir()
	if err != nil {
		d = "."
	}
	return filepath.Join(d, name)
}

func binPath() (string, error) {
	d, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	return filepath.Join(d, name, "serverdash.exe"), err
}

// HasServices reports whether this system can run ServerDash as a service.
func HasServices() bool { return true }

func open() (*mgr.Mgr, *mgr.Service, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, nil, err
	}
	s, err := m.OpenService(name)
	if err != nil {
		m.Disconnect()
		return nil, nil, fmt.Errorf("the service is not installed: %w", err)
	}
	return m, s, nil
}

// Installed reports whether the service exists.
func Installed() bool {
	m, s, err := open()
	if err != nil {
		return false
	}
	s.Close()
	m.Disconnect()
	return true
}

// PreviousArgs returns the options ServerDash was started with last time.
func PreviousArgs(string) []string {
	m, s, err := open()
	if err != nil {
		return nil
	}
	defer m.Disconnect()
	defer s.Close()
	c, err := s.Config()
	if err != nil {
		return nil
	}
	a, err := windows.DecomposeCommandLine(c.BinaryPathName)
	if err != nil || len(a) < 2 {
		return nil
	}
	return a[2:] // without the program and "run"
}

// ConfigPath is where config.conf is by default.
func ConfigPath() string { return filepath.Join(DataDir(), "config.conf") }

// Stop stops ServerDash until the next start of the server. It reports
// whether it was running.
func Stop(string) (bool, error) {
	if err := Check(); err != nil {
		return false, err
	}
	m, s, err := open()
	if err != nil {
		return false, err
	}
	defer m.Disconnect()
	defer s.Close()
	st, err := s.Query()
	if err != nil {
		return false, err
	}
	return st.State != svc.Stopped, stop(s)
}

// Check reports why the service cannot be managed, if so.
func Check() error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("run this from a terminal opened with \"Run as administrator\"")
	}
	return nil
}

// Install copies the program and starts it as a service.
func Install(args []string, atBoot bool) error {
	if err := Check(); err != nil {
		return err
	}
	bin, err := binPath()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	if s, err := m.OpenService(name); err == nil { // an update
		err = errors.Join(stop(s), s.Delete())
		s.Close()
		if err != nil {
			return err
		}
	}
	if err := copyFile(bin); err != nil {
		return err
	}
	startType := uint32(mgr.StartAutomatic)
	if !atBoot {
		startType = mgr.StartManual
	}
	var s *mgr.Service
	for try := 0; ; try++ { // the old service takes a moment to disappear
		s, err = m.CreateService(name, bin, mgr.Config{DisplayName: name, Description: "Server dashboard: usage and limits.",
			StartType: startType}, append([]string{"run"}, args...)...)
		if err == nil {
			break
		}
		if err != windows.ERROR_SERVICE_MARKED_FOR_DELETE || try == 20 {
			return err
		}
		time.Sleep(500 * time.Millisecond)
	}
	defer s.Close()
	if err := s.SetRecoveryActions([]mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: 5 * time.Second}}, 86400); err != nil {
		return err
	}
	_ = eventlog.InstallAsEventCreate(name, eventlog.Error|eventlog.Warning|eventlog.Info) // fails if it is there already
	return s.Start()
}

func stop(s *mgr.Service) error {
	st, err := s.Query()
	if err != nil || st.State == svc.Stopped {
		return err
	}
	if _, err := s.Control(svc.Stop); err != nil {
		return err
	}
	for range 60 {
		if st, err = s.Query(); err != nil || st.State == svc.Stopped {
			return err
		}
		time.Sleep(500 * time.Millisecond)
	}
	return errors.New("the service did not stop")
}

// Uninstall removes the service and the program but keeps the settings.
func Uninstall(string) error {
	if err := Check(); err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return fmt.Errorf("the service is not installed: %w", err)
	}
	defer s.Close()
	if err := errors.Join(stop(s), s.Delete()); err != nil {
		return err
	}
	_ = eventlog.Remove(name)
	bin, err := binPath()
	if err != nil {
		return err
	}
	_ = os.Remove(bin + ".old")
	if sameAsSelf(bin) {
		// A running program cannot delete itself; let Windows do it.
		p, err := windows.UTF16PtrFromString(bin)
		if err != nil {
			return err
		}
		fmt.Println("The program file is deleted at the next restart of Windows.")
		return windows.MoveFileEx(p, nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT)
	}
	if err := retry(func() error { return os.Remove(bin) }); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("the service is removed; delete %s yourself: %w", bin, err)
	}
	return nil
}

// retry repeats f while the file is in use: a service counts as stopped a
// moment before its program has ended.
func retry(f func() error) error {
	var err error
	for range 40 {
		err = f()
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) && !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			return err
		}
		time.Sleep(250 * time.Millisecond)
	}
	return err
}

func sameAsSelf(name string) bool {
	self, err := os.Executable()
	if err != nil {
		return false
	}
	a, err1 := os.Stat(self)
	b, err2 := os.Stat(name)
	return err1 == nil && err2 == nil && os.SameFile(a, b)
}

func copyFile(to string) error {
	if sameAsSelf(to) {
		return nil
	}
	from, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	// A running program cannot be overwritten, only renamed. That happens
	// when "serverdash update" is run with the installed program itself.
	old := to + ".old"
	_ = os.Remove(old)
	err = retry(func() error { return os.Rename(to, old) })
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	out, err := os.Create(to)
	if err == nil {
		_, err = io.Copy(out, in)
		err = errors.Join(err, out.Close())
	}
	if err != nil {
		_ = os.Remove(to)
		return errors.Join(err, os.Rename(old, to))
	}
	_ = os.Remove(old) // fails while it is running; the next update removes it
	return nil
}

type handler struct {
	f   func(<-chan struct{}) error
	err error
}

func (h *handler) Execute(_ []string, req <-chan svc.ChangeRequest, st chan<- svc.Status) (bool, uint32) {
	stop, done := make(chan struct{}), make(chan error, 1)
	go func() { done <- h.f(stop) }()
	const accepts = svc.AcceptStop | svc.AcceptShutdown
	st <- svc.Status{State: svc.Running, Accepts: accepts}
	for {
		select {
		case h.err = <-done:
			if h.err != nil {
				log.Print(h.err)
				return true, 1
			}
			return false, 0
		case r := <-req:
			switch r.Cmd {
			case svc.Interrogate:
				st <- r.CurrentStatus
			case svc.Stop, svc.Shutdown:
				st <- svc.Status{State: svc.StopPending}
				close(stop)
				h.err = <-done
				return false, 0
			}
		}
	}
}

type eventWriter struct{ l *eventlog.Log }

func (w eventWriter) Write(b []byte) (int, error) { return len(b), w.l.Info(1, string(b)) }

// Run calls f and closes its channel when the system asks us to stop.
func Run(f func(stop <-chan struct{}) error) error {
	service, err := svc.IsWindowsService()
	if err != nil {
		return err
	}
	if service {
		if l, err := eventlog.Open(name); err == nil {
			defer l.Close()
			log.SetFlags(0)
			log.SetOutput(eventWriter{l})
		}
		h := &handler{f: f}
		return errors.Join(svc.Run(name, h), h.err)
	}
	stop := make(chan struct{})
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	go func() { <-sig; close(stop) }()
	return f(stop)
}
