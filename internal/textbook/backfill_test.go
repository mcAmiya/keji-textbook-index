package textbook

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"textbook-sync/internal/smartedu"
)

func backfillTestBook(id, title, fileName, digest string) Book {
	pdfURL := "https://r1-ndr.ykt.cbern.com.cn/edu_product/esp/assets/" + id + ".pkg/" + fileName
	return Book{
		ID: id, Active: true, FirstSeenAt: "2026-12-30T09:59:03Z", LastChangedAt: "2026-12-30T09:59:03Z", MetadataUpdatedAt: "2026-12-30T09:59:03Z",
		Metadata: Metadata{
			Title: title, Stage: "小学", Subject: "语文", Edition: "统编版", OfficialPDFURL: pdfURL, OriginalPDFName: fileName,
			FileSize: 5000, MD5: digest, UpstreamUpdatedAt: "2026-08-18T04:25:30Z", CreateTime: "2022-09-29T11:29:25Z",
		},
		Versions: []Version{{SourceURL: pdfURL, FileSize: 5000, MD5: digest, UpstreamUpdatedAt: "2026-08-18T04:25:30Z", FirstSeenAt: "2026-12-30T09:59:03Z"}},
	}
}

func readBackfillFixture(t *testing.T, statePath, changesPath string) (State, ChangeLog) {
	t.Helper()
	state, err := loadState(statePath)
	if err != nil {
		t.Fatalf("loadState: %v", err)
	}
	changes, err := loadChangeLog(changesPath)
	if err != nil {
		t.Fatalf("loadChangeLog: %v", err)
	}
	return state, changes
}

func TestBackfillPrependsHistoricalSnapshotsAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "catalog.json")
	changesPath := filepath.Join(dir, "changes.json")
	siteDir := filepath.Join(dir, "site")
	reportPath := filepath.Join(dir, "backfill.json")
	id1 := "11111111-1111-4111-8111-111111111111"
	id2 := "22222222-2222-4222-8222-222222222222"
	initial := State{
		SchemaVersion: stateSchemaVersion,
		Catalog:       CatalogState{ModuleVersion: 1779292744, Partitions: 4, Resources: 3563, Matched: 2, UpdatedAt: "2026-12-30T10:00:00Z"},
		Books: []Book{
			// Current URL is named. Both legacy layouts are older objects.
			backfillTestBook(id1, "有历史版本的教材", "current.pdf", strings.Repeat("c", 32)),
			// Current URL already is the generic assets/pdf.pdf path: probe only assets_document.
			backfillTestBook(id2, "没有历史版本的教材", "pdf.pdf", strings.Repeat("d", 32)),
		},
	}
	if err := writeJSONFile(statePath, initial); err != nil {
		t.Fatalf("write state: %v", err)
	}
	oldURL := "https://r1-ndr.ykt.cbern.com.cn/edu_product/esp/assets_document/" + id1 + ".pkg/pdf.pdf"
	midURL := "https://r1-ndr.ykt.cbern.com.cn/edu_product/esp/assets/" + id1 + ".pkg/pdf.pdf"
	missingURL := "https://r1-ndr.ykt.cbern.com.cn/edu_product/esp/assets_document/" + id2 + ".pkg/pdf.pdf"
	var (
		callsMu sync.Mutex
		calls   = map[string]int{}
	)
	probe := func(_ context.Context, rawURL, tokenPath string, client *http.Client) (smartedu.ObjectInfo, error) {
		callsMu.Lock()
		calls[rawURL]++
		callsMu.Unlock()
		switch rawURL {
		case oldURL:
			return smartedu.ObjectInfo{URL: rawURL, Size: 1000, MD5: strings.Repeat("a", 32), ObjectTime: "2022-09-06T00:00:00Z", Authenticated: true}, nil
		case midURL:
			return smartedu.ObjectInfo{URL: rawURL, Size: 3000, MD5: strings.Repeat("b", 32), ObjectTime: "2023-08-10T00:00:00Z", Authenticated: true}, nil
		case missingURL:
			return smartedu.ObjectInfo{}, smartedu.ErrObjectNotFound
		default:
			t.Fatalf("unexpected probe URL %q", rawURL)
			return smartedu.ObjectInfo{}, nil
		}
	}
	options := BackfillOptions{StatePath: statePath, ChangesPath: changesPath, SiteDir: siteDir, ReportPath: reportPath, Workers: 2, probe: probe}

	report, err := Backfill(context.Background(), options)
	if err != nil {
		t.Fatalf("Backfill: %v", err)
	}
	if !report.Success || !report.Changed || report.BooksScanned != 2 || report.RequestedProbes != 3 || report.CandidatesProbed != 3 ||
		report.ObjectsFound != 2 || report.HistoricalAdded != 2 || report.AlreadyPresent != 0 || report.CurrentObjects != 1 || report.MissingObjects != 1 || len(report.Failures) != 0 {
		t.Fatalf("unexpected first report: %+v", report)
	}
	state, changes := readBackfillFixture(t, statePath, changesPath)
	book := state.Books[0]
	if len(book.Versions) != 3 || book.Versions[0].SourceURL != oldURL || book.Versions[1].SourceURL != midURL || book.Versions[2].SourceURL != book.Metadata.OfficialPDFURL {
		t.Fatalf("versions order = %+v", book.Versions)
	}
	if book.Versions[0].Origin != "backfill" || book.Versions[1].Origin != "backfill" || book.Versions[2].Origin != "" {
		t.Fatalf("origins = %#v %#v %#v", book.Versions[0].Origin, book.Versions[1].Origin, book.Versions[2].Origin)
	}
	if book.Versions[0].UpstreamUpdatedAt != "2022-09-06T00:00:00Z" || book.Versions[1].UpstreamUpdatedAt != "2023-08-10T00:00:00Z" {
		t.Fatalf("historical object times not retained: %+v", book.Versions)
	}
	if book.LastChangedAt == "2026-12-30T09:59:03Z" {
		t.Fatalf("backfill did not update last_changed_at")
	}
	if len(changes.Events) != 2 || changes.Events[0].Type != "version_backfilled" || changes.Events[1].Type != "version_backfilled" || changes.Events[0].VersionURL != oldURL || changes.Events[1].VersionURL != midURL {
		t.Fatalf("unexpected events: %+v", changes.Events)
	}
	var site PublicSite
	siteRaw, err := os.ReadFile(filepath.Join(siteDir, "data", "catalog.json"))
	if err != nil {
		t.Fatalf("read generated site: %v", err)
	}
	if err := json.Unmarshal(siteRaw, &site); err != nil {
		t.Fatalf("parse generated site: %v", err)
	}
	if site.Stats.VersionSnapshots != 4 || site.Stats.ActiveBooks != 2 || site.Stats.OfficialBytes != 10000 {
		t.Fatalf("unexpected site stats: %+v", site.Stats)
	}
	secondBook := state.Books[1]
	if len(secondBook.Versions) != 1 || secondBook.LastChangedAt != "2026-12-30T09:59:03Z" {
		t.Fatalf("book without history changed: %+v", secondBook)
	}

	// A rerun re-probes the same objects but must not duplicate versions,
	// mutate the state, append events, or rewrite the site.
	stateBefore, _ := os.ReadFile(statePath)
	changesBefore, _ := os.ReadFile(changesPath)
	siteBefore, _ := os.ReadFile(filepath.Join(siteDir, "data", "catalog.json"))
	report, err = Backfill(context.Background(), options)
	if err != nil {
		t.Fatalf("second Backfill: %v", err)
	}
	if report.Changed || !report.Success || report.CandidatesProbed != 3 || report.ObjectsFound != 2 || report.HistoricalAdded != 0 || report.AlreadyPresent != 2 || report.CurrentObjects != 1 || report.MissingObjects != 1 {
		t.Fatalf("unexpected rerun report: %+v", report)
	}
	stateAfter, _ := os.ReadFile(statePath)
	changesAfter, _ := os.ReadFile(changesPath)
	siteAfter, _ := os.ReadFile(filepath.Join(siteDir, "data", "catalog.json"))
	if !bytes.Equal(stateBefore, stateAfter) || !bytes.Equal(changesBefore, changesAfter) || !bytes.Equal(siteBefore, siteAfter) {
		t.Fatalf("idempotent rerun rewrote files")
	}
	if calls[oldURL] != 2 || calls[midURL] != 2 || calls[missingURL] != 2 {
		t.Fatalf("unexpected probe call counts: %#v", calls)
	}
	if reportRaw, err := os.ReadFile(reportPath); err != nil || !bytes.Contains(reportRaw, []byte(`"historical_added": 0`)) {
		t.Fatalf("report not written correctly: %v %s", err, reportRaw)
	}
}

func TestBackfillStopsOnExpiredLoginAndKeepsState(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "catalog.json")
	changesPath := filepath.Join(dir, "changes.json")
	siteDir := filepath.Join(dir, "site")
	reportPath := filepath.Join(dir, "backfill.json")
	id := "33333333-3333-4333-8333-333333333333"
	initial := State{SchemaVersion: stateSchemaVersion, Catalog: CatalogState{UpdatedAt: "2026-12-30T10:00:00Z"}, Books: []Book{backfillTestBook(id, "登录过期的测试书", "current.pdf", strings.Repeat("e", 32))}}
	if err := writeJSONFile(statePath, initial); err != nil {
		t.Fatalf("write state: %v", err)
	}
	before, _ := os.ReadFile(statePath)
	report, err := Backfill(context.Background(), BackfillOptions{
		StatePath: statePath, ChangesPath: changesPath, SiteDir: siteDir, ReportPath: reportPath, Workers: 1,
		probe: func(context.Context, string, string, *http.Client) (smartedu.ObjectInfo, error) {
			return smartedu.ObjectInfo{}, smartedu.ErrUnauthorized
		},
	})
	if !errors.Is(err, smartedu.ErrUnauthorized) {
		t.Fatalf("error = %v, want ErrUnauthorized", err)
	}
	if report.Success || report.Changed || report.HistoricalAdded != 0 || report.CandidatesProbed != 1 || report.RequestedProbes != 2 || report.Error == "" {
		t.Fatalf("unexpected report on expired login: %+v", report)
	}
	after, _ := os.ReadFile(statePath)
	if !bytes.Equal(before, after) {
		t.Fatalf("expired login modified state")
	}
	if _, err := os.Stat(filepath.Join(siteDir, "data", "catalog.json")); !os.IsNotExist(err) {
		t.Fatalf("expired login generated site data")
	}
}
