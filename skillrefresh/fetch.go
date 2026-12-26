package skillrefresh

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// FetchOptions tunes the guarded source fetcher.
type FetchOptions struct {
	// AllowPrivate disables the public-IP guard. Tests and local development
	// may set it; production API handlers never do.
	AllowPrivate bool
	MaxBytes     int64
	MaxItems     int
	UserAgent    string
}

// FetchResult is one guarded, normalised source poll result.
type FetchResult struct {
	Items        []FetchedItem
	ETag         string
	LastModified string
	NotModified  bool
	ContentType  string
	FinalURL     string
}

const defaultMaxSourceBytes = 2 << 20

var privatePrefixes = mustPrefixes(
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16",
	"172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.168.0.0/16",
	"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
	"::/128", "::1/128", "fc00::/7", "fe80::/10", "ff00::/8", "2001:db8::/32",
)

func mustPrefixes(ss ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(ss))
	for _, s := range ss {
		p, err := netip.ParsePrefix(s)
		if err == nil {
			out = append(out, p)
		}
	}
	return out
}

// IsPublicIP reports whether addr is a globally routable unicast address.
func IsPublicIP(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() ||
		addr.IsInterfaceLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return false
	}
	for _, p := range privatePrefixes {
		if p.Contains(addr) {
			return false
		}
	}
	return true
}

// CheckSourceURL checks scheme, host and (for non-IP hosts) resolves DNS.
func CheckSourceURL(raw string, allowPrivate bool) ([]netip.Addr, error) {
	if err := ValidateSourceURL(raw); err != nil {
		return nil, err
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if u.User != nil {
		return nil, errors.New("source URL must not contain credentials")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return nil, errors.New("source URL has no host")
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return nil, errors.New("local hostnames are not allowed as sources")
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !allowPrivate && !IsPublicIP(ip) {
			return nil, errors.New("source host resolves to a non-public address")
		}
		return []netip.Addr{ip}, nil
	}
	// DNS resolution happens in the dialer and redirect guard; here we only
	// validate syntax. Resolve eagerly so callers get a clear error.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("resolve source host: %w", err)
	}
	if len(ips) == 0 {
		return nil, errors.New("source host resolved to no addresses")
	}
	if !allowPrivate {
		for _, ip := range ips {
			if !IsPublicIP(ip) {
				return nil, errors.New("source host resolves to a non-public address")
			}
		}
	}
	return ips, nil
}

// guardedDialContext resolves the host on every dial and only connects to
// vetted public addresses (or any address when opts.AllowPrivate is set).
func guardedDialContext(opts FetchOptions) func(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		var ips []netip.Addr
		if ip, perr := netip.ParseAddr(host); perr == nil {
			ips = []netip.Addr{ip}
		} else {
			ips, err = net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
		}
		var lastErr error
		for _, ip := range ips {
			if !opts.AllowPrivate && !IsPublicIP(ip) {
				lastErr = errors.New("refusing non-public source address")
				continue
			}
			c, derr := d.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
			if derr == nil {
				return c, nil
			}
			lastErr = derr
		}
		if lastErr == nil {
			lastErr = errors.New("no usable source address")
		}
		return nil, lastErr
	}
}

// Fetch performs one guarded conditional GET and normalises the response into
// source items. It never follows links found in content.
func Fetch(ctx context.Context, kind, rawURL, authHeader, etag, lastModified string, opts FetchOptions) (*FetchResult, error) {
	if _, err := CheckSourceURL(rawURL, opts.AllowPrivate); err != nil {
		return nil, err
	}
	maxBytes := opts.MaxBytes
	if maxBytes <= 0 || maxBytes > defaultMaxSourceBytes {
		maxBytes = defaultMaxSourceBytes
	}
	if opts.UserAgent == "" {
		opts.UserAgent = "artex-skill-refresh/1.0"
	}
	return fetchWithClient(ctx, kind, rawURL, authHeader, etag, lastModified, opts, maxBytes)
}

func fetchWithClient(ctx context.Context, kind, rawURL, authHeader, etag, lastModified string, opts FetchOptions, maxBytes int64) (*FetchResult, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("only http(s) source URLs are allowed")
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, "GET", rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", opts.UserAgent)
	req.Header.Set("Accept", acceptForKind(kind))
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	if lastModified != "" {
		req.Header.Set("If-Modified-Since", lastModified)
	}
	if authHeader != "" {
		if !strings.Contains(authHeader, " ") {
			authHeader = "Bearer " + authHeader
		}
		req.Header.Set("Authorization", authHeader)
	}
	client := &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			Proxy:               nil, // never honour ambient proxies for guarded feeds
			DialContext:         guardedDialContext(opts),
			TLSHandshakeTimeout: 10 * time.Second,
			ForceAttemptHTTP2:   true,
			MaxIdleConns:        4,
			IdleConnTimeout:     30 * time.Second,
		},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) > 5 {
				return errors.New("too many redirects")
			}
			if _, err := CheckSourceURL(r.URL.String(), opts.AllowPrivate); err != nil {
				return fmt.Errorf("redirect refused: %w", err)
			}
			if authHeader != "" && r.URL.Host != u.Host {
				// Never forward operator credentials to a different redirect host.
				r.Header.Del("Authorization")
			}
			return nil
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 304 {
		return &FetchResult{NotModified: true, ETag: etag, LastModified: lastModified, FinalURL: rawURL}, nil
	}
	if resp.StatusCode == 429 {
		ra := strings.TrimSpace(resp.Header.Get("Retry-After"))
		if ra != "" {
			return nil, fmt.Errorf("source rate-limited (429): retry after %s", ra)
		}
		return nil, errors.New("source rate-limited (429)")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("source returned HTTP %d", resp.StatusCode)
	}
	ct := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
	if ct != "" && !allowedContentType(ct) {
		return nil, fmt.Errorf("unsupported content type %q", ct)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("source response exceeds %d byte cap", maxBytes)
	}
	finalURL := rawURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	items, err := Normalize(kind, finalURL, ct, body)
	if err != nil {
		return nil, err
	}
	maxItems := opts.MaxItems
	if maxItems <= 0 {
		maxItems = 10
	}
	if len(items) > maxItems {
		items = items[:maxItems]
	}
	return &FetchResult{
		Items: items, ETag: resp.Header.Get("ETag"), LastModified: resp.Header.Get("Last-Modified"),
		ContentType: ct, FinalURL: finalURL,
	}, nil
}

func acceptForKind(kind string) string {
	switch kind {
	case "json_api":
		return "application/json, application/vnd.github+json, text/plain;q=0.5"
	case "rss", "atom":
		return "application/rss+xml, application/atom+xml, application/xml, text/xml, text/html;q=0.5"
	default:
		return "text/html, application/xhtml+xml, application/xml, text/xml, text/plain;q=0.8, application/json;q=0.5"
	}
}

func allowedContentType(ct string) bool {
	switch {
	case ct == "text/html", ct == "application/xhtml+xml", ct == "application/xml", ct == "text/xml",
		ct == "application/rss+xml", ct == "application/atom+xml", ct == "application/json", ct == "text/plain",
		strings.HasSuffix(ct, "+xml"), strings.HasSuffix(ct, "+json"):
		return true
	}
	return false
}

// Normalize parses a fetched body into bounded, sanitised items.
func Normalize(kind, sourceURL, contentType string, body []byte) ([]FetchedItem, error) {
	switch kind {
	case "rss", "atom":
		return normalizeFeed(sourceURL, body)
	case "json_api":
		return normalizeJSON(sourceURL, body)
	case "html_page":
		return normalizeHTML(sourceURL, body)
	case "attack", "owasp":
		trim := strings.TrimSpace(string(body))
		if strings.HasPrefix(trim, "{") || strings.HasPrefix(trim, "[") {
			if items, err := normalizeJSON(sourceURL, body); err == nil && len(items) > 0 {
				return items, nil
			}
		}
		return normalizeHTML(sourceURL, body)
	default:
		return nil, fmt.Errorf("unsupported source kind %q", kind)
	}
}

var (
	scriptRE  = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script>`)
	styleRE   = regexp.MustCompile(`(?is)<style\b[^>]*>.*?</style>`)
	noscript  = regexp.MustCompile(`(?is)<noscript\b[^>]*>.*?</noscript>`)
	commentRE = regexp.MustCompile(`(?s)<!--.*?-->`)
	tagRE     = regexp.MustCompile(`(?s)<[^>]+>`)
	titleRE   = regexp.MustCompile(`(?is)<title\b[^>]*>(.*?)</title>`)
	wsRE      = regexp.MustCompile(`\s+`)
	academyRE = regexp.MustCompile(`(?is)<a\b[^>]*\bhref="(/web-security/[^"#?]+)"[^>]*>(.*?)</a>`)
)

// StripHTML converts untrusted HTML to bounded plain text (scripts, styles,
// comments and hidden markup removed).
func StripHTML(s string) string {
	s = commentRE.ReplaceAllString(s, " ")
	s = scriptRE.ReplaceAllString(s, " ")
	s = styleRE.ReplaceAllString(s, " ")
	s = noscript.ReplaceAllString(s, " ")
	s = tagRE.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return wsRE.ReplaceAllString(StripControl(s), " ")
}

func clip(s string, max int) string {
	s = strings.TrimSpace(s)
	if len([]rune(s)) <= max {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:max]))
}

func validHTTPURL(raw string) bool {
	if ValidateSourceURL(raw) != nil {
		return false
	}
	return true
}

func resolveItemURL(base, link string) string {
	link = strings.TrimSpace(link)
	if link == "" {
		return ""
	}
	bu, err := url.Parse(base)
	if err != nil {
		return ""
	}
	lu, err := url.Parse(link)
	if err != nil {
		return ""
	}
	abs := bu.ResolveReference(lu)
	abs.Fragment = ""
	if !validHTTPURL(abs.String()) {
		return ""
	}
	return abs.String()
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func itemHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// ---------- RSS / Atom ----------

type rssDoc struct {
	Channel struct {
		Title string `xml:"title"`
		Items []struct {
			Title       string `xml:"title"`
			Link        string `xml:"link"`
			Description string `xml:"description"`
			Content     string `xml:"encoded"`
			PubDate     string `xml:"pubDate"`
			Date        string `xml:"date"`
			GUID        string `xml:"guid"`
		} `xml:"item"`
	} `xml:"channel"`
}

type atomDoc struct {
	Title string `xml:"title"`
	Entry []struct {
		Title string `xml:"title"`
		ID    string `xml:"id"`
		Links []struct {
			Href string `xml:"href,attr"`
			Rel  string `xml:"rel,attr"`
		} `xml:"link"`
		Published string `xml:"published"`
		Updated   string `xml:"updated"`
		Summary   string `xml:"summary"`
		Content   string `xml:"content"`
	} `xml:"entry"`
}

func parseFlexibleTime(s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	layouts := []string{
		time.RFC3339Nano, time.RFC3339, time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC822,
		"Mon, 2 Jan 2006 15:04:05 MST", "Mon, 2 Jan 2006 15:04:05 -0700",
		"2006-01-02T15:04:05Z0700", "2006-01-02 15:04:05", "2006-01-02",
	}
	for _, l := range layouts {
		if t, err := time.Parse(l, s); err == nil {
			u := t.UTC()
			return &u
		}
	}
	return nil
}

func normalizeFeed(sourceURL string, body []byte) ([]FetchedItem, error) {
	text := string(body)
	low := strings.ToLower(text)
	var items []FetchedItem
	if strings.Contains(low, "<rss") || strings.Contains(low, "<channel") {
		var doc rssDoc
		if err := xml.Unmarshal(body, &doc); err != nil {
			return nil, fmt.Errorf("parse RSS: %w", err)
		}
		pub := clip(CollapseWS(doc.Channel.Title), 120)
		if pub == "" {
			pub = hostOf(sourceURL)
		}
		for _, it := range doc.Channel.Items {
			link := resolveItemURL(sourceURL, it.Link)
			if link == "" {
				link = sourceURL
			}
			title := clip(CollapseWS(StripHTML(it.Title)), 240)
			if title == "" {
				title = "Untitled item"
			}
			plain := StripHTML(it.Description + " " + it.Content)
			if plain == "" {
				plain = title
			}
			summary := clip(plain, 1200)
			full := clip(plain, 64<<10)
			ext := it.GUID
			if ext == "" {
				ext = itemHash(link + title)
			}
			items = append(items, FetchedItem{
				ExternalID: clip(ext, 200), CanonicalURL: link, Title: title, Publisher: pub,
				Summary: summary, Body: []byte(full), PublishedAt: parseFlexibleTime(firstNonEmpty(it.PubDate, it.Date)),
				License: "feed",
			})
		}
		return items, nil
	}
	if strings.Contains(low, "<feed") {
		var doc atomDoc
		if err := xml.Unmarshal(body, &doc); err != nil {
			return nil, fmt.Errorf("parse Atom: %w", err)
		}
		pub := clip(CollapseWS(doc.Title), 120)
		if pub == "" {
			pub = hostOf(sourceURL)
		}
		for _, en := range doc.Entry {
			link := ""
			for _, l := range en.Links {
				if l.Rel == "" || l.Rel == "alternate" {
					link = resolveItemURL(sourceURL, l.Href)
					if link != "" {
						break
					}
				}
			}
			if link == "" {
				link = resolveItemURL(sourceURL, en.ID)
			}
			if link == "" {
				link = sourceURL
			}
			title := clip(CollapseWS(StripHTML(en.Title)), 240)
			if title == "" {
				title = "Untitled item"
			}
			plain := StripHTML(en.Summary + " " + en.Content)
			if plain == "" {
				plain = title
			}
			ext := en.ID
			if ext == "" {
				ext = itemHash(link + title)
			}
			items = append(items, FetchedItem{
				ExternalID: clip(ext, 200), CanonicalURL: link, Title: title, Publisher: pub,
				Summary: clip(plain, 1200), Body: []byte(clip(plain, 64<<10)),
				PublishedAt: parseFlexibleTime(firstNonEmpty(en.Published, en.Updated)), License: "feed",
			})
		}
		return items, nil
	}
	return nil, errors.New("response is not an RSS or Atom feed")
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// ---------- HTML page ----------

// normalizeAcademyPage turns PortSwigger's Web Security Academy landing page
// into one bounded item per topic link instead of one giant page snapshot.
// Other HTML sources keep the generic single-page behaviour.
func normalizeAcademyPage(sourceURL, raw string) []FetchedItem {
	skip := map[string]bool{
		"certification": true, "dashboard": true, "learning-paths": true, "all-topics": true,
		"all-labs": true, "mystery-lab-challenge": true, "hall-of-fame": true,
	}
	seen := map[string]bool{}
	items := make([]FetchedItem, 0, 32)
	for _, m := range academyRE.FindAllStringSubmatch(raw, -1) {
		href := strings.TrimSpace(m[1])
		rest := strings.TrimPrefix(href, "/web-security/")
		topic := strings.SplitN(rest, "/", 2)[0]
		if topic == "" || skip[topic] {
			continue
		}
		title := clip(CollapseWS(StripHTML(m[2])), 240)
		if title == "" {
			continue
		}
		link := resolveItemURL(sourceURL, href)
		if link == "" || seen[link] {
			continue
		}
		seen[link] = true
		summary := "PortSwigger Web Security Academy topic: " + title
		items = append(items, FetchedItem{
			ExternalID: "academy:" + itemHash(link)[:16], CanonicalURL: link, Title: title,
			Publisher: "PortSwigger Web Security Academy", Summary: summary, Body: []byte(summary),
			License: "page",
		})
		if len(items) >= 50 {
			break
		}
	}
	return items
}

func normalizeHTML(sourceURL string, body []byte) ([]FetchedItem, error) {
	raw := string(body)
	if hostOf(sourceURL) == "portswigger.net" {
		if items := normalizeAcademyPage(sourceURL, raw); len(items) > 0 {
			return items, nil
		}
	}
	title := ""
	if m := titleRE.FindStringSubmatch(raw); len(m) > 1 {
		title = clip(CollapseWS(StripHTML(m[1])), 240)
	}
	text := StripHTML(raw)
	text = strings.TrimSpace(commentRE.ReplaceAllString(text, " "))
	if text == "" && title == "" {
		return nil, errors.New("no readable text in HTML page")
	}
	if title == "" {
		title = clip(text, 200)
	}
	full := clip(text, 64<<10)
	return []FetchedItem{{
		ExternalID: "page:" + itemHash(title + full)[:16], CanonicalURL: sourceURL, Title: title,
		Publisher: hostOf(sourceURL), Summary: clip(full, 1200), Body: []byte(full),
		PublishedAt: nil, License: "page",
	}}, nil
}

// ---------- JSON API (generic + known adapter shapes) ----------

func normalizeJSON(sourceURL string, body []byte) ([]FetchedItem, error) {
	var root any
	if err := json.Unmarshal(body, &root); err != nil {
		return nil, fmt.Errorf("parse JSON source: %w", err)
	}
	rawItems := extractJSONItems(root)
	out := make([]FetchedItem, 0, len(rawItems))
	for _, ri := range rawItems {
		m, ok := ri.(map[string]any)
		if !ok {
			continue
		}
		it, ok := mapJSONItem(sourceURL, m)
		if !ok {
			continue
		}
		out = append(out, it)
	}
	if len(out) == 0 {
		return nil, errors.New("JSON source contained no recognisable items")
	}
	return out, nil
}

func extractJSONItems(root any) []any {
	switch v := root.(type) {
	case []any:
		return v
	case map[string]any:
		// NVD: {"vulnerabilities":[{"cve":{...}}]}
		if vulns, ok := v["vulnerabilities"].([]any); ok {
			var out []any
			for _, x := range vulns {
				if m, ok := x.(map[string]any); ok {
					if cve, ok := m["cve"].(map[string]any); ok {
						out = append(out, cve)
						continue
					}
				}
				out = append(out, x)
			}
			return out
		}
		for _, key := range []string{"items", "entries", "articles", "advisories", "results", "data", "updates", "feed", "records"} {
			if arr, ok := v[key].([]any); ok {
				return arr
			}
		}
		if gh, ok := v["security_advisories"].([]any); ok {
			return gh
		}
		// Single object item.
		return []any{v}
	}
	return nil
}

func strField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			switch x := v.(type) {
			case string:
				if strings.TrimSpace(x) != "" {
					return x
				}
			case float64:
				return fmt.Sprintf("%.0f", x)
			}
		}
	}
	return ""
}

func mapJSONItem(sourceURL string, m map[string]any) (FetchedItem, bool) {
	// Nested vulnerability object (GHSA / OSV-like).
	if inner, ok := m["vulnerability"].(map[string]any); ok {
		for k, v := range inner {
			if _, exists := m[k]; !exists {
				m[k] = v
			}
		}
	}
	// NVD descriptions array.
	body := strField(m, "details", "shortDescription", "description", "summary", "content", "body", "text", "vulnerabilityName", "title", "name")
	if body == "" {
		if descs, ok := m["descriptions"].([]any); ok {
			for _, d := range descs {
				if dm, ok := d.(map[string]any); ok && (strField(dm, "lang") == "en" || body == "") {
					body = strField(dm, "value")
				}
			}
		}
	}
	for _, k := range []string{"summary", "details", "description"} {
		if s := strField(m, k); s != "" && s != body && len(s) < 4000 {
			body = strings.TrimSpace(body + " " + s)
		}
	}
	if descs, ok := m["descriptions"].([]any); ok {
		_ = descs
	}
	if aff, ok := m["affected"].([]any); ok {
		var parts []string
		for _, a := range aff {
			if am, ok := a.(map[string]any); ok {
				if p := strField(am, "package"); p != "" {
					parts = append(parts, p)
				} else if name, ok := am["package"].(map[string]any); ok {
					parts = append(parts, strField(name, "name", "ecosystem"))
				}
			}
		}
		if len(parts) > 0 {
			body = strings.TrimSpace(body + " Affected: " + strings.Join(parts, ", "))
		}
	}
	// CISA KEV-specific fields.
	if ra := strField(m, "requiredAction"); ra != "" {
		body = strings.TrimSpace(body + " Required action: " + ra)
	}
	if kr := strField(m, "knownRansomwareCampaignUse"); kr != "" {
		body = strings.TrimSpace(body + " Known ransomware use: " + kr)
	}
	if body == "" {
		return FetchedItem{}, false
	}
	id := strField(m, "id", "cveID", "cve_id", "ghsa_id", "guid", "external_id", "identifier", "cve")
	title := strField(m, "title", "vulnerabilityName", "summary", "name", "headline")
	if title == "" {
		title = id
	}
	if title == "" {
		title = clip(StripHTML(body), 120)
	}
	title = clip(CollapseWS(StripHTML(title)), 240)
	if title == "" {
		return FetchedItem{}, false
	}
	link := strField(m, "html_url", "url", "link", "advisory_url", "canonical_url", "source_url", "href")
	link = resolveItemURL(sourceURL, link)
	if link == "" {
		// Stable fragment citation on the configured feed URL.
		if id != "" {
			link = sourceURL + "#" + url.PathEscape(clip(id, 120))
		} else {
			link = sourceURL
		}
	}
	pub := strField(m, "publisher", "vendorProject", "vendor", "source", "author", "sourceIdentifier")
	if pub == "" {
		pub = hostOf(link)
	}
	plain := StripHTML(body)
	if plain == "" {
		plain = title
	}
	published := parseFlexibleTime(strField(m, "published_at", "published", "dateAdded", "date_published", "date", "updated_at", "updated", "created_at", "publishedAt"))
	ext := id
	if ext == "" {
		ext = itemHash(link + title)
	}
	return FetchedItem{
		ExternalID: clip(ext, 200), CanonicalURL: link, Title: title, Publisher: clip(CollapseWS(StripHTML(pub)), 120),
		Summary: clip(plain, 1200), Body: []byte(clip(plain, 64<<10)), PublishedAt: published,
		License: clip(strField(m, "license"), 120),
	}, true
}

var _ = utf8.RuneLen
