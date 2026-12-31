package limits

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/guyka2212/server-dashboard/internal/model"
)

// noSwap makes sure the test process is stopped by the limit rather than
// being moved to swap.
func noSwap(t *testing.T, a *model.App) {
	_, dir, v2 := cgroupDirs(slug(a.ID))
	var err error
	if v2 {
		err = write("0", dir, "memory.swap.max")
	} else {
		err = write("0", dir, "memory.swappiness")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func output(t *testing.T, name string, args ...string) string {
	t.Helper()
	b, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, b)
	}
	return strings.TrimSpace(string(b))
}

func TestSystemd(t *testing.T) {
	integration(t)
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		t.Skip("no systemd")
	}
	const unit = "serverdash-test.service"
	file := filepath.Join("/etc/systemd/system", unit)
	if err := os.WriteFile(file, []byte("[Service]\nExecStart=/bin/sleep 300\nMemoryMax=500M\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	defer func() {
		exec.Command("systemctl", "stop", unit).Run()
		os.Remove(file)
		exec.Command("systemctl", "daemon-reload").Run()
	}()
	output(t, "systemctl", "daemon-reload")
	output(t, "systemctl", "start", unit)
	cg := cgroupRoot + output(t, "systemctl", "show", "-P", "ControlGroup", unit)
	read := func(f string) string { b, _ := os.ReadFile(filepath.Join(cg, f)); return strings.TrimSpace(string(b)) }

	a := &model.App{Kind: model.KindSystemd, Target: unit, Running: true}
	l := model.Limit{CPUPercent: 25, MemoryBytes: 100 << 20}
	if err := New().Apply(a, l, model.Limit{}); err != nil {
		t.Fatal(err)
	}
	if read("memory.max") != "104857600" || strings.HasPrefix(read("cpu.max"), "max") {
		t.Errorf("memory.max=%s cpu.max=%s", read("memory.max"), read("cpu.max"))
	}
	if err := New().Apply(a, model.Limit{}, l); err != nil {
		t.Fatal(err)
	}
	// The limit from the unit file has to be back.
	if read("memory.max") != "524288000" || !strings.HasPrefix(read("cpu.max"), "max") {
		t.Errorf("after removal: memory.max=%s cpu.max=%s", read("memory.max"), read("cpu.max"))
	}
	if err := New().Stop(a); err != nil {
		t.Error(err)
	}
}

func TestDocker(t *testing.T) {
	integration(t)
	image := os.Getenv("SERVERDASH_TEST_IMAGE")
	if image == "" {
		t.Skip("set SERVERDASH_TEST_IMAGE, for example to busybox")
	}
	const name = "serverdash-test"
	output(t, "docker", "run", "-d", "--rm", "--name", name, image, "sleep", "300")
	defer exec.Command("docker", "rm", "-f", name).Run()
	show := func() string {
		return output(t, "docker", "inspect", "-f", "{{.HostConfig.NanoCpus}} {{.HostConfig.Memory}}", name)
	}
	a := &model.App{Kind: model.KindContainer, Target: name, Runtime: "docker", Running: true}
	l := model.Limit{CPUPercent: 25, MemoryBytes: 100 << 20}
	if err := New().Apply(a, l, model.Limit{}); err != nil {
		t.Fatal(err)
	}
	if s := show(); strings.HasPrefix(s, "0 ") || !strings.HasSuffix(s, " 104857600") {
		t.Error("limits:", s)
	}
	if err := New().Apply(a, model.Limit{}, l); err != nil {
		t.Fatal(err)
	}
	if s := show(); strings.HasSuffix(s, " 104857600") {
		t.Error("after removal:", s)
	}
}
