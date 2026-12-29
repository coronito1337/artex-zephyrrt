// Package browserheaders gives ZephyrRT's target-facing HTTP requests a
// modern desktop-browser header set instead of a library or tool signature.
// It only fills headers that the caller has not set, so an operator-supplied
// header always wins.
package browserheaders

import "net/http"

// UserAgent is a current desktop Chrome User-Agent. Keep the major version in
// step with the sec-ch-ua values below.
const UserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36"

// Apply fills the common browser request headers that are absent. It never
// overwrites an explicit value, including an empty value intentionally set by
// the caller (the HTTP tool sets its user headers after this call).
func Apply(h http.Header) {
	set := func(name, value string) {
		if h.Get(name) == "" {
			h.Set(name, value)
		}
	}
	set("User-Agent", UserAgent)
	set("Accept", "*/*")
	set("Accept-Language", "en-US,en;q=0.9")
	set("Sec-Fetch-Dest", "empty")
	set("Sec-Fetch-Mode", "cors")
	set("Sec-Fetch-Site", "none")
	set("sec-ch-ua", `"Chromium";v="143", "Google Chrome";v="143", "Not_A Brand";v="24"`)
	set("sec-ch-ua-mobile", "?0")
	set("sec-ch-ua-platform", `"Windows"`)
}
