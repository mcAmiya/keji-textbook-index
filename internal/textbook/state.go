package textbook

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"
)

const (
	stateSchemaVersion   = 3
	changesSchemaVersion = 2
)

// TagValue preserves an upstream facet with its dimension and display name.
type TagValue struct {
	DimensionID string `json:"dimension_id"`
	Dimension   string `json:"dimension"`
	Name        string `json:"name"`
}

// Metadata is the normalised, upstream-provided description of one book.
// FileSize and MD5 describe the current PDF; no file is downloaded by sync.
type Metadata struct {
	Title            string `json:"title"`
	Stage            string `json:"stage"`
	Grade            string `json:"grade"`
	Subject          string `json:"subject"`
	Edition          string `json:"edition"`
	Volume           string `json:"volume"`
	SpecialEducation string `json:"special_education"`
	SchoolYear       string `json:"school_year"`
	Publisher        string `json:"publisher"`
	ISBN             string `json:"isbn"`
	CoverURL         string `json:"cover_url"`
	OfficialPageURL  string `json:"official_page_url"`
	OfficialPDFURL   string `json:"official_pdf_url"`
	// OfficialPDFURLs lists equivalent official public PDF pointers. Readers
	// can rotate/fallback between them when one official edge node fails.
	OfficialPDFURLs   []string   `json:"official_pdf_urls"`
	OriginalPDFName   string     `json:"original_pdf_name"`
	ResourceType      string     `json:"resource_type"`
	FileSize          int64      `json:"upstream_size"`
	MD5               string     `json:"upstream_md5,omitempty"`
	UpstreamUpdatedAt string     `json:"upstream_updated_at"`
	CreateTime        string     `json:"create_time"`
	Tags              []TagValue `json:"tags"`
}

// Version is an official file identity observed in the detail API. It is only
// a pointer and its upstream checksum; the PDF itself is fetched on demand.
type Version struct {
	SourceURL         string `json:"source_url"`
	FileSize          int64  `json:"file_size"`
	MD5               string `json:"md5,omitempty"`
	UpstreamUpdatedAt string `json:"upstream_updated_at,omitempty"`
	FirstSeenAt       string `json:"first_seen_at"`
	// Origin is empty for versions observed by regular sync. "backfill" marks
	// an older official object recovered by an authenticated header probe.
	Origin string `json:"origin,omitempty"`
}

// Book keeps current metadata and every distinct official version seen so far.
type Book struct {
	ID                string    `json:"id"`
	Active            bool      `json:"active"`
	FirstSeenAt       string    `json:"first_seen_at"`
	LastChangedAt     string    `json:"last_changed_at"`
	MetadataUpdatedAt string    `json:"metadata_updated_at"`
	WithdrawnAt       string    `json:"withdrawn_at,omitempty"`
	Metadata          Metadata  `json:"metadata"`
	Versions          []Version `json:"versions"`
}

// Taxonomy is the compact display order extracted from the official tag tree.
type Taxonomy struct {
	Stages        []string            `json:"stages"`
	StageSubjects map[string][]string `json:"stage_subjects"`
	StageEditions map[string][]string `json:"stage_editions"`
}

type CatalogState struct {
	ModuleVersion int64     `json:"module_version"`
	Partitions    int       `json:"partitions"`
	Resources     int       `json:"resources"`
	Matched       int       `json:"matched"`
	UpdatedAt     string    `json:"updated_at"`
	Taxonomy      *Taxonomy `json:"taxonomy,omitempty"`
	// AssetHosts is the official host_public rotation resolved during sync.
	// It is kept in state so unchanged metadata can be normalized and served
	// offline with the same host order as the signed public catalogue.
	AssetHosts []string `json:"asset_hosts"`
}

type State struct {
	SchemaVersion int          `json:"schema_version"`
	Catalog       CatalogState `json:"catalog"`
	Books         []Book       `json:"books"`
}

// FieldChange records one normalised metadata difference.
type FieldChange struct {
	Field string `json:"field"`
	Old   string `json:"old"`
	New   string `json:"new"`
}

// ChangeEvent describes a change in the index, never a local backup.
type ChangeEvent struct {
	Type       string        `json:"type"`
	Time       string        `json:"time"`
	BookID     string        `json:"book_id"`
	Title      string        `json:"title"`
	Summary    string        `json:"summary"`
	VersionURL string        `json:"version_url,omitempty"`
	FileSize   int64         `json:"file_size,omitempty"`
	MD5        string        `json:"md5,omitempty"`
	Changes    []FieldChange `json:"changes,omitempty"`
}

type ChangeLog struct {
	SchemaVersion int           `json:"schema_version"`
	Events        []ChangeEvent `json:"events"`
}

func loadState(path string) (State, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return State{SchemaVersion: stateSchemaVersion, Books: []Book{}}, nil
	}
	if err != nil {
		return State{}, fmt.Errorf("read state: %w", err)
	}
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		return State{}, fmt.Errorf("parse state: %w", err)
	}
	if state.SchemaVersion != stateSchemaVersion {
		return State{}, fmt.Errorf("unsupported state schema_version %d (expected %d)", state.SchemaVersion, stateSchemaVersion)
	}
	if state.Books == nil {
		state.Books = []Book{}
	}
	seen := make(map[string]bool, len(state.Books))
	for i, book := range state.Books {
		if !validContentID(book.ID) {
			return State{}, fmt.Errorf("state books[%d]: invalid id", i)
		}
		if seen[book.ID] {
			return State{}, fmt.Errorf("state books[%d]: duplicate id %q", i, book.ID)
		}
		seen[book.ID] = true
		if strings.TrimSpace(book.Metadata.Title) == "" {
			return State{}, fmt.Errorf("state books[%d]: empty title", i)
		}
		for j, version := range book.Versions {
			if err := validateVersion(version); err != nil {
				return State{}, fmt.Errorf("state books[%d].versions[%d]: %w", i, j, err)
			}
		}
	}
	return state, nil
}

func validateVersion(v Version) error {
	if err := validateHTTPURL(v.SourceURL); err != nil {
		return fmt.Errorf("invalid source_url: %w", err)
	}
	if v.FileSize <= 0 {
		return fmt.Errorf("invalid file_size")
	}
	if v.MD5 != "" && !isOfficialMD5Token(v.MD5) {
		return fmt.Errorf("invalid md5 %q", v.MD5)
	}
	if v.Origin != "" && v.Origin != "backfill" {
		return fmt.Errorf("invalid origin %q", v.Origin)
	}
	return nil
}

// isOfficialMD5Token accepts the checksum token as published by the upstream
// API. Most values are a plain 32-character MD5, but multipart/object-storage
// records also appear as "<md5>-<part>" or "-<md5>". The token is kept
// verbatim as metadata identity; it is not verified against downloaded bytes
// during metadata sync.
func isOfficialMD5Token(value string) bool {
	value = strings.ToLower(value)
	value = strings.TrimPrefix(value, "-")
	md5Part, suffix, hasSuffix := strings.Cut(value, "-")
	if len(md5Part) != 32 {
		return false
	}
	for _, c := range md5Part {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	if !hasSuffix {
		return true
	}
	if suffix == "" {
		return false
	}
	for _, c := range suffix {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func loadChangeLog(path string) (ChangeLog, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return ChangeLog{SchemaVersion: changesSchemaVersion, Events: []ChangeEvent{}}, nil
	}
	if err != nil {
		return ChangeLog{}, fmt.Errorf("read changes: %w", err)
	}
	var log ChangeLog
	if err := json.Unmarshal(data, &log); err != nil {
		return ChangeLog{}, fmt.Errorf("parse changes: %w", err)
	}
	if log.SchemaVersion != changesSchemaVersion {
		return ChangeLog{}, fmt.Errorf("unsupported changes schema_version %d", log.SchemaVersion)
	}
	if log.Events == nil {
		log.Events = []ChangeEvent{}
	}
	return log, nil
}

func normalizeState(state State) State {
	out := state
	out.Catalog.AssetHosts = normalizePublicAssetHosts(state.Catalog.AssetHosts)
	hosts := out.Catalog.AssetHosts
	out.Books = append([]Book(nil), state.Books...)
	if out.Books == nil {
		out.Books = []Book{}
	}
	sort.Slice(out.Books, func(i, j int) bool { return out.Books[i].ID < out.Books[j].ID })
	for i := range out.Books {
		out.Books[i].Metadata = canonicalizeMetadataURLs(out.Books[i].Metadata, hosts)
		out.Books[i].Versions = append([]Version(nil), out.Books[i].Versions...)
		if out.Books[i].Versions == nil {
			out.Books[i].Versions = []Version{}
		}
		for j := range out.Books[i].Versions {
			out.Books[i].Versions[j].SourceURL = canonicalizeOfficialAssetURL(out.Books[i].Versions[j].SourceURL)
		}
		if out.Books[i].Metadata.Tags == nil {
			out.Books[i].Metadata.Tags = []TagValue{}
		}
	}
	if out.Catalog.Taxonomy != nil {
		t := *out.Catalog.Taxonomy
		t.Stages = nonNilStrings(t.Stages)
		t.StageSubjects = nonNilMap(t.StageSubjects)
		t.StageEditions = nonNilMap(t.StageEditions)
		out.Catalog.Taxonomy = &t
	}
	return out
}

func canonicalizeMetadataURLs(metadata Metadata, hosts []string) Metadata {
	metadata.CoverURL = canonicalizeOfficialAssetURLOnHost(metadata.CoverURL, hosts)
	metadata.OfficialPDFURL = canonicalizeOfficialAssetURL(metadata.OfficialPDFURL)
	metadata.OfficialPDFURLs = canonicalizeOfficialPDFURLs(metadata, hosts)
	if len(metadata.OfficialPDFURLs) > 0 {
		metadata.OfficialPDFURL = metadata.OfficialPDFURLs[0]
	}
	return metadata
}

// canonicalizeOfficialPDFURLs uses the official host_public list stored in
// state. Legacy states with only official_pdf_url gain the configured public
// nodes; existing candidate lists are re-ordered to the official config order.
func canonicalizeOfficialPDFURLs(metadata Metadata, hosts []string) []string {
	raws := make([]string, 0, len(metadata.OfficialPDFURLs)+1)
	raws = append(raws, metadata.OfficialPDFURLs...)
	raws = append(raws, metadata.OfficialPDFURL)
	return publicAssetURLs(raws, hosts)
}

func normalizeChangeLog(log ChangeLog) ChangeLog {
	out := log
	out.Events = append([]ChangeEvent(nil), log.Events...)
	for i := range out.Events {
		out.Events[i].VersionURL = canonicalizeOfficialAssetURL(out.Events[i].VersionURL)
		out.Events[i].Summary = canonicalizeOfficialAssetLinks(out.Events[i].Summary)
		if len(out.Events[i].Changes) > 0 {
			out.Events[i].Changes = append([]FieldChange(nil), out.Events[i].Changes...)
			for j := range out.Events[i].Changes {
				change := &out.Events[i].Changes[j]
				if change.Field == "封面" || change.Field == "官方 PDF" {
					change.Old = canonicalizeOfficialAssetURL(change.Old)
					change.New = canonicalizeOfficialAssetURL(change.New)
				}
			}
		}
	}
	return out
}

func changeLogNeedsRewrite(log ChangeLog) bool {
	return !reflect.DeepEqual(log, normalizeChangeLog(log))
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func nonNilMap(in map[string][]string) map[string][]string {
	if in == nil {
		return map[string][]string{}
	}
	for key, values := range in {
		in[key] = nonNilStrings(values)
	}
	return in
}

func writeJSONFile(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", path, err)
	}
	data = append(data, '\n')
	return writeFileAtomic(path, data, 0o644)
}

func writeFileAtomic(path string, data []byte, perm fs.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create directory %s: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temporary file for %s: %w", path, err)
	}
	tempPath := f.Name()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(tempPath)
		}
	}()
	if _, err := f.Write(data); err != nil {
		f.Close()
		return fmt.Errorf("write temporary file for %s: %w", path, err)
	}
	if err := f.Chmod(perm); err != nil {
		f.Close()
		return fmt.Errorf("chmod temporary file for %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close temporary file for %s: %w", path, err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	keep = true
	return nil
}

func stateContentEqual(a, b State) bool {
	left := normalizeState(a)
	right := normalizeState(b)
	left.Catalog.UpdatedAt = ""
	right.Catalog.UpdatedAt = ""
	return reflect.DeepEqual(left, right)
}

// stateNeedsRewrite detects null arrays that would make the committed file
// disagree with the schema's promise of deterministic array fields.
func stateNeedsRewrite(state State) bool {
	if state.Books == nil {
		return true
	}
	if state.Catalog.AssetHosts == nil {
		return true
	}
	hosts := state.Catalog.AssetHosts
	if t := state.Catalog.Taxonomy; t != nil {
		if t.Stages == nil || t.StageSubjects == nil || t.StageEditions == nil {
			return true
		}
	}
	for _, book := range state.Books {
		if canonicalizeOfficialAssetURL(book.Metadata.CoverURL) != book.Metadata.CoverURL ||
			canonicalizeOfficialAssetURL(book.Metadata.OfficialPDFURL) != book.Metadata.OfficialPDFURL ||
			!reflect.DeepEqual(canonicalizeOfficialPDFURLs(book.Metadata, hosts), book.Metadata.OfficialPDFURLs) {
			return true
		}
		if book.Versions == nil || book.Metadata.Tags == nil {
			return true
		}
		for _, version := range book.Versions {
			if canonicalizeOfficialAssetURL(version.SourceURL) != version.SourceURL {
				return true
			}
		}
	}
	return false
}

func metadataDiff(old, next Metadata) []FieldChange {
	oldCopy, nextCopy := old, next
	oldCopy.UpstreamUpdatedAt, nextCopy.UpstreamUpdatedAt = "", ""
	oldCopy.Tags, nextCopy.Tags = normalizedTags(old.Tags), normalizedTags(next.Tags)
	// Candidate ordering/availability is a transport detail, not a
	// bibliographic metadata change. It is migrated silently by sync.
	oldCopy.OfficialPDFURLs, nextCopy.OfficialPDFURLs = nil, nil
	oldCopy.OfficialPDFURL, nextCopy.OfficialPDFURL = "", ""
	pdfChanged := !samePDFCandidateSet(old, next)
	if reflect.DeepEqual(oldCopy, nextCopy) {
		if !pdfChanged {
			return nil
		}
	}
	var changes []FieldChange
	add := func(field, a, b string) {
		if a != b {
			changes = append(changes, FieldChange{Field: field, Old: a, New: b})
		}
	}
	add("标题", old.Title, next.Title)
	add("学段", old.Stage, next.Stage)
	add("年级", old.Grade, next.Grade)
	add("学科", old.Subject, next.Subject)
	add("版本", old.Edition, next.Edition)
	add("册次", old.Volume, next.Volume)
	add("特殊教育类型", old.SpecialEducation, next.SpecialEducation)
	add("学年", old.SchoolYear, next.SchoolYear)
	add("出版社", old.Publisher, next.Publisher)
	add("ISBN", old.ISBN, next.ISBN)
	if !sameOfficialAssetLocation(old.CoverURL, next.CoverURL) {
		add("封面", old.CoverURL, next.CoverURL)
	}
	add("官方页面", old.OfficialPageURL, next.OfficialPageURL)
	if pdfChanged {
		add("官方 PDF", old.OfficialPDFURL, next.OfficialPDFURL)
	}
	add("原始文件名", old.OriginalPDFName, next.OriginalPDFName)
	add("资源类型", old.ResourceType, next.ResourceType)
	add("上游 MD5", old.MD5, next.MD5)
	if old.FileSize != next.FileSize {
		changes = append(changes, FieldChange{Field: "上游文件大小", Old: fmt.Sprintf("%d", old.FileSize), New: fmt.Sprintf("%d", next.FileSize)})
	}
	add("创建时间", old.CreateTime, next.CreateTime)
	add("标签", joinTags(old.Tags), joinTags(next.Tags))
	return changes
}

// samePDFCandidateSet ignores host order so an official CDN rotation does not
// masquerade as a change to the textbook's bibliographic metadata.
func samePDFCandidateSet(a, b Metadata) bool {
	left := a.OfficialPDFURLs
	if len(left) == 0 && a.OfficialPDFURL != "" {
		left = []string{a.OfficialPDFURL}
	}
	right := b.OfficialPDFURLs
	if len(right) == 0 && b.OfficialPDFURL != "" {
		right = []string{b.OfficialPDFURL}
	}
	if len(left) != len(right) {
		return false
	}
	seen := make(map[string]int, len(left))
	for _, value := range left {
		seen[value]++
	}
	for _, value := range right {
		seen[value]--
		if seen[value] < 0 {
			return false
		}
	}
	return true
}

func normalizedTags(tags []TagValue) []TagValue {
	out := append([]TagValue(nil), tags...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].DimensionID != out[j].DimensionID {
			return out[i].DimensionID < out[j].DimensionID
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func joinTags(tags []TagValue) string {
	parts := make([]string, 0, len(tags))
	for _, tag := range normalizedTags(tags) {
		parts = append(parts, tag.DimensionID+":"+tag.Name)
	}
	return strings.Join(parts, " | ")
}

func newChangeLog() ChangeLog {
	return ChangeLog{SchemaVersion: changesSchemaVersion, Events: []ChangeEvent{}}
}

// compactJSON keeps generated JavaScript data compact without HTML escaping.
func compactJSON(value any) ([]byte, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(buf.Bytes()), nil
}

func parseRFC3339(value string) bool {
	_, err := time.Parse(time.RFC3339, value)
	return err == nil
}
