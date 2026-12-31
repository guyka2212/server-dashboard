package shortcuts

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// The commands run as the account of ServerDash, so only an administrator may
// choose them. The website makes sure of that.
func checkUser(string) error { return nil }

func command(s Shortcut, script string, _ *os.File) (*exec.Cmd, error) {
	// PowerShell needs the mark at the start to read letters like ü.
	text := "\ufeff$ErrorActionPreference = 'Stop'\r\n" + strings.ReplaceAll(s.Commands, "\n", "\r\n") + "\r\nif ($LASTEXITCODE) { exit $LASTEXITCODE }\r\n"
	if err := os.WriteFile(script, []byte(text), 0o600); err != nil {
		return nil, err
	}
	cmd := exec.Command("powershell.exe", "-NoLogo", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	return cmd, nil
}

// Command prepares one program that runs in dir, as the account of ServerDash.
// When ctx ends, everything it started ends as well.
func Command(ctx context.Context, _, dir string, args []string) (*exec.Cmd, error) {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Cancel = func() error {
		return exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
	}
	cmd.WaitDelay = 2 * time.Second
	cmd.Dir = dir
	return cmd, nil
}

func stop(pid int, running func() bool) error {
	out, err := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).CombinedOutput()
	for range 50 {
		if !running() {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("the commands could not be stopped: %v %s", err, strings.TrimSpace(string(out)))
}
