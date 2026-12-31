package limits

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/guyka2212/server-dashboard/internal/model"
	"github.com/guyka2212/server-dashboard/internal/procs"
)

// These tests limit real processes, which needs root or administrator rights
// and changes the system, so they only run when asked to:
//
//	sudo SERVERDASH_INTEGRATION=1 go test ./internal/limits

func TestMain(m *testing.M) {
	switch os.Getenv("SERVERDASH_HELPER") {
	case "burn":
		fmt.Println("ready")
		for range runtime.NumCPU() {
			go func() {
				for {
				}
			}()
		}
		time.Sleep(time.Minute)
		os.Exit(0)
	case "eat":
		fmt.Println("ready")
		bufio.NewReader(os.Stdin).ReadString('\n')
		b := make([]byte, 300<<20)
		for i := 0; i < len(b); i += 1024 {
			b[i] = 1
		}
		fmt.Println("done")
		runtime.KeepAlive(b)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func integration(t *testing.T) {
	if os.Getenv("SERVERDASH_INTEGRATION") == "" {
		t.Skip("set SERVERDASH_INTEGRATION=1 to run")
	}
	if !procs.Elevated() {
		t.Fatal("needs root or administrator rights")
	}
}

func usage(t *testing.T, pid int) float64 {
	t.Helper()
	seconds := func() float64 {
		var l procs.Lister
		ps, err := l.List()
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range ps {
			if int(p.PID) == pid {
				return p.CPUSeconds
			}
		}
		t.Fatal("the process is gone")
		return 0
	}
	time.Sleep(time.Second)
	a, start := seconds(), time.Now()
	time.Sleep(4 * time.Second)
	return (seconds() - a) / time.Since(start).Seconds() / float64(runtime.NumCPU()) * 100
}

func app(cmd *exec.Cmd, id string) *model.App {
	return &model.App{ID: id + strconv.Itoa(cmd.Process.Pid), Kind: model.KindProcess, PIDs: []int32{int32(cmd.Process.Pid)}, Running: true}
}

func TestProcessCPU(t *testing.T) {
	integration(t)
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "SERVERDASH_HELPER=burn")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	a := app(cmd, "burn")
	limit := model.Limit{CPUPercent: 20}
	if err := New().Apply(a, limit, model.Limit{}); err != nil {
		t.Fatal(err)
	}
	if u := usage(t, cmd.Process.Pid); u < 10 || u > 27 {
		t.Errorf("uses %.1f%% with a limit of 20%%", u)
	}
	// A new limiter stands for a restarted dashboard: it must still find the
	// limit and be able to change and to lift it.
	l := New()
	tighter := model.Limit{CPUPercent: 8}
	if err := l.Apply(a, tighter, limit); err != nil {
		t.Fatal(err)
	}
	if u := usage(t, cmd.Process.Pid); u < 3 || u > 13 {
		t.Errorf("uses %.1f%% with a limit of 8%%", u)
	}
	if err := l.Apply(a, model.Limit{}, tighter); err != nil {
		t.Fatal(err)
	}
	if u := usage(t, cmd.Process.Pid); u < 45 {
		t.Errorf("still only uses %.1f%% after the limit was removed", u)
	}
}

func TestProcessMemory(t *testing.T) {
	integration(t)
	for _, c := range []struct {
		mb    uint64
		fails bool
	}{{1024, false}, {128, true}} {
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), "SERVERDASH_HELPER=eat")
		in, _ := cmd.StdinPipe()
		out, _ := cmd.StdoutPipe()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		r := bufio.NewReader(out)
		r.ReadString('\n')
		a := app(cmd, "eat")
		// Without this, Linux would swap instead of enforcing.
		if err := New().Apply(a, model.Limit{MemoryBytes: c.mb << 20}, model.Limit{}); err != nil {
			t.Fatal(err)
		}
		noSwap(t, a)
		in.Write([]byte("\n"))
		r.ReadString('\n')
		if err := cmd.Wait(); (err != nil) != c.fails {
			t.Errorf("300 MB with a limit of %d MB: %v", c.mb, err)
		}
	}
}
