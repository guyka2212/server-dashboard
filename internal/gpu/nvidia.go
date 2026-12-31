// Package gpu reads graphics card usage.
package gpu

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/guyka2212/server-dashboard/internal/model"
)

const query = "index,uuid,name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw,power.limit,power.min_limit,power.max_limit"

func smi(args ...string) (string, error) {
	bin, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return "", errors.New(msg)
		}
		return "", err
	}
	return string(out), nil
}

func num(s string) *float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil { // "[N/A]", "[Not Supported]", "-"
		return nil
	}
	return &v
}

func mib(s string) *uint64 {
	v := num(s)
	if v == nil {
		return nil
	}
	b := uint64(*v) << 20
	return &b
}

func parseGPUs(s string) []model.GPU {
	r := csv.NewReader(strings.NewReader(s))
	r.TrimLeadingSpace = true
	r.FieldsPerRecord = -1
	rows, _ := r.ReadAll()
	var out []model.GPU
	for _, f := range rows {
		if len(f) != 11 {
			continue
		}
		idx, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		out = append(out, model.GPU{Index: idx, ID: f[1], Name: f[2], Utilization: num(f[3]), MemoryUsed: mib(f[4]),
			MemoryTotal: mib(f[5]), Temperature: num(f[6]), PowerDraw: num(f[7]), PowerLimit: num(f[8]),
			PowerMin: num(f[9]), PowerMax: num(f[10])})
	}
	return out
}

// parsePmon reads "nvidia-smi pmon". Its columns differ between driver
// versions, so they are looked up in the header.
func parsePmon(s string, cards int) map[int32]model.GPUUse {
	col := map[string]int{}
	out := map[int32]model.GPUUse{}
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, "#") {
			if len(col) == 0 {
				for i, n := range strings.Fields(strings.TrimPrefix(line, "#")) {
					col[strings.ToLower(n)] = i
				}
			}
			continue
		}
		f := strings.Fields(line)
		get := func(name string) string {
			if i, ok := col[name]; ok && i < len(f) {
				return f[i]
			}
			return ""
		}
		pid, err := strconv.ParseInt(get("pid"), 10, 32)
		if err != nil {
			continue
		}
		u := out[int32(pid)]
		if v := num(get("sm")); v != nil {
			// Averaged over all cards, so 100% means every GPU is busy.
			u.Percent = add(u.Percent, *v/float64(max(cards, 1)))
		} else if u.Percent == nil {
			u.Percent = new(float64) // "-" means idle in this sample
		}
		if v := mib(get("fb")); v != nil {
			sum := *v
			if u.Memory != nil {
				sum += *u.Memory
			}
			u.Memory = &sum
		}
		out[int32(pid)] = u
	}
	return out
}

func add(p *float64, v float64) *float64 {
	if p != nil {
		v += *p
	}
	return &v
}

func nvidia() ([]model.GPU, map[int32]model.GPUUse, bool) {
	s, err := smi("--query-gpu="+query, "--format=csv,noheader,nounits")
	if err != nil {
		return nil, nil, false
	}
	cards := parseGPUs(s)
	if len(cards) == 0 {
		return nil, nil, false
	}
	s, err = smi("pmon", "-c", "1", "-s", "um")
	if err != nil {
		return cards, nil, true
	}
	return cards, parsePmon(s, len(cards)), true
}

// SetPower limits how many watts an NVIDIA card may draw.
func SetPower(id string, watts float64) error {
	_, err := smi("-i", id, "-pl", fmt.Sprintf("%.0f", watts))
	return err
}
