package textbook

import (
	"net"
	"net/url"
	"regexp"
	"strings"
)

// These are only a bootstrap/fallback used when the official runtime config
// has not been fetched yet. Normal syncs replace them with host_public from
// the official web_config.json.
var defaultPublicAssetHosts = [...]string{
	"https://r1-ndr.ykt.cbern.com.cn",
	"https://r2-ndr.ykt.cbern.com.cn",
	"https://r3-ndr.ykt.cbern.com.cn",
}

var officialPublicHostPattern = regexp.MustCompile(`^r[0-9]+-ndr\.ykt\.cbern\.com\.cn$`)
var officialMirrorHostPattern = regexp.MustCompile(`^r[0-9]+-ndr(?:-private)?\.ykt\.cbern\.com\.cn$`)

func defaultPublicHostList() []string {
	return append([]string(nil), defaultPublicAssetHosts[:]...)
}

// normalizePublicAssetHosts accepts the comma-separated origins published in
// the official web_config.json (or an already split list). Only official
// public ndr origins are accepted; private/overseas/arbitrary hosts are
// deliberately excluded because the public catalogue never carries credentials.
func normalizePublicAssetHosts(raws []string) []string {
	out := make([]string, 0, len(raws))
	seen := make(map[string]bool)
	for _, raw := range raws {
		for _, piece := range strings.Split(raw, ",") {
			piece = strings.TrimSpace(piece)
			if piece == "" {
				continue
			}
			u, err := url.Parse(piece)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
				continue
			}
			hostname := strings.ToLower(u.Hostname())
			if !strings.HasSuffix(hostname, ".ykt.cbern.com.cn") || strings.Contains(hostname, "-private.") || !strings.Contains(hostname, "-ndr.") {
				continue
			}
			origin := strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
			if seen[origin] {
				continue
			}
			seen[origin] = true
			out = append(out, origin)
		}
	}
	return out
}

func effectivePublicAssetHosts(hosts []string) []string {
	if normalized := normalizePublicAssetHosts(hosts); len(normalized) > 0 {
		return normalized
	}
	return defaultPublicHostList()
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
// It deliberately preserves the remaining public hostname: the official
// runtime configuration decides which public node is currently preferred.
func publicAssetURL(raw string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", false
	}
	u := *parsed
	u.Host = strings.Replace(u.Host, "-private", "", 1)
	return u.String(), true
}

// publicAssetURLs returns official public PDF pointers in the order published
// by the official web_config.json host_public list. Other hosts are kept
// verbatim without inventing mirrors. The list is deduplicated.
func publicAssetURLs(raws []string, hosts []string) []string {
	effective := effectivePublicAssetHosts(hosts)
	out := make([]string, 0)
	seen := make(map[string]bool)
	for _, raw := range raws {
		primary, ok := publicAssetURL(raw)
		if !ok {
			continue
		}
		for _, candidate := range publicAssetMirrors(primary, effective) {
			if seen[candidate] {
				continue
			}
			seen[candidate] = true
			out = append(out, candidate)
		}
	}
	return out
}

// publicAssetMirrors expands an official rN-ndr public pointer across the
// configured public nodes, preserving its object path and query string.
func publicAssetMirrors(primary string, hosts []string) []string {
	parsed, err := url.Parse(strings.TrimSpace(primary))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return []string{primary}
	}
	if !officialPublicHostPattern.MatchString(strings.ToLower(parsed.Hostname())) {
		return []string{primary}
	}
	effective := effectivePublicAssetHosts(hosts)
	result := make([]string, 0, len(effective))
	for _, base := range effective {
		configured, parseErr := url.Parse(base)
		if parseErr != nil || configured.Hostname() == "" {
			continue
		}
		u := *parsed
		u.Scheme = configured.Scheme
		hostname := configured.Hostname()
		if port := parsed.Port(); port != "" && configured.Port() == "" {
			hostname = net.JoinHostPort(hostname, port)
		}
		u.Host = hostname
		result = append(result, u.String())
	}
	if len(result) == 0 {
		return []string{primary}
	}
	return result
}

// canonicalizeOfficialAssetURL removes a private marker if present and leaves
// public r1/r2/r3 links untouched; the host-order policy belongs to sync and
// the official config, not to state migration or change-log rewriting.
func canonicalizeOfficialAssetURL(raw string) string {
	public, ok := publicAssetURL(raw)
	if !ok {
		return raw
	}
	return public
}

// canonicalizeOfficialAssetURLOnHost keeps official objects stable on the
// first host published by web_config.json. This avoids cover/metadata churn
// when the official page hands different r1/r2/r3 mirror hosts to each user.
func canonicalizeOfficialAssetURLOnHost(raw string, hosts []string) string {
	public, ok := publicAssetURL(raw)
	if !ok {
		return raw
	}
	mirrors := publicAssetMirrors(public, hosts)
	if len(mirrors) > 0 {
		return mirrors[0]
	}
	return public
}

// sameOfficialAssetLocation reports whether two URLs address the same object
// on an official CDN host. Mirror/private markers are transport detail.
func sameOfficialAssetLocation(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == b {
		return true
	}
	left, leftErr := url.Parse(a)
	right, rightErr := url.Parse(b)
	if leftErr != nil || rightErr != nil {
		return false
	}
	if !strings.EqualFold(left.Scheme, right.Scheme) || left.Port() != right.Port() {
		return false
	}
	if !officialMirrorHostPattern.MatchString(strings.ToLower(left.Hostname())) ||
		!officialMirrorHostPattern.MatchString(strings.ToLower(right.Hostname())) {
		return false
	}
	return left.EscapedPath() == right.EscapedPath() && left.RawQuery == right.RawQuery
}

func canonicalizeOfficialAssetLinks(text string) string {
	return text
}
