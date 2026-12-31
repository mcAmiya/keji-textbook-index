package textbook

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"
)

var contentIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func validContentID(id string) bool { return contentIDPattern.MatchString(id) }

// SyncOptions controls one metadata-only catalogue sync.
type SyncOptions struct {
	ConfigPath  string
	StatePath   string
	ChangesPath string
	SiteDir     string
	ReportPath  string
}

func (o *SyncOptions) applyDefaults() {
	if o.ConfigPath == "" {
		o.ConfigPath = "config.json"
	}
	if o.StatePath == "" {
		o.StatePath = "state/catalog.json"
	}
	if o.ChangesPath == "" {
		o.ChangesPath = "state/changes.json"
	}
	if o.ReportPath == "" {
		o.ReportPath = ".sync/report.json"
	}
}

// Run fetches the official catalogue and details, updates the metadata index,
// and (when SiteDir is set) regenerates the public data. It never downloads a
// textbook PDF. The CLI keeps SiteDir empty so GitHub Actions can separate the
// cheap metadata refresh from the site build.
func Run(ctx context.Context, opts SyncOptions) (report *Report, err error) {
	opts.applyDefaults()
	started := time.Now().UTC().Truncate(time.Second)
	now := started.Format(time.RFC3339)
	report = newReport(started)
	defer func() {
		if err != nil {
			report.Success = false
			report.Error = err.Error()
		}
		report.finish(time.Now().UTC())
		if opts.ReportPath != "" {
			if writeErr := writeJSONFile(opts.ReportPath, report); writeErr != nil && err == nil {
				err = writeErr
			}
		}
	}()

	cfg, err := LoadConfig(opts.ConfigPath)
	if err != nil {
		return report, err
	}
	loadedPrevious, err := loadState(opts.StatePath)
	if err != nil {
		return report, err
	}
	loadedChanges, err := loadChangeLog(opts.ChangesPath)
	if err != nil {
		return report, err
	}
	previous := normalizeState(loadedPrevious)
	changes := normalizeChangeLog(loadedChanges)

	client := NewClient()
	hosts := effectivePublicAssetHosts(previous.Catalog.AssetHosts)
	if cfg.WebConfigURL != "" {
		fetchedHosts, hostErr := fetchPublicAssetHosts(ctx, client, cfg.WebConfigURL)
		if hostErr != nil {
			report.Warnings = append(report.Warnings, "官方节点配置获取失败，沿用上次的公开节点顺序: "+hostErr.Error())
		} else {
			hosts = fetchedHosts
		}
	}
	cfg.PDFHosts = hosts

	catalog, err := fetchCatalog(ctx, client, cfg)
	if err != nil {
		return report, err
	}
	if len(catalog.Matched) == 0 {
		return report, fmt.Errorf("selection matched no books; refusing to mark the indexed catalogue withdrawn")
	}
	report.Catalog = ReportCatalog{
		ModuleVersion: catalog.ModuleVersion,
		Partitions:    catalog.Partitions,
		Resources:     catalog.Resources,
		Matched:       len(catalog.Matched),
	}

	taxonomy := previous.Catalog.Taxonomy
	if cfg.TagTreeURL != "" {
		fetched, taxErr := fetchTaxonomy(ctx, client, cfg.TagTreeURL)
		if taxErr != nil {
			report.Warnings = append(report.Warnings, "官方标签树获取失败，沿用上次分类顺序: "+taxErr.Error())
		} else {
			taxonomy = fetched
		}
	}

	results := fetchDetails(ctx, client, cfg, catalog.Matched, cfg.workers())
	books := make(map[string]Book, len(previous.Books))
	for _, book := range previous.Books {
		books[book.ID] = book
	}
	matched := make(map[string]bool, len(catalog.Matched))
	for _, entry := range catalog.Matched {
		matched[entry.ID] = true
	}

	successful := 0
	newEvents := make([]ChangeEvent, 0)
	for _, result := range results {
		id := result.entry.ID
		if result.err != nil {
			report.Failures = append(report.Failures, Failure{ID: id, Title: result.entry.displayTitle(), Stage: "detail", Message: result.err.Error()})
			continue
		}
		pdf, ok := selectPDF(result.detail.TIItems)
		if !ok {
			report.Failures = append(report.Failures, Failure{ID: id, Title: result.entry.displayTitle(), Stage: "detail", Message: "详情中没有可用的 PDF 项"})
			continue
		}
		meta := normalizeMetadata(result.entry, result.detail, pdf, cfg)
		if meta.OfficialPDFURL == "" {
			report.Failures = append(report.Failures, Failure{ID: id, Title: meta.Title, Stage: "detail", Message: "PDF 项没有可用的官方地址"})
			continue
		}
		version := Version{
			SourceURL:         meta.OfficialPDFURL,
			FileSize:          meta.FileSize,
			MD5:               meta.MD5,
			UpstreamUpdatedAt: meta.UpstreamUpdatedAt,
			FirstSeenAt:       now,
		}
		successful++
		old, exists := books[id]
		if !exists {
			books[id] = Book{
				ID: id, Active: true, FirstSeenAt: now, LastChangedAt: now, MetadataUpdatedAt: now,
				Metadata: meta, Versions: []Version{version},
			}
			report.Counts.NewBooks++
			report.Books = append(report.Books, BookChange{ID: id, Title: meta.Title, Action: "book_added", VersionURL: version.SourceURL, FileSize: version.FileSize, MD5: version.MD5})
			newEvents = append(newEvents, ChangeEvent{Type: "book_added", Time: now, BookID: id, Title: meta.Title, Summary: "首次收录", VersionURL: version.SourceURL, FileSize: version.FileSize, MD5: version.MD5})
			continue
		}

		book := old
		book.Versions = append([]Version(nil), old.Versions...)
		changedBook := false
		restored := false
		if !book.Active {
			book.Active = true
			book.WithdrawnAt = ""
			book.LastChangedAt = now
			restored = true
			changedBook = true
			report.Counts.Restored++
			report.Books = append(report.Books, BookChange{ID: id, Title: meta.Title, Action: "restored"})
			newEvents = append(newEvents, ChangeEvent{Type: "restored", Time: now, BookID: id, Title: meta.Title, Summary: "重新出现在官方目录"})
		}
		diff := metadataDiff(book.Metadata, meta)
		if len(diff) > 0 {
			book.Metadata = meta
			book.MetadataUpdatedAt = now
			book.LastChangedAt = now
			changedBook = true
			report.Counts.MetadataChanged++
			report.Books = append(report.Books, BookChange{ID: id, Title: meta.Title, Action: "metadata_changed"})
			newEvents = append(newEvents, ChangeEvent{Type: "metadata_changed", Time: now, BookID: id, Title: meta.Title, Summary: "官方元数据发生变化", Changes: diff})
		} else if !samePDFCandidates(book.Metadata, meta) {
			// Update transport candidates without posing as a change to the
			// official bibliographic metadata or touching metadata timestamps.
			book.Metadata = meta
			changedBook = true
		}
		if !hasVersion(book.Versions, version) {
			book.Versions = append(book.Versions, version)
			book.LastChangedAt = now
			changedBook = true
			report.Counts.UpdatedVersions++
			report.Books = append(report.Books, BookChange{ID: id, Title: meta.Title, Action: "version_added", VersionURL: version.SourceURL, FileSize: version.FileSize, MD5: version.MD5})
			newEvents = append(newEvents, ChangeEvent{Type: "version_added", Time: now, BookID: id, Title: meta.Title, Summary: "发现新的官方文件版本", VersionURL: version.SourceURL, FileSize: version.FileSize, MD5: version.MD5})
		}
		if changedBook {
			books[id] = book
		} else if !restored {
			report.Counts.Unchanged++
		}
	}
	if successful == 0 {
		return report, fmt.Errorf("all %d detail requests failed; keeping previous state", len(catalog.Matched))
	}

	ids := make([]string, 0, len(books))
	for id := range books {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		book := books[id]
		if !book.Active || matched[id] {
			continue
		}
		book.Active = false
		book.WithdrawnAt = now
		book.LastChangedAt = now
		books[id] = book
		report.Counts.Withdrawn++
		report.Books = append(report.Books, BookChange{ID: id, Title: book.Metadata.Title, Action: "withdrawn"})
		newEvents = append(newEvents, ChangeEvent{Type: "withdrawn", Time: now, BookID: id, Title: book.Metadata.Title, Summary: "从官方目录中消失"})
	}

	next := State{SchemaVersion: stateSchemaVersion, Books: make([]Book, 0, len(ids))}
	for _, id := range ids {
		next.Books = append(next.Books, books[id])
	}
	next.Catalog = CatalogState{
		ModuleVersion: catalog.ModuleVersion,
		Partitions:    catalog.Partitions,
		Resources:     catalog.Resources,
		Matched:       len(catalog.Matched),
		UpdatedAt:     now,
		Taxonomy:      taxonomy,
		AssetHosts:    hosts,
	}
	next = normalizeState(next)
	stateChanged := stateNeedsRewrite(loadedPrevious) || !stateContentEqual(previous, next)
	changesNeedRewrite := changeLogNeedsRewrite(loadedChanges)
	if len(newEvents) > 0 {
		changes.Events = append(changes.Events, newEvents...)
	}
	if stateChanged {
		if err := writeJSONFile(opts.StatePath, next); err != nil {
			return report, err
		}
	}
	if len(newEvents) > 0 || changesNeedRewrite {
		if err := writeJSONFile(opts.ChangesPath, changes); err != nil {
			return report, err
		}
	}
	if opts.SiteDir != "" {
		if err := generateSite(next, changes, opts.SiteDir); err != nil {
			return report, err
		}
	}
	report.Changed = stateChanged || len(newEvents) > 0 || changesNeedRewrite
	report.Success = len(report.Failures) == 0
	return report, nil
}

func samePDFCandidates(a, b Metadata) bool {
	return a.OfficialPDFURL == b.OfficialPDFURL && reflect.DeepEqual(a.OfficialPDFURLs, b.OfficialPDFURLs)
}

func hasVersion(versions []Version, candidate Version) bool {
	for _, version := range versions {
		if sameVersion(version, candidate) {
			return true
		}
	}
	return false
}

func sameVersion(a, b Version) bool {
	// A CDN mirror switch is not a new file version. File identity is the
	// upstream object metadata; URLs are only transport locations.
	return a.FileSize == b.FileSize && strings.EqualFold(a.MD5, b.MD5) && a.UpstreamUpdatedAt == b.UpstreamUpdatedAt
}
