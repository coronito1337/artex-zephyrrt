package intercept

import "testing"

// py_exec has no command grammar, so the target scan sees every literal string
// in the code. A CORS/header test writes an Origin or Referer value that is data
// sent to the in-scope destination, not a host the process connects to: it must
// not open an approval request for that value (#1196, extended to code).
func TestExtractCodeSkipsNonRoutingHeaderValues(t *testing.T) {
	api := Target{TargetDomain, "api.example.com", 443}
	code := func(c string) []Target { return targetsOf("py_exec", map[string]string{"code": c}) }

	wantTargets(t, "double-quoted origin and referer", code(`
headers = {"Origin": "https://evil.example", "Referer": "https://referer.example/page"}
http.get("https://api.example.com/v2/config/consents", headers=headers)
`), api)

	wantTargets(t, "single-quoted origin", code(`
headers = {'Origin': 'https://evil.example'}
http.get("https://api.example.com/", headers=headers)
`), api)

	wantTargets(t, "forwarded family", code(`
headers = {"X-Forwarded-For": "127.0.0.1", "X-Real-IP": "10.0.0.9", "Forwarded": "for=192.0.2.1"}
http.get("https://api.example.com/", headers=headers)
`), api)

	// Host is a routing header and stays a target. An unknown header is not
	// proven non-routing and stays scanned as well.
	wantTargets(t, "host stays a target", code(`
headers = {"Host": "internal.example.com:443"}
http.get("https://api.example.com/", headers=headers)
`), api, Target{TargetDomain, "internal.example.com", 443})

	wantTargets(t, "unknown header stays a target", code(`
headers = {"X-Custom-Target": "https://other.example/"}
http.get("https://api.example.com/", headers=headers)
`), Target{TargetDomain, "other.example", 443}, api)
}

// A value that can carry a second header is never blanked, even when the key is
// one of the non-routing ones.
func TestBlankCodeHeaderValuesKeepsLineBreaks(t *testing.T) {
	for _, code := range []string{
		`headers = {"Origin": "https://safe.example` + "\n" + `X-Injected: yes"}`,
		`headers = {"Origin": "https://safe.example\nX-Injected: yes"}`,
		`headers = {"Origin": "https://safe.example\rX-Injected: yes"}`,
	} {
		if got := blankCodeNonRoutingHeaderValues(code); got != code {
			t.Errorf("line-break value was blanked:\n got %q\nwant %q", got, code)
		}
	}
}
