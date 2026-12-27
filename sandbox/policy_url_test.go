package sandbox

import (
	"context"
	"net/netip"
	"testing"
)

func TestEgressPolicyExactURLScope(t *testing.T) {
	public := netip.MustParseAddr("93.184.216.34")
	resolve := func(context.Context, string) ([]netip.Addr, error) { return []netip.Addr{public}, nil }

	pol, err := NewEgressPolicy("url-task", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	pol.Resolver = resolve
	pol.SetURLScope(
		[]string{"https://App.Example.com:443/admin"},
		[]string{"https://app.example.com/admin/blocked"},
	)

	ctx := context.Background()
	if err := pol.CheckURL(ctx, "https://app.example.com/admin"); err != nil {
		t.Fatalf("exact URL allow rejected: %v", err)
	}
	if err := pol.CheckURL(ctx, "https://app.example.com/admin/other"); err == nil {
		t.Fatal("different path was allowed by an exact URL rule")
	}
	if err := pol.CheckURL(ctx, "https://app.example.com/admin/blocked"); err == nil {
		t.Fatal("exact URL deny did not win")
	}

	// Exact URL scope never opens shell egress for the host.
	if pol.AllowsDomain("app.example.com") {
		t.Fatal("exact URL scope widened host egress")
	}

	// A URL allow cannot reach a private address without a scope CIDR.
	private := netip.MustParseAddr("10.0.0.5")
	pol.Resolver = func(context.Context, string) ([]netip.Addr, error) { return []netip.Addr{private}, nil }
	if err := pol.CheckURL(ctx, "https://app.example.com/admin"); err == nil {
		t.Fatal("URL allow reached a private address without a scope CIDR")
	}
}
