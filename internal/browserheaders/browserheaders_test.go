package browserheaders

import (
	"net/http"
	"testing"
)

func TestApplyFillsBrowserHeaders(t *testing.T) {
	h := http.Header{}
	Apply(h)
	for name, want := range map[string]string{
		"User-Agent":      UserAgent,
		"Accept":          "*/*",
		"Accept-Language": "en-US,en;q=0.9",
		"Sec-Fetch-Dest":  "empty",
		"Sec-Fetch-Mode":  "cors",
		"Sec-Fetch-Site":  "none",
	} {
		if got := h.Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestApplyPreservesExplicitHeaders(t *testing.T) {
	h := http.Header{}
	h.Set("User-Agent", "RequiredFixture/2.0")
	h.Set("Accept", "application/json")
	Apply(h)
	if got := h.Get("User-Agent"); got != "RequiredFixture/2.0" {
		t.Errorf("explicit User-Agent = %q", got)
	}
	if got := h.Get("Accept"); got != "application/json" {
		t.Errorf("explicit Accept = %q", got)
	}
}
