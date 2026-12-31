package gpu

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/guyka2212/server-dashboard/internal/model"
)

// Read returns the cards and the usage per process.
func Read() ([]model.GPU, map[int32]model.GPUUse) {
	cards, use, _ := nvidia()
	return append(cards, sysfs("/sys/class/drm", len(cards))...), use
}

// sysfs finds AMD cards, whose driver publishes usage as plain files.
func sysfs(root string, index int) []model.GPU {
	dirs, _ := filepath.Glob(filepath.Join(root, "card[0-9]*", "device"))
	var out []model.GPU
	for _, d := range dirs {
		if strings.Contains(filepath.Base(filepath.Dir(d)), "-") {
			continue // a connector such as card0-HDMI-A-1
		}
		read := func(name string) *uint64 {
			b, err := os.ReadFile(filepath.Join(d, name))
			if err != nil {
				return nil
			}
			v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
			if err != nil {
				return nil
			}
			return &v
		}
		busy := read("gpu_busy_percent")
		if busy == nil {
			continue
		}
		pct := float64(*busy)
		g := model.GPU{Index: index, ID: "sysfs:" + filepath.Base(filepath.Dir(d)), Name: "AMD GPU", Utilization: &pct,
			MemoryUsed: read("mem_info_vram_used"), MemoryTotal: read("mem_info_vram_total")}
		if b, err := os.ReadFile(filepath.Join(d, "product_name")); err == nil && len(strings.TrimSpace(string(b))) > 0 {
			g.Name = strings.TrimSpace(string(b))
		}
		if t, _ := filepath.Glob(filepath.Join(d, "hwmon", "hwmon*", "temp1_input")); len(t) > 0 {
			rel, _ := filepath.Rel(d, t[0])
			if v := read(rel); v != nil {
				c := float64(*v) / 1000
				g.Temperature = &c
			}
		}
		out = append(out, g)
		index++
	}
	return out
}
