package textbook

import (
	"net"
	"net/url"
	"regexp"
	"strings"
)

const preferredPublicAssetHost = "r2-ndr.ykt.cbern.com.cn"

var legacyPublicAssetLinkPattern = regexp.MustCompile(`(?i)(https?://)r1-ndr\.ykt\.cbern\.com\.cn(:[0-9]+)?`)

// selectPDF chooses the source PDF item, falling back to the first PDF item.
func selectPDF(items []tiItem) (tiItem, bool) {
	var fallback tiItem
	foundFallback := false
	for _, item := range items {
		if !strings.EqualFold(strings.TrimSpace(item.Format), "pdf") || len(item.Storages) == 0 {
			continue
		}
		if item.IsSource || strings.EqualFold(strings.TrimSpace(item.FileFlag), "source") {
			return item, true
		}
		if !foundFallback {
			fallback = item
			foundFallback = true
		}
	}
	return fallback, foundFallback
}

// publicAssetURL strips the "-private" marker from an official asset host.
// The resulting URL is the stable public pointer stored in metadata.
func publicAssetURL(raw string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", false
	}
	u := *parsed
	u.Host = strings.Replace(u.Host, "-private", "", 1)
	normalizePublicAssetHost(&u)
	return u.String(), true
}

// normalizePublicAssetHost moves links from the unavailable r1 public CDN
// host to the working r2 mirror. Paths and query strings are preserved.
func normalizePublicAssetHost(u *url.URL) bool {
	if u == nil || !strings.EqualFold(u.Hostname(), "r1-ndr.ykt.cbern.com.cn") {
		return false
	}
	host := preferredPublicAssetHost
	if port := u.Port(); port != "" {
		host = net.JoinHostPort(host, port)
	}
	u.Host = host
	return true
}

// canonicalizeOfficialAssetURL rewrites already-stored r1 links. Other hosts
// and malformed/non-asset URLs are left untouched.
func canonicalizeOfficialAssetURL(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return raw
	}
	u := *parsed
	if !normalizePublicAssetHost(&u) {
		return raw
	}
	return u.String()
}

// canonicalizeOfficialAssetLinks rewrites r1 links embedded in human-readable
// text such as historical backfill summaries.
func canonicalizeOfficialAssetLinks(text string) string {
	return legacyPublicAssetLinkPattern.ReplaceAllString(text, "${1}"+preferredPublicAssetHost+"${2}")
}
