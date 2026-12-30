package textbook

import (
	"net/url"
	"strings"
)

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
	return u.String(), true
}
