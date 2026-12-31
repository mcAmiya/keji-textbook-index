package textbook

import (
	"net"
	"net/url"
	"regexp"
	"strings"
)

const preferredPublicAssetHost = "r2-ndr.ykt.cbern.com.cn"

var legacyPublicAssetLinkPattern = regexp.MustCompile(`(?i)(https?://)r1-ndr\.ykt\.cbern\.com\.cn(:[0-9]+)?`)

var officialPublicAssetHosts = [...]string{
	"r1-ndr.ykt.cbern.com.cn",
	"r2-ndr.ykt.cbern.com.cn",
	"r3-ndr.ykt.cbern.com.cn",
}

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

// publicAssetURLs keeps every usable official PDF pointer. The official API
// may list one or several storage URLs; for its r1/r2/r3 object-storage hosts
// the same object is also published under the other two equivalent public
// hostnames. Expanding those candidates here avoids baking a single edge node
// into every reader. Other hosts are kept verbatim without inventing mirrors.
func publicAssetURLs(raws []string) []string {
	out := make([]string, 0)
	seen := make(map[string]bool)
	for _, raw := range raws {
		primary, ok := publicAssetURL(raw)
		if !ok {
			continue
		}
		for _, candidate := range publicAssetMirrors(primary) {
			if seen[candidate] {
				continue
			}
			seen[candidate] = true
			out = append(out, candidate)
		}
	}
	return out
}

// publicAssetMirrors returns the primary URL followed by the other equivalent
// public nodes. The original path, query, port and scheme are preserved.
func publicAssetMirrors(primary string) []string {
	parsed, err := url.Parse(strings.TrimSpace(primary))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return []string{primary}
	}
	current := officialPublicAssetHostIndex(parsed.Hostname())
	if current < 0 {
		return []string{primary}
	}
	order := []int{current}
	for i := 1; i < len(officialPublicAssetHosts); i++ {
		order = append(order, (current+i)%len(officialPublicAssetHosts))
	}
	result := make([]string, 0, len(order))
	for _, index := range order {
		u := *parsed
		host := officialPublicAssetHosts[index]
		if port := parsed.Port(); port != "" {
			host = net.JoinHostPort(host, port)
		}
		u.Host = host
		result = append(result, u.String())
	}
	return result
}

func officialPublicAssetHostIndex(hostname string) int {
	for index, host := range officialPublicAssetHosts {
		if strings.EqualFold(hostname, host) {
			return index
		}
	}
	return -1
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
