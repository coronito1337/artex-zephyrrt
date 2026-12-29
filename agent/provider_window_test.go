package agent

import "testing"

func TestCompactionConfigCarriesProfileOutputCap(t *testing.T) {
	cfg := compactionConfig(60_000, 4096)
	if cfg.ContextWindow != 60_000 || cfg.MaxOutputTokens != 4096 {
		t.Fatalf("compactionConfig = window %d output %d, want 60000/4096", cfg.ContextWindow, cfg.MaxOutputTokens)
	}
	if cfg := compactionConfig(60_000); cfg.MaxOutputTokens != 0 {
		t.Fatalf("default compactionConfig output=%d, want 0 (compactor default)", cfg.MaxOutputTokens)
	}
}

func TestContextWindowTokensDoesNotApplyCompactionFloor(t *testing.T) {
	cases := []struct {
		k, wantTokens, wantCompaction int
	}{
		{0, 200_000, 200_000},
		{-1, 200_000, 200_000},
		{8, 8_000, 32_000},
		{16, 16_000, 32_000},
		{31, 31_000, 32_000},
		{32, 32_000, 32_000},
		{200, 200_000, 200_000},
		{1000, 1_000_000, 1_000_000},
		{2000, 1_000_000, 1_000_000},
	}
	for _, tc := range cases {
		cfg := Config{ContextWindowK: tc.k}
		if got := cfg.ContextWindowTokens(); got != tc.wantTokens {
			t.Errorf("ContextWindowK=%d: ContextWindowTokens()=%d, want %d", tc.k, got, tc.wantTokens)
		}
		if got := cfg.CompactionWindow(); got != tc.wantCompaction {
			t.Errorf("ContextWindowK=%d: CompactionWindow()=%d, want %d", tc.k, got, tc.wantCompaction)
		}
	}
}
