package config

import (
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var asciiDNSLabel = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

// SameAssessmentOrigin compares URLs by scheme, host and port. It is used by
// the native HTTP receipt path to decide whether a redirect stayed on the
// original origin.
func SameAssessmentOrigin(a, b *url.URL) bool {
	key := assessmentOriginKey(a)
	return key != "" && key == assessmentOriginKey(b)
}

func assessmentOriginKey(u *url.URL) string {
	if u == nil || u.Opaque != "" || strings.HasSuffix(u.Host, ":") {
		return ""
	}
	var port string
	switch u.Scheme {
	case "http":
		port = "80"
	case "https":
		port = "443"
	default:
		return ""
	}
	if p := u.Port(); p != "" {
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil || n == 0 || strconv.FormatUint(n, 10) != p {
			return ""
		}
		port = p
	}
	host := u.Hostname()
	bracketed := strings.HasPrefix(u.Host, "[")
	if addr, err := netip.ParseAddr(host); err == nil {
		if addr.Zone() != "" || addr.Is6() != bracketed {
			return ""
		}
		host = addr.String()
	} else {
		if bracketed || len(host) > 253 {
			return ""
		}
		for label := range strings.SplitSeq(host, ".") {
			if !asciiDNSLabel.MatchString(label) {
				return ""
			}
		}
		host = strings.ToLower(host) // the label check ensures ASCII-only folding
	}
	return u.Scheme + "://" + net.JoinHostPort(host, port)
}
