package textbook

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
)

const (
	electronicTagID = "ac92c18a-58c8-41da-86a5-f44afe3a90f7"
	bookAID         = "11111111-1111-4111-8111-111111111111"
	bookBID         = "22222222-2222-4222-8222-222222222222"
	md5A1           = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	md5B1           = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	md5B2           = "cccccccccccccccccccccccccccccccc"
)

func TestRepositoryConfigSelectsElectronicTextbooksOnly(t *testing.T) {
	cfg, err := LoadConfig(filepath.Join("..", "..", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Selection.TagIDs) != 1 || cfg.Selection.TagIDs[0] != electronicTagID {
		t.Fatalf("selection tags = %v, want only the official 电子教材 tag", cfg.Selection.TagIDs)
	}
	if len(cfg.Selection.ResourceTypes) != 1 || cfg.Selection.ResourceTypes[0] != "assets_document" {
		t.Fatalf("resource types = %v, want only assets_document", cfg.Selection.ResourceTypes)
	}
	if cfg.TagTreeURL == "" || cfg.DetailURLTemplate == "" {
		t.Fatal("public metadata endpoints must be configured")
	}
	if cfg.workers() != 12 {
		t.Fatalf("default workers = %d, want 12", cfg.workers())
	}
}

func TestConfigValidation(t *testing.T) {
	valid := Config{
		CatalogVersionURL: "https://example.test/version.json",
		DetailURLTemplate: "https://example.test/detail/{id}.json",
		PageURLTemplate:   "https://example.test/book/{id}",
		TagTreeURL:        "https://example.test/tags.json",
		Selection:         Selection{TagIDs: []string{"tag"}, ResourceTypes: []string{"assets_document"}},
		Workers:           4,
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	tests := []struct {
		name   string
		mutate func(*Config)
	}{
		{"missing required tag", func(c *Config) { c.Selection.TagIDs = nil }},
		{"missing resource type", func(c *Config) { c.Selection.ResourceTypes = nil }},
		{"duplicate tag", func(c *Config) { c.Selection.TagIDs = []string{"x", " x "} }},
		{"duplicate type", func(c *Config) { c.Selection.ResourceTypes = []string{"x", "x"} }},
		{"invalid version URL", func(c *Config) { c.CatalogVersionURL = "file:///tmp/version.json" }},
		{"detail placeholder missing", func(c *Config) { c.DetailURLTemplate = "https://example.test/detail.json" }},
		{"page placeholder missing", func(c *Config) { c.PageURLTemplate = "https://example.test/book" }},
		{"invalid tag tree URL", func(c *Config) { c.TagTreeURL = "ftp://example.test/tags.json" }},
		{"workers too high", func(c *Config) { c.Workers = 65 }},
		{"workers negative", func(c *Config) { c.Workers = -1 }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := valid
			cfg.Selection.TagIDs = append([]string(nil), valid.Selection.TagIDs...)
			cfg.Selection.ResourceTypes = append([]string(nil), valid.Selection.ResourceTypes...)
			tc.mutate(&cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatal("invalid config was accepted")
			}
		})
	}
}

func TestParseTaxonomyKeepsOfficialOrderAndStageScope(t *testing.T) {
	raw := []byte(`{
	  "hierarchies": [
	    {"tag_name":"小学","tag_dimension_id":"zxxxd","children":[
	      {"tag_name":"语文","tag_dimension_id":"zxxxk"},
	      {"tag_name":"数学","tag_dimension_id":"zxxxk"},
	      {"tag_name":"语文","tag_dimension_id":"zxxxk"},
	      {"tag_name":"人教版","tag_dimension_id":"zxxbb"},
	      {"tag_name":"统编版","tag_dimension_id":"zxxbb"},
	      {"tag_name":"人教版","tag_dimension_id":"zxxbb"}
	    ]},
	    {"tag_name":"初中","tag_dimension_id":"zxxxd","children":[
	      {"tag_name":"数学","tag_dimension_id":"zxxxk"},
	      {"tag_name":"语文","tag_dimension_id":"zxxxk"},
	      {"tag_name":"统编版","tag_dimension_id":"zxxbb","children":[
	        {"tag_name":"七年级","tag_dimension_id":"zxxnj"}
	      ]}
	    ]}
	  ]
	}`)
	got, err := parseTaxonomy(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Stages, []string{"小学", "初中"}) {
		t.Fatalf("stages = %v", got.Stages)
	}
	if !reflect.DeepEqual(got.StageSubjects["小学"], []string{"语文", "数学"}) {
		t.Fatalf("primary subjects = %v", got.StageSubjects["小学"])
	}
	if !reflect.DeepEqual(got.StageSubjects["初中"], []string{"数学", "语文"}) {
		t.Fatalf("middle subjects = %v", got.StageSubjects["初中"])
	}
	if !reflect.DeepEqual(got.StageEditions["小学"], []string{"人教版", "统编版"}) {
		t.Fatalf("primary editions = %v", got.StageEditions["小学"])
	}
	if !reflect.DeepEqual(got.StageEditions["初中"], []string{"统编版"}) {
		t.Fatalf("middle editions = %v", got.StageEditions["初中"])
	}
	if _, err := parseTaxonomy([]byte(`{"hierarchies":[{"tag_name":"语文","tag_dimension_id":"zxxxk"}]}`)); err == nil {
		t.Fatal("a tag tree without any stage should be rejected")
	}
}

func TestPublicAssetURLPreservesOfficialPublicNode(t *testing.T) {
	tests := []struct {
		raw  string
		want string
		ok   bool
	}{
		{"https://r1-ndr-private.ykt.cbern.com.cn/edu_product/a.pdf?x=1", "https://r1-ndr.ykt.cbern.com.cn/edu_product/a.pdf?x=1", true},
		{"https://r1-ndr.ykt.cbern.com.cn/edu_product/a.pdf", "https://r1-ndr.ykt.cbern.com.cn/edu_product/a.pdf", true},
		{"https://r1-ndr.ykt.cbern.com.cn:8443/edu_product/a.pdf", "https://r1-ndr.ykt.cbern.com.cn:8443/edu_product/a.pdf", true},
		{"https://r2-ndr.ykt.cbern.com.cn/edu_product/a.pdf", "https://r2-ndr.ykt.cbern.com.cn/edu_product/a.pdf", true},
		{"https://r3-ndr.ykt.cbern.com.cn/edu_product/a.pdf", "https://r3-ndr.ykt.cbern.com.cn/edu_product/a.pdf", true},
		{" http://example.test/private/a.pdf ", "http://example.test/private/a.pdf", true},
		{"ftp://example.test/a.pdf", "", false},
		{"/relative/a.pdf", "", false},
		{"", "", false},
	}
	for _, tc := range tests {
		got, ok := publicAssetURL(tc.raw)
		if ok != tc.ok || got != tc.want {
			t.Errorf("publicAssetURL(%q) = %q, %v; want %q, %v", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}

func TestPublicAssetURLsUsesOfficialHostOrder(t *testing.T) {
	const (
		r1 = "https://r1-ndr.ykt.cbern.com.cn"
		r2 = "https://r2-ndr.ykt.cbern.com.cn"
		r3 = "https://r3-ndr.ykt.cbern.com.cn"
	)
	got := publicAssetURLs([]string{
		"https://r1-ndr-private.ykt.cbern.com.cn/edu_product/a.pdf?x=1",
		r2 + "/edu_product/a.pdf?x=1",
	}, nil)
	want := []string{r1 + "/edu_product/a.pdf?x=1", r2 + "/edu_product/a.pdf?x=1", r3 + "/edu_product/a.pdf?x=1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("official candidates = %v, want %v", got, want)
	}
	if got := publicAssetURLs([]string{"https://r3-ndr.ykt.cbern.com.cn/edu_product/a.pdf"}, nil); len(got) != 3 {
		t.Fatalf("r3 should also expose three official candidates: %v", got)
	}
	if got := publicAssetURLs([]string{"https://example.test/edu_product/a.pdf"}, nil); !reflect.DeepEqual(got, []string{"https://example.test/edu_product/a.pdf"}) {
		t.Fatalf("non-official hosts must not gain invented mirrors: %v", got)
	}
	// The order comes from the signed official config stored with the state,
	// not from a hardcoded node preference.
	got = publicAssetURLs([]string{"https://r1-ndr.ykt.cbern.com.cn/edu_product/a.pdf"}, []string{r3, r1, r2})
	want = []string{r3 + "/edu_product/a.pdf", r1 + "/edu_product/a.pdf", r2 + "/edu_product/a.pdf"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("configured candidates = %v, want %v", got, want)
	}
}

func TestNormalizeMetadataUsesTagDimensionsAndOfficialFields(t *testing.T) {
	cfg := Config{PageURLTemplate: "https://basic.smartedu.cn/tchMaterial/detail?contentId={id}"}
	entry := catalogEntry{ID: bookAID, Title: "目录标题", ResourceTypeCode: "assets_document", TagList: []catalogTag{{TagID: electronicTagID}}}
	detail := detailPayload{
		ID:               bookAID,
		Title:            "详情标题",
		GlobalTitle:      map[string]string{"zh-CN": "普通高中教科书·语文必修 上册"},
		UpdateTime:       "2026-08-18T12:25:30.183+0800",
		CreateTime:       "2022-09-29T19:29:25.101+0800",
		ResourceTypeCode: "assets_document",
		ProviderList:     []provider{{Name: " 人民教育出版社 "}, {Name: "人民教育出版社"}, {Name: "三科办"}},
		CustomProperties: detailCustomProperties{Thumbnails: []string{"javascript:bad", "https://cdn.example/cover.jpg"}},
		TagList: []catalogTag{
			{TagName: "语文", TagDimensionID: "zxxxk"},
			{TagName: "高中", TagDimensionID: "zxxxd"},
			{TagName: "高中年级", TagDimensionID: "zxxnj"},
			{TagName: "统编版", TagDimensionID: "zxxbb"},
			{TagName: "必修 上册", TagDimensionID: "zxxcc"},
			{TagName: "语文", TagDimensionID: "zxxxk"},
			{TagName: "自定义", TagDimensionID: "x_custom"},
		},
	}
	pdf := tiItem{
		Format: "pdf", IsSource: true, Size: 17675820, MD5: strings.ToUpper(md5A1),
		Storages: []string{"https://r1-ndr-private.ykt.cbern.com.cn/edu_product/esp/assets/" + bookAID + ".pkg/9787107336676_%E4%B9%A6.pdf"},
	}
	meta := normalizeMetadata(entry, detail, pdf, cfg)
	if meta.Title != "普通高中教科书·语文必修 上册" || meta.Stage != "高中" || meta.Grade != "高中年级" || meta.Subject != "语文" || meta.Edition != "统编版" || meta.Volume != "必修 上册" {
		t.Fatalf("unexpected facets/title: %+v", meta)
	}
	if meta.SpecialEducation != unlabelled || meta.SchoolYear != unlabelled {
		t.Fatalf("missing facets must be explicitly unlabelled: %+v", meta)
	}
	if meta.Publisher != "人民教育出版社 / 三科办" {
		t.Fatalf("publisher = %q", meta.Publisher)
	}
	if meta.ISBN != "9787107336676" || meta.OriginalPDFName != "9787107336676_书.pdf" {
		t.Fatalf("derived name fields = %q / %q", meta.ISBN, meta.OriginalPDFName)
	}
	wantURL := "https://r1-ndr.ykt.cbern.com.cn/edu_product/esp/assets/" + bookAID + ".pkg/9787107336676_%E4%B9%A6.pdf"
	if meta.OfficialPDFURL != wantURL {
		t.Fatalf("official PDF URL = %q, want %q", meta.OfficialPDFURL, wantURL)
	}
	wantCandidates := []string{wantURL, strings.Replace(wantURL, "r1-ndr", "r2-ndr", 1), strings.Replace(wantURL, "r1-ndr", "r3-ndr", 1)}
	if !reflect.DeepEqual(meta.OfficialPDFURLs, wantCandidates) {
		t.Fatalf("official PDF candidates = %v, want %v", meta.OfficialPDFURLs, wantCandidates)
	}
	if meta.OfficialPageURL != "https://basic.smartedu.cn/tchMaterial/detail?contentId="+bookAID {
		t.Fatalf("official page URL = %q", meta.OfficialPageURL)
	}
	if meta.CoverURL != "https://cdn.example/cover.jpg" || meta.MD5 != md5A1 || meta.FileSize != 17675820 {
		t.Fatalf("cover/md5/size not normalized: %+v", meta)
	}
	if meta.UpstreamUpdatedAt != detail.UpdateTime || meta.CreateTime != detail.CreateTime {
		t.Fatalf("official timestamps changed: %+v", meta)
	}
	if len(meta.Tags) != 6 {
		t.Fatalf("deduplicated named tags = %d, want 6: %+v", len(meta.Tags), meta.Tags)
	}
	for i, tag := range meta.Tags {
		if tag.Name == "自定义" && tag.Dimension != "x_custom" {
			t.Fatalf("unknown dimension label = %q", tag.Dimension)
		}
		if i > 0 && (meta.Tags[i-1].DimensionID > tag.DimensionID || (meta.Tags[i-1].DimensionID == tag.DimensionID && meta.Tags[i-1].Name > tag.Name)) {
			t.Fatalf("tags are not deterministic: %+v", meta.Tags)
		}
	}
}

func TestNormalizeMetadataKeepsOfficialPublicCoverAndPDF(t *testing.T) {
	cfg := Config{PageURLTemplate: "https://basic.smartedu.cn/tchMaterial/detail?contentId={id}"}
	entry := catalogEntry{ID: bookAID, Title: "封面测试", ResourceTypeCode: "assets_document"}
	detail := detailPayload{ID: bookAID, Title: "封面测试"}
	detail.CustomProperties.Thumbnails = []string{
		"https://r1-ndr.ykt.cbern.com.cn/edu_product/esp/assets/" + bookAID + ".pkg/cover.jpg",
	}
	pdf := tiItem{Format: "pdf", IsSource: true, Size: 10, MD5: md5A1, Storages: []string{"https://r1-ndr.ykt.cbern.com.cn/edu_product/a.pdf"}}
	meta := normalizeMetadata(entry, detail, pdf, cfg)
	if meta.CoverURL != "https://r1-ndr.ykt.cbern.com.cn/edu_product/esp/assets/"+bookAID+".pkg/cover.jpg" {
		t.Fatalf("cover URL = %q, want official r1 public URL", meta.CoverURL)
	}
	if !strings.HasPrefix(meta.OfficialPDFURL, "https://r1-ndr.ykt.cbern.com.cn/") {
		t.Fatalf("PDF URL = %q, want official r1 public URL", meta.OfficialPDFURL)
	}
}

func TestLegacyStateGainsOfficialHostsWithoutChangingR1Links(t *testing.T) {
	const r1 = "https://r1-ndr.ykt.cbern.com.cn"
	const r2 = "https://r2-ndr.ykt.cbern.com.cn"
	const r3 = "https://r3-ndr.ykt.cbern.com.cn"
	rawState := State{
		SchemaVersion: stateSchemaVersion,
		Catalog:       CatalogState{UpdatedAt: "2026-12-31T00:00:00Z"},
		Books: []Book{{
			ID: bookAID, Active: true,
			Metadata: Metadata{
				Title: "旧状态", CoverURL: r1 + "/cover.jpg", OfficialPDFURL: r1 + "/assets/a.pkg/current.pdf",
			},
			Versions: []Version{
				{SourceURL: r1 + "/assets_document/a.pkg/old.pdf", FileSize: 10, MD5: md5A1},
				{SourceURL: r1 + "/assets/a.pkg/current.pdf", FileSize: 20, MD5: md5B1},
			},
		}},
	}
	rawChanges := ChangeLog{SchemaVersion: changesSchemaVersion, Events: []ChangeEvent{{
		Type: "version_added", BookID: bookAID, VersionURL: r1 + "/assets/a.pkg/current.pdf",
		Summary: "补录历史官方快照：" + r1 + "/assets_document/a.pkg/old.pdf",
		Changes: []FieldChange{{Field: "官方 PDF", Old: r1 + "/old.pdf", New: r1 + "/new.pdf"}},
	}}}
	if !stateNeedsRewrite(rawState) {
		t.Fatal("legacy state without official host rotation should require a storage rewrite")
	}
	if changeLogNeedsRewrite(rawChanges) {
		t.Fatal("an r1 public link must not be rewritten just because it is r1")
	}
	state := normalizeState(rawState)
	changes := normalizeChangeLog(rawChanges)
	if stateNeedsRewrite(state) || changeLogNeedsRewrite(changes) {
		t.Fatal("normalized state/change log should not require another rewrite")
	}
	if !reflect.DeepEqual(state.Catalog.AssetHosts, []string{}) {
		t.Fatalf("legacy state should gain an empty configured-host list until sync fetches it: %v", state.Catalog.AssetHosts)
	}
	book := state.Books[0]
	if book.Metadata.CoverURL != r1+"/cover.jpg" || book.Metadata.OfficialPDFURL != r1+"/assets/a.pkg/current.pdf" {
		t.Fatalf("r1 public metadata links changed during migration: %+v", book.Metadata)
	}
	wantCandidates := []string{r1 + "/assets/a.pkg/current.pdf", r2 + "/assets/a.pkg/current.pdf", r3 + "/assets/a.pkg/current.pdf"}
	if !reflect.DeepEqual(book.Metadata.OfficialPDFURLs, wantCandidates) {
		t.Fatalf("official PDF candidates were not migrated in fallback order: %v", book.Metadata.OfficialPDFURLs)
	}
	for i, version := range book.Versions {
		if !strings.HasPrefix(version.SourceURL, r1+"/") {
			t.Fatalf("version[%d] was rewritten unexpectedly: %q", i, version.SourceURL)
		}
	}
	if len(state.Books[0].Versions) != 2 || book.Versions[0].MD5 != md5A1 || book.Versions[1].MD5 != md5B1 {
		t.Fatal("URL normalization changed version identity/order")
	}
	event := changes.Events[0]
	if !strings.HasPrefix(event.VersionURL, r1+"/") || !strings.HasPrefix(event.Changes[0].Old, r1+"/") || !strings.HasPrefix(event.Changes[0].New, r1+"/") {
		t.Fatalf("change log r1 URLs were rewritten: %+v", event)
	}
	if !strings.Contains(event.Summary, r1+"/assets_document/a.pkg/old.pdf") {
		t.Fatalf("change summary URL was rewritten: %q", event.Summary)
	}
	// The original in-memory values must not be mutated as a side effect.
	if rawState.Books[0].Metadata.OfficialPDFURL != r1+"/assets/a.pkg/current.pdf" || rawChanges.Events[0].VersionURL != r1+"/assets/a.pkg/current.pdf" {
		t.Fatal("normalization mutated its input")
	}

	dir := t.TempDir()
	if err := generateSite(rawState, rawChanges, dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"data/catalog.json", "data/catalog.js", "data/changes.json", "data/changes.js", "llms.txt"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		if !strings.Contains(text, r1) {
			t.Errorf("generated %s lost the official r1 link", name)
		}
		if strings.Contains(text, "r1-ndr-private") {
			t.Errorf("generated %s contains a private host", name)
		}
	}
	rawCatalog, _ := os.ReadFile(filepath.Join(dir, "data", "catalog.json"))
	var site PublicSite
	if err := json.Unmarshal(rawCatalog, &site); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(site.AssetHosts, []string{r1, r2, r3}) {
		t.Fatalf("public asset_hosts = %v", site.AssetHosts)
	}
	if site.Stats.ActiveBooks != 1 || site.Stats.VersionSnapshots != 2 || len(site.Books[0].Versions) != 2 {
		t.Fatalf("normalization changed catalogue statistics/identity: %+v", site.Stats)
	}
}

func TestSelectPDFPrefersSourceFile(t *testing.T) {
	source := tiItem{ID: "source", Format: "pdf", FileFlag: "source", IsSource: true, Size: 2, MD5: md5A1, Storages: []string{"https://example.test/source.pdf"}}
	other := tiItem{ID: "other", Format: "pdf", Size: 1, MD5: md5B1, Storages: []string{"https://example.test/other.pdf"}}
	if got, ok := selectPDF([]tiItem{other, {Format: "jpg", Storages: []string{"https://example.test/x.jpg"}}, source}); !ok || got.ID != "source" {
		t.Fatalf("source PDF not preferred: %+v %v", got, ok)
	}
	if got, ok := selectPDF([]tiItem{other}); !ok || got.ID != "other" {
		t.Fatalf("PDF fallback failed: %+v %v", got, ok)
	}
	if _, ok := selectPDF([]tiItem{{Format: "mp4", Storages: []string{"https://example.test/x.mp4"}}}); ok {
		t.Fatal("a non-PDF item must not be selected")
	}
}

func TestMetadataDiffIgnoresUpstreamTimestampAndTagOrder(t *testing.T) {
	base := Metadata{
		Title: "书名", Publisher: "出版社", FileSize: 10, MD5: md5A1,
		UpstreamUpdatedAt: "old", Tags: []TagValue{{DimensionID: "b", Name: "二"}, {DimensionID: "a", Name: "一"}},
	}
	same := base
	same.UpstreamUpdatedAt = "new"
	same.Tags = []TagValue{{DimensionID: "a", Name: "一"}, {DimensionID: "b", Name: "二"}}
	if diff := metadataDiff(base, same); len(diff) != 0 {
		t.Fatalf("timestamp/tag order alone should not be metadata changes: %+v", diff)
	}
	withCandidates := base
	withCandidates.OfficialPDFURLs = []string{"https://r2-ndr.ykt.cbern.com.cn/a.pdf", "https://r3-ndr.ykt.cbern.com.cn/a.pdf"}
	if diff := metadataDiff(base, withCandidates); len(diff) != 0 {
		t.Fatalf("mirror candidates alone must not emit a metadata change event: %+v", diff)
	}
	changed := same
	changed.Title = "新书名"
	changed.FileSize = 20
	changed.MD5 = md5B1
	diff := metadataDiff(base, changed)
	fields := make(map[string]bool)
	for _, item := range diff {
		fields[item.Field] = true
	}
	for _, field := range []string{"标题", "上游文件大小", "上游 MD5"} {
		if !fields[field] {
			t.Errorf("expected %q in diff: %+v", field, diff)
		}
	}
}

func TestGenerateSitePublishesMetadataOnlyContract(t *testing.T) {
	state := State{
		SchemaVersion: stateSchemaVersion,
		Catalog: CatalogState{
			ModuleVersion: 99, Partitions: 2, Resources: 5, Matched: 1, UpdatedAt: "2026-12-30T10:00:00Z",
			Taxonomy: &Taxonomy{Stages: []string{"高中"}, StageSubjects: map[string][]string{"高中": {"语文"}}, StageEditions: map[string][]string{"高中": {"统编版"}}},
		},
		Books: []Book{
			{ID: bookAID, Active: true, Metadata: Metadata{Title: "书 A", Stage: "高中", FileSize: 100}, Versions: []Version{{SourceURL: "https://example.test/a-v1.pdf", FileSize: 100, MD5: md5A1}, {SourceURL: "https://example.test/a-v2.pdf", FileSize: 120, MD5: md5B1}}},
			{ID: bookBID, Active: false, Metadata: Metadata{Title: "书 B", Stage: "高中", FileSize: 200}, Versions: []Version{{SourceURL: "https://example.test/b.pdf", FileSize: 200, MD5: md5B2}}},
		},
	}
	changes := ChangeLog{SchemaVersion: changesSchemaVersion, Events: []ChangeEvent{{Type: "withdrawn", Time: "2026-12-30T09:00:00Z", BookID: bookBID, Title: "书 B", Summary: "从官方目录中消失"}}}
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, stale := range []string{"backup.js", "backup.json"} {
		if err := os.WriteFile(filepath.Join(dataDir, stale), []byte("stale"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := generateSite(state, changes, dir); err != nil {
		t.Fatal(err)
	}
	var entries []string
	if err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			rel, _ := filepath.Rel(dir, path)
			entries = append(entries, filepath.ToSlash(rel))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sort.Strings(entries)
	wantEntries := []string{"data/catalog.js", "data/catalog.json", "data/changes.js", "data/changes.json", "llms.txt"}
	if !reflect.DeepEqual(entries, wantEntries) {
		t.Fatalf("generated files = %v, want metadata files only %v", entries, wantEntries)
	}

	rawCatalog, err := os.ReadFile(filepath.Join(dataDir, "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	var site PublicSite
	if err := json.Unmarshal(rawCatalog, &site); err != nil {
		t.Fatal(err)
	}
	if site.SchemaVersion != 2 || site.GeneratedAt != state.Catalog.UpdatedAt || len(site.Books) != 2 {
		t.Fatalf("unexpected public site identity: %+v", site)
	}
	wantStats := PublicStats{TotalBooks: 2, ActiveBooks: 1, WithdrawnBooks: 1, VersionSnapshots: 3, OfficialBytes: 100}
	if site.Stats != wantStats {
		t.Fatalf("stats = %+v, want %+v", site.Stats, wantStats)
	}
	if strings.Contains(string(rawCatalog), `"backup`) || strings.Contains(string(rawCatalog), `"sha256"`) {
		t.Fatalf("public catalog unexpectedly contains backup-only fields: %s", rawCatalog[:min(len(rawCatalog), 300)])
	}
	// The generated public data must attribute only B's 100 official bytes to
	// the active catalogue; the withdrawn book's size is retained privately.
	var catalogPayload struct {
		Stats struct {
			OfficialBytes int64 `json:"official_bytes"`
		} `json:"stats"`
	}
	if err := json.Unmarshal(rawCatalog, &catalogPayload); err != nil {
		t.Fatal(err)
	}
	if catalogPayload.Stats.OfficialBytes != 100 {
		t.Fatalf("withdrawn book size must not count as official active bytes: %+v", catalogPayload)
	}
	js, err := os.ReadFile(filepath.Join(dataDir, "catalog.js"))
	if err != nil {
		t.Fatal(err)
	}
	prefix := "window.__BOOK_CATALOG__ = "
	if !strings.HasPrefix(string(js), prefix) || !strings.HasSuffix(string(js), ";\n") {
		t.Fatal("catalog.js is not a safe JS assignment")
	}
	var jsSite PublicSite
	if err := json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimPrefix(string(js), prefix), ";\n")), &jsSite); err != nil || !reflect.DeepEqual(jsSite, site) {
		t.Fatalf("catalog.js and catalog.json disagree: %v", err)
	}
	var changePayload struct {
		GeneratedAt string        `json:"generated_at"`
		Events      []ChangeEvent `json:"events"`
	}
	rawChanges, _ := os.ReadFile(filepath.Join(dataDir, "changes.json"))
	if err := json.Unmarshal(rawChanges, &changePayload); err != nil || changePayload.GeneratedAt != site.GeneratedAt || len(changePayload.Events) != 1 {
		t.Fatalf("changes payload mismatch: %+v, %v", changePayload, err)
	}
	changeJS, _ := os.ReadFile(filepath.Join(dataDir, "changes.js"))
	if !strings.HasPrefix(string(changeJS), "window.__BOOK_CHANGES__ = ") || !strings.Contains(string(changeJS), `"type":"withdrawn"`) {
		t.Fatalf("changes.js is malformed: %s", changeJS)
	}
	llms, _ := os.ReadFile(filepath.Join(dir, "llms.txt"))
	for _, want := range []string{"# 课迹 · 电子教材目录与版本", "不托管、不镜像、不备份 PDF", "schema_version", "official_pdf_url", "active=true", "课藏在本机向官方按需取回", "https://github.com/mcAmiya/kecang-textbook-vault", "凭据和 PDF 都只留在本机"} {
		if !strings.Contains(string(llms), want) {
			t.Errorf("llms.txt missing %q", want)
		}
	}
}

// fixtureServer is a small programmable stand-in for the official endpoints.
// The actual PDF asset path is intentionally on this server too: any accidental
// PDF download in sync would increment pdfHits and fail the metadata-only test.
type fixtureServer struct {
	t       *testing.T
	base    string
	mu      sync.Mutex
	entries []catalogEntry
	details map[string]detailPayload
	status  map[string]int
	tags    []byte
	pdfHits int
}

func newFixtureServer(t *testing.T) *fixtureServer {
	t.Helper()
	f := &fixtureServer{
		t:       t,
		details: map[string]detailPayload{},
		status:  map[string]int{},
		tags:    []byte(`{"hierarchies":[{"tag_name":"高中","tag_dimension_id":"zxxxd","children":[{"tag_name":"语文","tag_dimension_id":"zxxxk"},{"tag_name":"统编版","tag_dimension_id":"zxxbb"}]}]}`),
	}
	server := httptest.NewServer(f)
	f.base = server.URL
	t.Cleanup(server.Close)
	f.addBook(bookAID, "书 A", "v1", 100, md5A1, "2026-08-18T12:25:30.183+0800")
	f.addBook(bookBID, "书 B", "v1", 200, md5B1, "2026-08-18T12:25:30.183+0800")
	return f
}

func fixtureDetail(base, id, title, suffix string, size int64, md5, updated string) detailPayload {
	return detailPayload{
		ID:          id,
		Title:       title,
		GlobalTitle: map[string]string{"zh-CN": title},
		TagList: []catalogTag{
			{TagID: electronicTagID, TagName: "电子教材", TagDimensionID: "5036342742"},
			{TagName: "高中", TagDimensionID: "zxxxd"},
			{TagName: "高中年级", TagDimensionID: "zxxnj"},
			{TagName: "语文", TagDimensionID: "zxxxk"},
			{TagName: "统编版", TagDimensionID: "zxxbb"},
			{TagName: "必修 上册", TagDimensionID: "zxxcc"},
		},
		UpdateTime:       updated,
		CreateTime:       "2022-09-29T19:29:25.101+0800",
		ResourceTypeCode: "assets_document",
		ProviderList:     []provider{{Name: "人民教育出版社"}},
		CustomProperties: detailCustomProperties{Thumbnails: []string{"https://cdn.example/" + id + ".jpg"}},
		TIItems: []tiItem{{
			ID: "pdf-" + suffix, Format: "pdf", FileFlag: "source", IsSource: true, Size: size, MD5: md5,
			Storages: []string{base + "/assets/" + id + "_" + suffix + ".pdf"},
		}},
	}
}

func (f *fixtureServer) addBook(id, title, suffix string, size int64, md5, updated string) {
	f.entries = append(f.entries, catalogEntry{
		ID: id, Title: title, ResourceTypeCode: "assets_document", UpdateTime: updated, CreateTime: "2022-09-29T19:29:25.101+0800",
		TagList: []catalogTag{{TagID: electronicTagID, TagName: "电子教材", TagDimensionID: "5036342742"}},
	})
	f.details[id] = fixtureDetail(f.base, id, title, suffix, size, md5, updated)
}

func (f *fixtureServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.URL.Path == "/version.json":
		_ = json.NewEncoder(w).Encode(versionPayload{Module: "tch_material", ModuleVersion: 100, URLs: f.base + "/part.json"})
	case r.URL.Path == "/part.json":
		_ = json.NewEncoder(w).Encode(f.entries)
	case r.URL.Path == "/tags.json":
		if f.status["tags"] != 0 {
			http.Error(w, "tags unavailable", f.status["tags"])
			return
		}
		_, _ = w.Write(f.tags)
	case strings.HasPrefix(r.URL.Path, "/detail/") && strings.HasSuffix(r.URL.Path, ".json"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/detail/"), ".json")
		if code := f.status[id]; code != 0 {
			http.Error(w, "detail unavailable", code)
			return
		}
		detail, ok := f.details[id]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(detail)
	case strings.HasPrefix(r.URL.Path, "/assets/"):
		f.pdfHits++
		http.Error(w, "PDF downloads are forbidden in metadata-only sync", http.StatusTeapot)
	default:
		http.NotFound(w, r)
	}
}

type fixtureRun struct {
	dir     string
	opts    SyncOptions
	report  *Report
	state   State
	changes ChangeLog
	site    PublicSite
}

func (f *fixtureServer) newRun(t *testing.T) *fixtureRun {
	t.Helper()
	dir := t.TempDir()
	cfg := Config{
		CatalogVersionURL: f.base + "/version.json",
		DetailURLTemplate: f.base + "/detail/{id}.json",
		PageURLTemplate:   "https://basic.smartedu.cn/tchMaterial/detail?contentType=assets_document&contentId={id}",
		TagTreeURL:        f.base + "/tags.json",
		Selection:         Selection{TagIDs: []string{electronicTagID}, ResourceTypes: []string{"assets_document"}},
		Workers:           4,
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(configPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return &fixtureRun{
		dir: dir,
		opts: SyncOptions{
			ConfigPath: configPath, StatePath: filepath.Join(dir, "state", "catalog.json"),
			ChangesPath: filepath.Join(dir, "state", "changes.json"), SiteDir: filepath.Join(dir, "site"),
			ReportPath: filepath.Join(dir, "report", "report.json"),
		},
	}
}

func (r *fixtureRun) run(t *testing.T, srv *fixtureServer) *Report {
	t.Helper()
	report, err := Run(context.Background(), r.opts)
	if err != nil {
		t.Fatalf("Run returned unexpected error: %v", err)
	}
	if report == nil {
		t.Fatal("Run returned nil report")
	}
	r.report = report
	stateRaw, err := os.ReadFile(r.opts.StatePath)
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	r.state = State{}
	if err := json.Unmarshal(stateRaw, &r.state); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	changesRaw, err := os.ReadFile(r.opts.ChangesPath)
	if err != nil {
		t.Fatalf("read changes: %v", err)
	}
	r.changes = ChangeLog{}
	if err := json.Unmarshal(changesRaw, &r.changes); err != nil {
		t.Fatalf("decode changes: %v", err)
	}
	siteRaw, err := os.ReadFile(filepath.Join(r.opts.SiteDir, "data", "catalog.json"))
	if err != nil {
		t.Fatalf("read public catalog: %v", err)
	}
	r.site = PublicSite{}
	if err := json.Unmarshal(siteRaw, &r.site); err != nil {
		t.Fatalf("decode public catalog: %v", err)
	}
	return report
}

func (r *fixtureRun) book(t *testing.T, id string) Book {
	t.Helper()
	for _, book := range r.state.Books {
		if book.ID == id {
			return book
		}
	}
	t.Fatalf("book %s missing from state", id)
	return Book{}
}

func eventTypes(log ChangeLog) []string {
	out := make([]string, 0, len(log.Events))
	for _, event := range log.Events {
		out = append(out, event.Type)
	}
	return out
}

func TestRunTracksMetadataVersionsWithdrawalsAndFailures(t *testing.T) {
	f := newFixtureServer(t)
	r := f.newRun(t)

	// First run: establish the baseline without downloading any PDF.
	report := r.run(t, f)
	if !report.Success || !report.Changed || report.Counts.NewBooks != 2 || report.Counts.Failures != 0 || report.Catalog.Matched != 2 {
		t.Fatalf("first run report = %+v", report)
	}
	if !reflect.DeepEqual(report.Counts, ReportCounts{NewBooks: 2}) {
		t.Fatalf("first run counts = %+v", report.Counts)
	}
	if len(r.state.Books) != 2 || r.state.SchemaVersion != stateSchemaVersion || r.state.Catalog.Taxonomy == nil || r.state.Books[0].ID != bookAID {
		t.Fatalf("baseline state is not sorted/complete: %+v", r.state)
	}
	for _, book := range r.state.Books {
		if !book.Active || len(book.Versions) != 1 || book.Versions[0].MD5 == "" || book.Versions[0].FirstSeenAt == "" {
			t.Fatalf("bad baseline book: %+v", book)
		}
	}
	if !reflect.DeepEqual(eventTypes(r.changes), []string{"book_added", "book_added"}) {
		t.Fatalf("baseline events = %v", eventTypes(r.changes))
	}
	if r.site.SchemaVersion != 2 || r.site.Stats.ActiveBooks != 2 || r.site.Stats.VersionSnapshots != 2 || r.site.Stats.OfficialBytes != 300 || r.site.Taxonomy == nil || len(r.site.Taxonomy.StageSubjects["高中"]) != 1 {
		t.Fatalf("baseline public site = %+v", r.site)
	}
	if f.pdfHits != 0 {
		t.Fatalf("metadata sync requested %d PDF asset(s)", f.pdfHits)
	}
	reportRaw, err := os.ReadFile(r.opts.ReportPath)
	if err != nil {
		t.Fatalf("report artifact missing: %v", err)
	}
	var writtenReport Report
	if err := json.Unmarshal(reportRaw, &writtenReport); err != nil || writtenReport.SchemaVersion != 3 || !writtenReport.Success || writtenReport.Counts.NewBooks != 2 {
		t.Fatalf("report artifact mismatch: %+v %v", writtenReport, err)
	}
	firstSeen := r.book(t, bookAID).FirstSeenAt
	stateBefore, _ := os.ReadFile(r.opts.StatePath)

	// Second run, same upstream: deterministic no-op, no new events, same state bytes.
	report = r.run(t, f)
	if !report.Success || report.Changed || !reflect.DeepEqual(report.Counts, ReportCounts{Unchanged: 2}) || len(r.changes.Events) != 2 {
		t.Fatalf("idempotent run report/changes = %+v / %v", report, eventTypes(r.changes))
	}
	stateAfter, _ := os.ReadFile(r.opts.StatePath)
	if string(stateBefore) != string(stateAfter) || r.book(t, bookAID).FirstSeenAt != firstSeen {
		t.Fatal("unchanged run rewrote state or changed first_seen_at")
	}
	if f.pdfHits != 0 {
		t.Fatalf("idempotent run requested PDF assets: %d", f.pdfHits)
	}

	// Third run: B gets new metadata (title/publisher/size/md5/url/time), so it
	// appends a version rather than replacing the existing snapshot. A is unchanged.
	f.mu.Lock()
	updatedB := fixtureDetail(f.base, bookBID, "书 B（修订版）", "v2", 250, md5B2, "2026-09-01T00:00:00+0800")
	updatedB.ProviderList = []provider{{Name: "新出版社"}}
	f.details[bookBID] = updatedB
	f.mu.Unlock()
	report = r.run(t, f)
	if !report.Success || !report.Changed {
		t.Fatalf("version run failed: %+v", report)
	}
	wantCounts := ReportCounts{UpdatedVersions: 1, MetadataChanged: 1, Unchanged: 1}
	if !reflect.DeepEqual(report.Counts, wantCounts) {
		t.Fatalf("version run counts = %+v, want %+v", report.Counts, wantCounts)
	}
	gotB := r.book(t, bookBID)
	if len(gotB.Versions) != 2 || gotB.Versions[0].MD5 != md5B1 || gotB.Versions[0].FileSize != 200 || gotB.Versions[1].MD5 != md5B2 || gotB.Versions[1].FileSize != 250 {
		t.Fatalf("new version did not append: %+v", gotB.Versions)
	}
	if gotB.Metadata.Title != "书 B（修订版）" || gotB.Metadata.Publisher != "新出版社" || gotB.Metadata.FileSize != 250 {
		t.Fatalf("current metadata not updated: %+v", gotB.Metadata)
	}
	if r.book(t, bookAID).Versions[0].MD5 != md5A1 {
		t.Fatal("A version changed unexpectedly")
	}
	wantTypes := []string{"book_added", "book_added", "metadata_changed", "version_added"}
	if !reflect.DeepEqual(eventTypes(r.changes), wantTypes) {
		t.Fatalf("events after version update = %v, want %v", eventTypes(r.changes), wantTypes)
	}
	event := r.changes.Events[len(r.changes.Events)-1]
	if event.BookID != bookBID || event.MD5 != md5B2 || event.FileSize != 250 || event.VersionURL != updatedB.TIItems[0].Storages[0] {
		t.Fatalf("version event missing identity: %+v", event)
	}
	if r.site.Stats.ActiveBooks != 2 || r.site.Stats.VersionSnapshots != 3 || r.site.Stats.OfficialBytes != 350 {
		t.Fatalf("public stats after append = %+v", r.site.Stats)
	}

	// Partial metadata failure: A fails with non-retryable 403, B is processed
	// normally. Previous A data is retained, failure is reported, but Run itself
	// succeeds operationally so the workflow can decide how to surface it.
	f.mu.Lock()
	f.status[bookAID] = http.StatusForbidden
	f.mu.Unlock()
	report = r.run(t, f)
	if report.Success || report.Error != "" || len(report.Failures) != 1 || report.Failures[0].ID != bookAID || report.Counts.Failures != 1 {
		t.Fatalf("partial failure report = %+v", report)
	}
	if !reflect.DeepEqual(report.Counts, ReportCounts{Unchanged: 1, Failures: 1}) {
		t.Fatalf("partial failure counts = %+v", report.Counts)
	}
	if got := r.book(t, bookAID); !got.Active || got.Metadata.Title != "书 A" || len(got.Versions) != 1 {
		t.Fatalf("partial failure damaged A: %+v", got)
	}
	if len(r.changes.Events) != 4 {
		t.Fatalf("partial failure should not create events: %v", eventTypes(r.changes))
	}
	f.mu.Lock()
	delete(f.status, bookAID)
	f.mu.Unlock()

	// A disappears from the official catalogue: keep its metadata/history but
	// mark it withdrawn. B remains active.
	f.mu.Lock()
	f.entries = []catalogEntry{f.entries[1]}
	f.mu.Unlock()
	report = r.run(t, f)
	if !report.Success || !reflect.DeepEqual(report.Counts, ReportCounts{Withdrawn: 1, Unchanged: 1}) {
		t.Fatalf("withdrawal counts = %+v, report=%+v", report.Counts, report)
	}
	gotA := r.book(t, bookAID)
	if gotA.Active || gotA.WithdrawnAt == "" || gotA.Metadata.Title != "书 A" || len(gotA.Versions) != 1 {
		t.Fatalf("withdrawn A should preserve metadata and history: %+v", gotA)
	}
	if !reflect.DeepEqual(eventTypes(r.changes)[4:], []string{"withdrawn"}) {
		t.Fatalf("withdrawal event missing: %v", eventTypes(r.changes))
	}
	if r.site.Stats.TotalBooks != 2 || r.site.Stats.ActiveBooks != 1 || r.site.Stats.WithdrawnBooks != 1 || r.site.Stats.OfficialBytes != 250 {
		t.Fatalf("public stats after withdrawal = %+v", r.site.Stats)
	}

	// Tag tree failure is non-fatal and preserves the previous display order.
	f.mu.Lock()
	f.status["tags"] = http.StatusNotFound
	f.mu.Unlock()
	report = r.run(t, f)
	if !report.Success || !reflect.DeepEqual(report.Counts, ReportCounts{Unchanged: 1}) || len(report.Warnings) != 1 || !strings.Contains(report.Warnings[0], "官方标签树获取失败") {
		t.Fatalf("tag tree fallback report = %+v", report)
	}
	if got := r.book(t, bookAID); got.Active || len(got.Versions) != 1 {
		t.Fatalf("already withdrawn A changed again: %+v", got)
	}
	if r.state.Catalog.Taxonomy == nil || len(r.state.Catalog.Taxonomy.Stages) != 1 || r.site.Taxonomy == nil {
		t.Fatal("tag tree failure lost the previous taxonomy")
	}
	f.mu.Lock()
	delete(f.status, "tags")
	f.mu.Unlock()

	// A returns: it is restored, not duplicated, and its history survives.
	f.mu.Lock()
	// Restore both entries in catalog order independent of the earlier removal.
	f.entries = []catalogEntry{
		{ID: bookAID, Title: "书 A", ResourceTypeCode: "assets_document", UpdateTime: "2026-08-18T12:25:30.183+0800", CreateTime: "2022-09-29T19:29:25.101+0800", TagList: []catalogTag{{TagID: electronicTagID, TagName: "电子教材", TagDimensionID: "5036342742"}}},
		{ID: bookBID, Title: "书 B", ResourceTypeCode: "assets_document", UpdateTime: "2026-09-01T00:00:00+0800", CreateTime: "2022-09-29T19:29:25.101+0800", TagList: []catalogTag{{TagID: electronicTagID, TagName: "电子教材", TagDimensionID: "5036342742"}}},
	}
	f.mu.Unlock()
	report = r.run(t, f)
	if !report.Success || !reflect.DeepEqual(report.Counts, ReportCounts{Restored: 1, Unchanged: 1}) {
		t.Fatalf("restore counts = %+v, report=%+v", report.Counts, report)
	}
	gotA = r.book(t, bookAID)
	if !gotA.Active || gotA.WithdrawnAt != "" || len(gotA.Versions) != 1 || gotA.Versions[0].MD5 != md5A1 || gotA.FirstSeenAt != firstSeen {
		t.Fatalf("restored A did not retain identity/history: %+v", gotA)
	}
	if len(r.state.Books) != 2 {
		t.Fatalf("restore duplicated a book: %d", len(r.state.Books))
	}
	if got := eventTypes(r.changes)[len(r.changes.Events)-1]; got != "restored" {
		t.Fatalf("last event = %q, want restored", got)
	}
	if r.site.Stats.ActiveBooks != 2 || r.site.Stats.WithdrawnBooks != 0 || r.site.Stats.OfficialBytes != 350 {
		t.Fatalf("public stats after restore = %+v", r.site.Stats)
	}

	// An empty or broken official selection must never mark the entire index
	// withdrawn or replace the previous good state.
	savedState, _ := os.ReadFile(r.opts.StatePath)
	savedChanges, _ := os.ReadFile(r.opts.ChangesPath)
	f.mu.Lock()
	f.entries = nil
	f.mu.Unlock()
	report, err = Run(context.Background(), r.opts)
	if err == nil || report == nil || report.Success || !strings.Contains(err.Error(), "catalog returned no resources") || !strings.Contains(report.Error, "catalog returned no resources") {
		t.Fatalf("empty catalogue was not rejected: report=%+v err=%v", report, err)
	}
	afterState, _ := os.ReadFile(r.opts.StatePath)
	afterChanges, _ := os.ReadFile(r.opts.ChangesPath)
	if string(savedState) != string(afterState) || string(savedChanges) != string(afterChanges) {
		t.Fatal("empty catalogue attempt modified state or change log")
	}
	rawReport, _ := os.ReadFile(r.opts.ReportPath)
	var failedReport Report
	if err := json.Unmarshal(rawReport, &failedReport); err != nil || failedReport.Success || failedReport.Error == "" {
		t.Fatalf("failure report artifact mismatch: %+v %v", failedReport, err)
	}
	if f.pdfHits != 0 {
		t.Fatalf("whole lifecycle requested PDF assets: %d", f.pdfHits)
	}
}

func TestBuildSiteUsesStoredMetadataWithoutCompilingDuringSync(t *testing.T) {
	f := newFixtureServer(t)
	r := f.newRun(t)
	r.opts.SiteDir = ""
	report, err := Run(context.Background(), r.opts)
	if err != nil || !report.Success {
		t.Fatalf("metadata sync failed: %+v, %v", report, err)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "site")); !os.IsNotExist(err) {
		t.Fatalf("normal sync unexpectedly generated a site: %v", err)
	}

	templateDir := filepath.Join(r.dir, "template")
	if err := os.MkdirAll(filepath.Join(templateDir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(templateDir, "index.html"), []byte("<h1>课迹</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A git worktree template contains this pointer file; it must never be
	// copied into the published site or overwrite the worktree metadata.
	if err := os.WriteFile(filepath.Join(templateDir, ".git"), []byte("gitdir: /tmp/example\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(templateDir, "assets", "site.css"), []byte("body{color:#123}"), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(r.dir, "built")
	if err := BuildSite(r.opts.StatePath, r.opts.ChangesPath, templateDir, outDir); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]string{
		"index.html": "<h1>课迹</h1>", "assets/site.css": "body{color:#123}",
	} {
		got, err := os.ReadFile(filepath.Join(outDir, filepath.FromSlash(rel)))
		if err != nil || string(got) != want {
			t.Fatalf("compiled template %s = %q, %v", rel, got, err)
		}
	}
	var site PublicSite
	raw, err := os.ReadFile(filepath.Join(outDir, "data", "catalog.json"))
	if err != nil || json.Unmarshal(raw, &site) != nil || len(site.Books) != 2 || site.GeneratedAt == "" {
		t.Fatalf("compiled catalog is invalid: %v %+v", err, site)
	}
	if _, err := os.Stat(filepath.Join(outDir, "llms.txt")); err != nil {
		t.Fatalf("compiled AI manifest missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outDir, ".git")); !os.IsNotExist(err) {
		t.Fatalf("compiled site unexpectedly contains repository metadata: %v", err)
	}
}

func TestRunAllDetailFailuresKeepsState(t *testing.T) {
	f := newFixtureServer(t)
	r := f.newRun(t)
	// Seed an existing baseline with one successful run.
	_ = r.run(t, f)
	savedState, _ := os.ReadFile(r.opts.StatePath)
	savedChanges, _ := os.ReadFile(r.opts.ChangesPath)
	f.mu.Lock()
	f.status[bookAID] = http.StatusForbidden
	f.status[bookBID] = http.StatusForbidden
	f.mu.Unlock()
	report, err := Run(context.Background(), r.opts)
	if err == nil || !strings.Contains(err.Error(), "all 2 detail requests failed") {
		t.Fatalf("all-detail-failure error = %v", err)
	}
	if report == nil || report.Success || len(report.Failures) != 2 || report.Counts.Failures != 2 {
		t.Fatalf("all-detail-failure report = %+v", report)
	}
	afterState, _ := os.ReadFile(r.opts.StatePath)
	afterChanges, _ := os.ReadFile(r.opts.ChangesPath)
	if string(savedState) != string(afterState) || string(savedChanges) != string(afterChanges) {
		t.Fatal("all-detail-failure run modified state or change log")
	}
	if f.pdfHits != 0 {
		t.Fatalf("failed details requested PDF assets: %d", f.pdfHits)
	}
}

func TestLoadStateRejectsLegacyOrInvalidDocuments(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if _, err := loadState(write("legacy.json", `{"schema_version":2,"books":[]}`)); err == nil || !strings.Contains(err.Error(), "unsupported state schema_version 2") {
		t.Fatalf("legacy state error = %v", err)
	}
	if _, err := loadState(write("invalid-id.json", `{"schema_version":3,"books":[{"id":"../../etc/passwd","metadata":{"title":"x"}}]}`)); err == nil || !strings.Contains(err.Error(), "invalid id") {
		t.Fatalf("invalid id error = %v", err)
	}
	if _, err := loadState(write("duplicate.json", fmt.Sprintf(`{"schema_version":3,"books":[{"id":%q,"metadata":{"title":"x"},"versions":[]},{"id":%q,"metadata":{"title":"y"},"versions":[]}]}`, bookAID, bookAID))); err == nil || !strings.Contains(err.Error(), "duplicate id") {
		t.Fatalf("duplicate state id error = %v", err)
	}
	if _, err := loadState(filepath.Join(dir, "missing.json")); err != nil {
		t.Fatalf("missing state should be a fresh baseline: %v", err)
	}
	if _, err := loadChangeLog(write("old-changes.json", `{"schema_version":1,"events":[]}`)); err == nil {
		t.Fatal("legacy change log was accepted")
	}
}

func TestOfficialMD5TokenFormats(t *testing.T) {
	for _, token := range []string{
		md5A1,
		strings.ToUpper(md5A1),
		md5A1 + "-3",
		md5A1 + "-12",
		"-" + md5A1,
	} {
		if !isOfficialMD5Token(token) {
			t.Fatalf("official checksum token %q was rejected", token)
		}
	}
	for _, token := range []string{
		"not-an-md5",
		md5A1 + "-",
		"-",
		"zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz",
		md5A1 + "-part",
	} {
		if isOfficialMD5Token(token) {
			t.Fatalf("malformed checksum token %q was accepted", token)
		}
	}
}

func TestMirrorRotationDoesNotCreateVersionOrMetadataChange(t *testing.T) {
	a := Version{
		SourceURL:         "https://r2-ndr.ykt.cbern.com.cn/edu_product/a.pdf",
		FileSize:          1024,
		MD5:               "ABCDEF",
		UpstreamUpdatedAt: "2026-01-01T00:00:00Z",
	}
	b := a
	b.SourceURL = "https://r1-ndr.ykt.cbern.com.cn/edu_product/a.pdf"
	if !sameVersion(a, b) {
		t.Fatal("the same upstream file on a different official mirror must not be treated as a new version")
	}
	b.MD5 = "000000"
	if sameVersion(a, b) {
		t.Fatal("different upstream content must still be treated as a new version")
	}
	oldMeta := Metadata{Title: "测试教材", CoverURL: "https://r2-ndr.ykt.cbern.com.cn/edu_product/cover.png"}
	nextMeta := oldMeta
	nextMeta.CoverURL = "https://r1-ndr.ykt.cbern.com.cn/edu_product/cover.png"
	if diff := metadataDiff(oldMeta, nextMeta); len(diff) != 0 {
		t.Fatalf("cover mirror rotation should not emit metadata changes: %+v", diff)
	}
	nextMeta.CoverURL = "https://r1-ndr.ykt.cbern.com.cn/edu_product/another-cover.png"
	if diff := metadataDiff(oldMeta, nextMeta); len(diff) != 1 || diff[0].Field != "封面" {
		t.Fatalf("a different cover object should still be reported: %+v", diff)
	}
}
