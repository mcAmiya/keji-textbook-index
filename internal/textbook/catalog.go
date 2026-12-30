package textbook

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

type versionPayload struct {
	Module        string `json:"module"`
	ModuleVersion int64  `json:"module_version"`
	URLs          string `json:"urls"`
}

// catalogTag is present in both the compact catalogue and the detail payload.
// The dimension ID, not the display order or label array, identifies a facet.
type catalogTag struct {
	TagID          string `json:"tag_id"`
	TagName        string `json:"tag_name"`
	TagDimensionID string `json:"tag_dimension_id"`
}

type provider struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type detailCustomProperties struct {
	Thumbnails []string `json:"thumbnails"`
	Format     string   `json:"format"`
	Size       int64    `json:"size"`
}

type catalogEntry struct {
	ID               string            `json:"id"`
	Title            string            `json:"title"`
	GlobalTitle      map[string]string `json:"global_title"`
	TagList          []catalogTag      `json:"tag_list"`
	UpdateTime       string            `json:"update_time"`
	CreateTime       string            `json:"create_time"`
	ResourceTypeCode string            `json:"resource_type_code"`
}

func (e catalogEntry) displayTitle() string {
	if title := strings.TrimSpace(e.GlobalTitle["zh-CN"]); title != "" {
		return title
	}
	if title := strings.TrimSpace(e.Title); title != "" {
		return title
	}
	return e.ID
}

func (e catalogEntry) matches(selection Selection) bool {
	typeAllowed := false
	for _, typ := range selection.ResourceTypes {
		if strings.TrimSpace(typ) == e.ResourceTypeCode {
			typeAllowed = true
			break
		}
	}
	if !typeAllowed {
		return false
	}
	for _, wanted := range selection.TagIDs {
		found := false
		for _, tag := range e.TagList {
			if tag.TagID == wanted {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

type catalogSnapshot struct {
	ModuleVersion int64
	Partitions    int
	Resources     int
	Matched       []catalogEntry
	Scope         []string
}

// fetchCatalog downloads the catalogue version and all listed partitions. The
// result is deduplicated by content ID and sorted for deterministic output.
func fetchCatalog(ctx context.Context, client *Client, cfg Config) (catalogSnapshot, error) {
	var snapshot catalogSnapshot

	versionCtx, cancelVersion := context.WithTimeout(ctx, 2*time.Minute)
	var version versionPayload
	err := client.getJSON(versionCtx, cfg.CatalogVersionURL, &version)
	cancelVersion()
	if err != nil {
		return snapshot, fmt.Errorf("fetch catalog version: %w", err)
	}
	if version.Module != "tch_material" {
		return snapshot, fmt.Errorf("unexpected catalog module %q", version.Module)
	}
	if version.ModuleVersion <= 0 {
		return snapshot, fmt.Errorf("catalog version is missing or invalid: %d", version.ModuleVersion)
	}

	var urls []string
	seenURL := make(map[string]bool)
	for _, raw := range strings.Split(version.URLs, ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" || seenURL[raw] {
			continue
		}
		if err := validateHTTPURL(raw); err != nil {
			return snapshot, fmt.Errorf("catalog partition URL %q: %w", raw, err)
		}
		seenURL[raw] = true
		urls = append(urls, raw)
	}
	if len(urls) == 0 {
		return snapshot, fmt.Errorf("catalog version has no partition URLs")
	}

	unique := make(map[string]catalogEntry)
	for _, rawURL := range urls {
		partCtx, cancelPart := context.WithTimeout(ctx, 2*time.Minute)
		var entries []catalogEntry
		err := client.getJSON(partCtx, rawURL, &entries)
		cancelPart()
		if err != nil {
			return snapshot, fmt.Errorf("fetch catalog partition: %w", err)
		}
		for _, entry := range entries {
			if strings.TrimSpace(entry.ID) == "" {
				return snapshot, fmt.Errorf("catalog contains an entry without an id")
			}
			if !validContentID(entry.ID) {
				return snapshot, fmt.Errorf("catalog contains an entry with unsafe id %q", entry.ID)
			}
			if _, exists := unique[entry.ID]; exists {
				continue
			}
			entry.Title = strings.TrimSpace(entry.Title)
			unique[entry.ID] = entry
		}
	}
	if len(unique) == 0 {
		return snapshot, fmt.Errorf("catalog returned no resources")
	}

	snapshot.ModuleVersion = version.ModuleVersion
	snapshot.Partitions = len(urls)
	snapshot.Resources = len(unique)
	for _, entry := range unique {
		if entry.matches(cfg.Selection) {
			snapshot.Matched = append(snapshot.Matched, entry)
		}
	}
	sort.Slice(snapshot.Matched, func(i, j int) bool {
		return snapshot.Matched[i].ID < snapshot.Matched[j].ID
	})
	snapshot.Scope = append([]string(nil), cfg.Selection.ResourceTypes...)
	for _, tag := range cfg.Selection.TagIDs {
		snapshot.Scope = append(snapshot.Scope, "tag:"+tag)
	}
	return snapshot, nil
}

type detailPayload struct {
	ID               string                 `json:"id"`
	Title            string                 `json:"title"`
	GlobalTitle      map[string]string      `json:"global_title"`
	TagList          []catalogTag           `json:"tag_list"`
	UpdateTime       string                 `json:"update_time"`
	CreateTime       string                 `json:"create_time"`
	ResourceTypeCode string                 `json:"resource_type_code"`
	ProviderList     []provider             `json:"provider_list"`
	CustomProperties detailCustomProperties `json:"custom_properties"`
	TIItems          []tiItem               `json:"ti_items"`
}

func (d detailPayload) displayTitle(fallback string) string {
	if title := strings.TrimSpace(d.GlobalTitle["zh-CN"]); title != "" {
		return title
	}
	if title := strings.TrimSpace(d.Title); title != "" {
		return title
	}
	return fallback
}

type tiItem struct {
	ID       string   `json:"ti_id"`
	Format   string   `json:"ti_format"`
	FileFlag string   `json:"ti_file_flag"`
	IsSource bool     `json:"ti_is_source_file"`
	Size     int64    `json:"ti_size"`
	MD5      string   `json:"ti_md5"`
	Storages []string `json:"ti_storages"`
}

func fetchDetail(ctx context.Context, client *Client, cfg Config, id string) (detailPayload, error) {
	detailCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	rawURL := strings.ReplaceAll(cfg.DetailURLTemplate, "{id}", id)
	var detail detailPayload
	if err := client.getJSON(detailCtx, rawURL, &detail); err != nil {
		return detail, err
	}
	if detail.ID != "" && detail.ID != id {
		return detail, fmt.Errorf("detail response id %q does not match requested id %q", detail.ID, id)
	}
	return detail, nil
}

type detailResult struct {
	entry  catalogEntry
	detail detailPayload
	err    error
}

// fetchDetails resolves the per-book payloads with bounded concurrency. One
// failed detail never cancels the other books; callers surface each failure in
// the report while preserving previously tracked state for that ID.
func fetchDetails(ctx context.Context, client *Client, cfg Config, entries []catalogEntry, workers int) []detailResult {
	if workers <= 0 {
		workers = 12
	}
	results := make([]detailResult, len(entries))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				entry := entries[i]
				detail, err := fetchDetail(ctx, client, cfg, entry.ID)
				results[i] = detailResult{entry: entry, detail: detail, err: err}
			}
		}()
	}
	for i := range entries {
		select {
		case jobs <- i:
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			for j := range results {
				if results[j].entry.ID == "" {
					results[j] = detailResult{entry: entries[j], err: ctx.Err()}
				}
			}
			return results
		}
	}
	close(jobs)
	wg.Wait()
	return results
}
