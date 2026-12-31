package gpu

import "testing"

func TestNvidia(t *testing.T) {
	g := parseGPUs("0, GPU-1, NVIDIA RTX A4000, 37, 2048, 16376, 51, 70.12, 140.00, 100.00, 140.00\n1, GPU-2, Tesla, [N/A], 1, 2, 3, [N/A], [N/A], [N/A], [N/A]\n")
	if len(g) != 2 || *g[0].Utilization != 37 || *g[0].MemoryUsed != 2048<<20 || *g[0].PowerMin != 100 || g[1].Utilization != nil || g[1].PowerDraw != nil {
		t.Fatalf("%+v", g)
	}
	use := parsePmon(`# gpu         pid   type     sm    mem    enc    dec    jpg    ofa     fb   ccpm    command
# Idx           #    C/G      %      %      %      %      %      %     MB     MB    name
    0       1234     C     40     10      -      -      -      -   1500      0    python
    1       1234     C     20     10      -      -      -      -    500      0    python
    0         99     G      -      -      -      -      -      -     12      0    Xorg
    1          -     -      -      -      -      -      -      -      -      -    -
`, 2)
	if len(use) != 2 || *use[1234].Percent != 30 || *use[1234].Memory != 2000<<20 || *use[99].Percent != 0 {
		t.Fatalf("%+v", use)
	}
}

func TestCombine(t *testing.T) {
	card := "luid_0x00000000_0x0000C4F5_phys_0"
	cards, use := combine(
		map[string]float64{"pid_5_" + card + "_eng_0_engtype_3D": 30, "pid_6_" + card + "_eng_0_engtype_3D": 25, "pid_5_" + card + "_eng_1_engtype_Copy": 10},
		map[string]float64{"pid_5_" + card: 4096},
		map[string]float64{card: 1 << 20, "luid_0x0_0x1_phys_0": 0})
	if len(cards) != 1 || *cards[0].Utilization != 55 || *cards[0].MemoryUsed != 1<<20 {
		t.Fatalf("%+v", cards)
	}
	if *use[5].Percent != 30 || *use[5].Memory != 4096 || *use[6].Percent != 25 {
		t.Fatalf("%+v", use)
	}
}

func TestReadDoesNotFail(t *testing.T) {
	cards, _ := Read()
	t.Logf("%d cards", len(cards))
}
