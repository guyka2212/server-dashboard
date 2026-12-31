package procs

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// Containers lists running Docker and Podman containers by ID.
func Containers() map[string]Container {
	out := map[string]Container{}
	for _, rt := range []string{"docker", "podman"} {
		bin, err := exec.LookPath(rt)
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		b, err := exec.CommandContext(ctx, bin, "ps", "--no-trunc", "--format", "{{.ID}}\t{{.Names}}\t{{.Image}}").Output()
		cancel()
		if err != nil {
			continue
		}
		parseContainers(string(b), rt, out)
	}
	return out
}

func parseContainers(s, rt string, out map[string]Container) {
	for _, line := range strings.Split(s, "\n") {
		f := strings.Split(strings.TrimSpace(line), "\t")
		if len(f) != 3 {
			continue
		}
		// With legacy links Docker lists several names; the own one has no slash.
		name := f[1]
		for _, n := range strings.Split(f[1], ",") {
			if !strings.Contains(n, "/") {
				name = n
				break
			}
		}
		if _, dup := out[f[0]]; !dup { // podman may answer to "docker" too
			out[f[0]] = Container{ID: f[0], Name: name, Image: f[2], Runtime: rt}
		}
	}
}
