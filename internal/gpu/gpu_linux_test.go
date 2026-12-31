package gpu

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSysfs(t *testing.T) {
	root := t.TempDir()
	for name, v := range map[string]string{"card0/device/vendor": "0x8086", "card1/device/gpu_busy_percent": "42\n",
		"card1/device/mem_info_vram_used": "100\n", "card1/device/mem_info_vram_total": "200\n",
		"card1/device/hwmon/hwmon3/temp1_input": "55000\n", "card1-DP-1/device/gpu_busy_percent": "1\n"} {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(v), 0o644)
	}
	g := sysfs(root, 2)
	if len(g) != 1 || g[0].Index != 2 || *g[0].Utilization != 42 || *g[0].MemoryTotal != 200 || *g[0].Temperature != 55 {
		t.Fatalf("%+v", g)
	}
}
