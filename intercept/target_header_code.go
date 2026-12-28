package intercept

import (
	"regexp"
	"strings"
)

// reCodeHeaderPair matches a quoted key/value pair in code passed to a tool such
// as py_exec: "Origin": "https://evil.example" or {'Referer': 'https://...'}.
// It deliberately reads only a literal pair; a value built at runtime is left
// for the normal target scan.
var reCodeHeaderPair = regexp.MustCompile(`(?i)(?:"([a-z0-9-]+)"|'([a-z0-9-]+)')\s*:\s*(?:"((?:\\.|[^"\\])*)"|'((?:\\.|[^'\\])*)')`)

// blankCodeNonRoutingHeaderValues removes the literal values of non-routing
// headers from code before the target scan. py_exec has no command grammar the
// gate can read, so a Python dict such as {"Origin": "https://evil.example"}
// previously turned an Origin header into an approval request for a host the
// test never connects to. The same conservative rule as the curl/wget path
// applies: only headers proven non-routing are blanked, a value that could
// carry a second header (a real or escaped line break) stays scanned, and
// routing headers such as Host stay targets.
func blankCodeNonRoutingHeaderValues(code string) string {
	matches := reCodeHeaderPair.FindAllStringSubmatchIndex(code, -1)
	if len(matches) == 0 {
		return code
	}
	var filtered []byte
	for _, m := range matches {
		keyStart, keyEnd, keyDouble := m[2], m[3], true
		if keyStart < 0 {
			keyStart, keyEnd, keyDouble = m[4], m[5], false
		}
		if keyStart < 0 || !nonRoutingHeaders[strings.ToLower(code[keyStart:keyEnd])] {
			continue
		}
		valueStart, valueEnd, valueDouble := m[6], m[7], true
		if valueStart < 0 {
			valueStart, valueEnd, valueDouble = m[8], m[9], false
		}
		if valueStart < 0 || keyDouble != valueDouble {
			continue
		}
		value := code[valueStart:valueEnd]
		if strings.ContainsAny(value, "\r\n") || strings.Contains(value, `\n`) || strings.Contains(value, `\r`) {
			continue // a line break can smuggle a second header
		}
		if filtered == nil {
			filtered = []byte(code)
		}
		for i := valueStart; i < valueEnd; i++ {
			filtered[i] = ' '
		}
	}
	if filtered == nil {
		return code
	}
	return string(filtered)
}
