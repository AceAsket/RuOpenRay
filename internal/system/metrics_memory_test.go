package system

import "testing"

func TestParseMemoryStatsLowRAMAndZram(t *testing.T) {
	lowNoSwap := `
MemTotal:         131072 kB
MemFree:           20480 kB
MemAvailable:      40960 kB
SwapTotal:             0 kB
SwapFree:              0 kB
`
	got := ParseMemoryStats(lowNoSwap, "Filename\tType\tSize\tUsed\tPriority\n")
	if got["lowMemory"] != true || got["zramActive"] != false || got["zramRecommended"] != true {
		t.Fatalf("expected lowMemory & zramRecommended without swap, got %#v", got)
	}

	lowWithZram := `
MemTotal:         262144 kB
MemAvailable:     100000 kB
SwapTotal:        131072 kB
SwapFree:         120000 kB
`
	swaps := "Filename\tType\tSize\tUsed\tPriority\n/dev/zram0\tpartition\t131072\t11072\t100\n"
	gotZram := ParseMemoryStats(lowWithZram, swaps)
	if gotZram["lowMemory"] != true || gotZram["zramActive"] != true || gotZram["zramRecommended"] != false {
		t.Fatalf("expected zramActive=true and zramRecommended=false, got %#v", gotZram)
	}
	if gotZram["zramBytes"].(uint64) != 131072*1024 {
		t.Fatalf("zramBytes = %v, want %d", gotZram["zramBytes"], 131072*1024)
	}

	bigRAM := `
MemTotal:        1048576 kB
MemAvailable:     700000 kB
SwapTotal:             0 kB
SwapFree:              0 kB
`
	gotBig := ParseMemoryStats(bigRAM, "")
	if gotBig["lowMemory"] != false || gotBig["zramRecommended"] != false {
		t.Fatalf("1 GiB router should not recommend zram, got %#v", gotBig)
	}
}
