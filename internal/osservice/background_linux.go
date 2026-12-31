package osservice

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Systems without systemd, such as containers and GitHub Codespaces, get a
// plain background process instead of a service.

const cronPath = "/etc/cron.d/serverdash"

func savedArgs(dataDir string) []string {
	var args []string
	if b, err := os.ReadFile(filepath.Join(dataDir, "start.json")); err == nil {
		json.Unmarshal(b, &args)
	}
	return args
}

func pidFile(dataDir string) string { return filepath.Join(dataDir, "serverdash.pid") }

// runningPID returns the process ID of the background process, or 0.
func runningPID(dataDir string) int {
	b, err := os.ReadFile(pidFile(dataDir))
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid < 2 {
		return 0
	}
	// After a restart the number may belong to a different program.
	cmd, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	f := strings.Split(string(cmd), "\x00")
	if len(f) < 2 || !strings.HasPrefix(filepath.Base(f[0]), "serverdash") || f[1] != "run" {
		return 0
	}
	return pid
}

func stopBackground(dataDir string) (bool, error) {
	pid := runningPID(dataDir)
	if pid == 0 {
		return false, nil
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		return false, err
	}
	for range 100 {
		if runningPID(dataDir) == 0 {
			return true, os.Remove(pidFile(dataDir))
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false, errors.New("ServerDash did not stop")
}

// Background starts "serverdash run" detached from the terminal, replacing
// the one that may be running. It reports whether it will start at boot.
func Background(args []string, dataDir, listen string, wantBoot bool) (atBoot bool, err error) {
	bin, err := os.Executable()
	if err != nil {
		return false, err
	}
	if os.Geteuid() == 0 {
		if err := os.MkdirAll(filepath.Dir(binPath), 0o755); err != nil {
			return false, err
		}
		if err := copyFile(bin, binPath); err != nil {
			return false, err
		}
		bin = binPath
	}
	if _, err := stopBackground(dataDir); err != nil {
		return false, err
	}
	logName := filepath.Join(dataDir, "serverdash.log")
	out, err := os.OpenFile(logName, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return false, err
	}
	defer out.Close()
	cmd := exec.Command(bin, append([]string{"run"}, args...)...)
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // survives closing the terminal
	if err := cmd.Start(); err != nil {
		return false, err
	}
	died := make(chan struct{})
	go func() { cmd.Wait(); close(died) }()
	if err := WaitFor(listen, died); err != nil {
		cmd.Process.Kill()
		b, _ := os.ReadFile(logName)
		return false, fmt.Errorf("%w\n%s", err, strings.TrimSpace(string(b)))
	}
	b, err := json.Marshal(args)
	if err == nil {
		err = os.WriteFile(filepath.Join(dataDir, "start.json"), b, 0o600)
	}
	if err == nil {
		err = os.WriteFile(pidFile(dataDir), []byte(strconv.Itoa(cmd.Process.Pid)), 0o600)
	}
	if err != nil {
		cmd.Process.Kill()
		return false, err
	}
	if !wantBoot {
		if err := os.Remove(cronPath); err != nil && !errors.Is(err, os.ErrNotExist) && os.Geteuid() == 0 {
			return false, err
		}
		return false, nil
	}
	return startAtBoot(args)
}

// startAtBoot uses cron, if it is running.
func startAtBoot(args []string) (bool, error) {
	if os.Geteuid() != 0 {
		return false, nil
	}
	if st, err := os.Stat(filepath.Dir(cronPath)); err != nil || !st.IsDir() || !cronRuns() {
		return false, nil
	}
	cmd := binPath + " start -at-boot"
	for _, a := range args {
		if strings.ContainsAny(a, "'%\n") {
			return false, nil // cannot be written in a cron file safely
		}
		cmd += " '" + a + "'"
	}
	line := "@reboot root " + cmd + " >/dev/null 2>&1\n"
	return true, os.WriteFile(cronPath, []byte(line), 0o644)
}

func cronRuns() bool {
	names, _ := filepath.Glob("/proc/[0-9]*/comm")
	for _, n := range names {
		b, _ := os.ReadFile(n)
		if s := strings.TrimSpace(string(b)); s == "cron" || s == "crond" {
			return true
		}
	}
	return false
}
