package db

import "testing"

func TestNormalizeToolPack(t *testing.T) {
	for _, tc := range []struct {
		in, want string
		ok       bool
	}{
		{"", ToolPackAuto, true},
		{"auto", ToolPackAuto, true},
		{" AUTO ", ToolPackAuto, true},
		{"web", ToolPackWeb, true},
		{"network", ToolPackNetwork, true},
		{"mobile", ToolPackMobile, true},
		{"code", ToolPackCode, true},
		{"full", "", false},
		{"bogus", "", false},
	} {
		got, err := NormalizeToolPack(tc.in)
		if (err == nil) != tc.ok || got != tc.want {
			t.Errorf("NormalizeToolPack(%q) = %q, %v; want %q, ok=%v", tc.in, got, err, tc.want, tc.ok)
		}
	}
}
