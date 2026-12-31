package procs

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// TitleLabel is the label of a container with the name to show for it.
const TitleLabel = "serverdash.title"

// published reads the ports of the server that lead to a container, from text
// like "0.0.0.0:80->80/tcp, [::]:80->80/tcp, 0.0.0.0:8000-8002->8000-8002/tcp, 443/tcp".
func published(s string) []uint32 {
	var out []uint32
	for _, part := range strings.Split(s, ", ") {
		at, _, ok := strings.Cut(part, "->")
		if !ok {
			continue
		}
		from, to, isRange := strings.Cut(at[strings.LastIndexByte(at, ':')+1:], "-")
		a, err := strconv.ParseUint(from, 10, 16)
		b := a
		if err == nil && isRange {
			b, err = strconv.ParseUint(to, 10, 16)
		}
		for p := a; err == nil && p <= b && len(out) < 100; p++ {
			if !containsPort(out, uint32(p)) {
				out = append(out, uint32(p))
			}
		}
	}
	return out
}

// Containers lists running Docker and Podman containers by ID.
func Containers() map[string]Container {
	out := map[string]Container{}
	for _, rt := range []string{"docker", "podman"} {
		bin, err := exec.LookPath(rt)
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		b, err := exec.CommandContext(ctx, bin, "ps", "--no-trunc", "--format", "{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.Ports}}\t{{.Label \""+TitleLabel+"\"}}").Output()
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
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(f) != 5 {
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
			out[f[0]] = Container{ID: f[0], Name: name, Title: f[4], Image: f[2], Runtime: rt, Ports: published(f[3])}
		}
	}
}
