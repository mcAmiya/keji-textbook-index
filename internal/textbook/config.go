package textbook

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
)

// Config describes the public upstream endpoints and the textbook scope. Sync
// is metadata-only; PDFs are never downloaded by the scheduled job.
type Config struct {
	CatalogVersionURL string `json:"catalog_version_url"`
	DetailURLTemplate string `json:"detail_url_template"`
	PageURLTemplate   string `json:"page_url_template"`
	TagTreeURL        string `json:"tag_tree_url"`
	// WebConfigURL is the official public runtime configuration that decides
	// which CDN hostnames are currently in rotation.
	WebConfigURL string    `json:"web_config_url,omitempty"`
	Selection    Selection `json:"selection"`
	Workers      int       `json:"workers,omitempty"`
	// PDFHosts is resolved from WebConfigURL during a sync. It is a runtime
	// value, never a handwritten preference in the repository config.
	PDFHosts []string `json:"-"`
}

// Selection requires every tag and one of the resource types. The default
// repository configuration selects the official 电子教材 tag plus PDF-backed
// assets_document entries, across all stages, grades, subjects and editions.
type Selection struct {
	TagIDs        []string `json:"tag_ids"`
	ResourceTypes []string `json:"resource_types"`
}

// LoadConfig reads and validates the JSON configuration.
func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate checks the configuration before any network or file changes.
func (c Config) Validate() error {
	if err := validateHTTPURL(c.CatalogVersionURL); err != nil {
		return fmt.Errorf("catalog_version_url: %w", err)
	}
	if !strings.Contains(c.DetailURLTemplate, "{id}") {
		return fmt.Errorf("detail_url_template must contain {id}")
	}
	if err := validateHTTPURL(strings.ReplaceAll(c.DetailURLTemplate, "{id}", "00000000-0000-0000-0000-000000000000")); err != nil {
		return fmt.Errorf("detail_url_template: %w", err)
	}
	if strings.TrimSpace(c.PageURLTemplate) == "" || !strings.Contains(c.PageURLTemplate, "{id}") {
		return fmt.Errorf("page_url_template must contain {id}")
	}
	if err := validateHTTPURL(strings.ReplaceAll(c.PageURLTemplate, "{id}", "00000000-0000-0000-0000-000000000000")); err != nil {
		return fmt.Errorf("page_url_template: %w", err)
	}
	if c.TagTreeURL != "" {
		if err := validateHTTPURL(c.TagTreeURL); err != nil {
			return fmt.Errorf("tag_tree_url: %w", err)
		}
	}
	if c.WebConfigURL != "" {
		if err := validateHTTPURL(c.WebConfigURL); err != nil {
			return fmt.Errorf("web_config_url: %w", err)
		}
	}
	if len(c.Selection.TagIDs) == 0 {
		return fmt.Errorf("selection.tag_ids must contain at least one required tag")
	}
	if len(c.Selection.ResourceTypes) == 0 {
		return fmt.Errorf("selection.resource_types must contain at least one resource type")
	}
	seenTag := make(map[string]bool, len(c.Selection.TagIDs))
	for i, id := range c.Selection.TagIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			return fmt.Errorf("selection.tag_ids[%d] is empty", i)
		}
		if seenTag[id] {
			return fmt.Errorf("selection.tag_ids[%d] %q is duplicated", i, id)
		}
		seenTag[id] = true
	}
	seenType := make(map[string]bool, len(c.Selection.ResourceTypes))
	for i, typ := range c.Selection.ResourceTypes {
		typ = strings.TrimSpace(typ)
		if typ == "" {
			return fmt.Errorf("selection.resource_types[%d] is empty", i)
		}
		if seenType[typ] {
			return fmt.Errorf("selection.resource_types[%d] %q is duplicated", i, typ)
		}
		seenType[typ] = true
	}
	if c.Workers < 0 || c.Workers > 64 {
		return fmt.Errorf("workers must be between 1 and 64 when set")
	}
	return nil
}

func (c Config) workers() int {
	if c.Workers > 0 {
		return c.Workers
	}
	return 12
}

func validateHTTPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}
	if u.Host == "" {
		return fmt.Errorf("URL has no host")
	}
	return nil
}
