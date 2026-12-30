package textbook

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"textbook-sync/internal/smartedu"
)

const backfillSchemaVersion = 1

type objectProbe func(ctx context.Context, rawURL, tokenPath string, client *http.Client) (smartedu.ObjectInfo, error)

// BackfillOptions configures the one-time historical metadata recovery. It
// probes headers only: no PDF is downloaded, stored or published.
type BackfillOptions struct {
	StatePath   string
	ChangesPath string
	SiteDir     string
	ReportPath  string
	TokenPath   string
	Workers     int
	Limit       int

	probe objectProbe
}

type BackfillReport struct {
	SchemaVersion    int       `json:"schema_version"`
	Success          bool      `json:"success"`
	Changed          bool      `json:"changed"`
	StartedAt        string    `json:"started_at"`
	FinishedAt       string    `json:"finished_at"`
	Error            string    `json:"error,omitempty"`
	BooksScanned     int       `json:"books_scanned"`
	RequestedProbes  int       `json:"requested_probes"`
	CandidatesProbed int       `json:"candidates_probed"`
	ObjectsFound     int       `json:"objects_found"`
	HistoricalAdded  int       `json:"historical_added"`
	AlreadyPresent   int       `json:"already_present"`
	CurrentObjects   int       `json:"current_objects_skipped"`
	MissingObjects   int       `json:"missing_objects"`
	Failures         []Failure `json:"failures"`
}

type backfillCandidate struct {
	URL string
}

type backfillBookResult struct {
	started        bool
	index          int
	probed         int
	currentObjects int
	missingObjects int
	found          []Version
	failures       []Failure
	fatal          error
}

// historicalPDFCandidates returns the two legacy official storage layouts,
// oldest first. The regular current object URL is never a candidate.
func historicalPDFCandidates(id string) []string {
	if !validContentID(id) {
		return nil
	}
	base := "https://r1-ndr.ykt.cbern.com.cn/edu_product/esp/"
	return []string{
		base + "assets_document/" + id + ".pkg/pdf.pdf",
		base + "assets/" + id + ".pkg/pdf.pdf",
	}
}

func hasObjectIdentity(versions []Version, candidate Version) bool {
	for _, version := range versions {
		if version.SourceURL == candidate.SourceURL && version.FileSize == candidate.FileSize && strings.EqualFold(version.MD5, candidate.MD5) {
			return true
		}
	}
	return false
}

func backfillVersion(info smartedu.ObjectInfo, now string) (Version, error) {
	md5 := strings.TrimSpace(info.MD5)
	if md5 != "" && !isOfficialMD5Token(md5) {
		md5 = ""
	}
	version := Version{
		SourceURL:         info.URL,
		FileSize:          info.Size,
		MD5:               md5,
		UpstreamUpdatedAt: info.ObjectTime,
		FirstSeenAt:       now,
		Origin:            "backfill",
	}
	if err := validateVersion(version); err != nil {
		return Version{}, err
	}
	return version, nil
}

// Backfill recovers old official PDF identities by probing two historical
// storage paths for each selected book. It is deliberately separate from Run:
// regular metadata sync needs no login and never depends on old objects.
func Backfill(ctx context.Context, opts BackfillOptions) (report BackfillReport, runErr error) {
	started := time.Now()
	if ctx == nil {
		ctx = context.Background()
	}
	if opts.Workers <= 0 {
		opts.Workers = 4
	}
	if opts.Workers > 16 {
		opts.Workers = 16
	}
	if opts.Limit < 0 {
		opts.Limit = 0
	}
	if opts.probe == nil {
		opts.probe = smartedu.Probe
	}
	if opts.ReportPath == "" {
		opts.ReportPath = filepath.Join(filepath.Dir(opts.StatePath), ".sync", "backfill.json")
	}
	report = BackfillReport{
		SchemaVersion: backfillSchemaVersion,
		StartedAt:     started.UTC().Format(time.RFC3339),
		Failures:      []Failure{},
	}
	defer func() {
		report.FinishAt(nowUTC())
		if runErr != nil && report.Error == "" {
			report.Error = runErr.Error()
		}
		_ = writeJSONFile(opts.ReportPath, report)
	}()

	previous, err := loadState(opts.StatePath)
	if err != nil {
		runErr = err
		return report, runErr
	}
	if len(previous.Books) == 0 {
		runErr = fmt.Errorf("状态文件中没有可补录的书目，请先运行 sync")
		return report, runErr
	}
	changes, err := loadChangeLog(opts.ChangesPath)
	if err != nil {
		runErr = err
		return report, runErr
	}
	next := normalizeState(previous)
	selected := make([]int, 0, len(next.Books))
	for i := range next.Books {
		if opts.Limit > 0 && len(selected) >= opts.Limit {
			break
		}
		selected = append(selected, i)
	}
	report.BooksScanned = len(selected)

	// Planning happens on the single goroutine. Workers only perform probes and
	// never touch State or ChangeLog.
	type plannedBook struct {
		book       *Book
		candidates []backfillCandidate
	}
	plans := make([]plannedBook, len(selected))
	for pos, bookIndex := range selected {
		book := &next.Books[bookIndex]
		planned := plannedBook{book: book}
		for _, candidateURL := range historicalPDFCandidates(book.ID) {
			if candidateURL == strings.TrimSpace(book.Metadata.OfficialPDFURL) {
				report.CurrentObjects++
				continue
			}
			// Already-present objects still get probed so a rerun can report a
			// complete audit. Only genuinely new historical identities are added.
			planned.candidates = append(planned.candidates, backfillCandidate{URL: candidateURL})
			report.RequestedProbes++
		}
		plans[pos] = planned
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		fatalOnce sync.Once
		fatalErr  error
		wg        sync.WaitGroup
	)
	jobs := make(chan int)
	results := make([]backfillBookResult, len(selected))
	workers := opts.Workers
	if workers > len(selected) {
		workers = len(selected)
	}
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for pos := range jobs {
				result := backfillBookResult{started: true, index: pos}
				planned := plans[pos]
				now := nowUTC()
				for _, candidate := range planned.candidates {
					if err := runCtx.Err(); err != nil {
						result.fatal = err
						break
					}
					result.probed++
					info, probeErr := opts.probe(runCtx, candidate.URL, opts.TokenPath, nil)
					if probeErr != nil {
						if errors.Is(probeErr, smartedu.ErrUnauthorized) {
							fatalOnce.Do(func() {
								fatalErr = fmt.Errorf("官方登录态无效或已过期: %w", probeErr)
								cancel()
							})
							result.fatal = probeErr
							break
						}
						if errors.Is(probeErr, context.Canceled) || errors.Is(probeErr, context.DeadlineExceeded) {
							result.fatal = probeErr
							break
						}
						if errors.Is(probeErr, smartedu.ErrObjectNotFound) {
							result.missingObjects++
							continue
						}
						result.failures = append(result.failures, Failure{
							ID: planned.book.ID, Title: planned.book.Metadata.Title,
							Stage: "history", Message: probeErr.Error(),
						})
						continue
					}
					info.URL = candidate.URL
					version, versionErr := backfillVersion(info, now)
					if versionErr != nil {
						result.failures = append(result.failures, Failure{
							ID: planned.book.ID, Title: planned.book.Metadata.Title,
							Stage: "history", Message: fmt.Sprintf("历史对象 %s: %v", candidate.URL, versionErr),
						})
						continue
					}
					if (strings.EqualFold(version.MD5, planned.book.Metadata.MD5) && version.MD5 != "" && version.FileSize == planned.book.Metadata.FileSize) ||
						(version.SourceURL == strings.TrimSpace(planned.book.Metadata.OfficialPDFURL) && version.FileSize == planned.book.Metadata.FileSize) {
						result.currentObjects++
						continue
					}
					duplicate := false
					for _, prior := range result.found {
						if prior.SourceURL == version.SourceURL && prior.FileSize == version.FileSize && strings.EqualFold(prior.MD5, version.MD5) {
							duplicate = true
							break
						}
					}
					if !duplicate {
						result.found = append(result.found, version)
					}
				}
				results[pos] = result
			}
		}()
	}
produce:
	for pos := range plans {
		select {
		case jobs <- pos:
		case <-runCtx.Done():
			break produce
		}
	}
	close(jobs)
	wg.Wait()

	// Persist completed progress even when authentication expired midway.
	for _, result := range results {
		if !result.started {
			continue
		}
		planned := plans[result.index]
		book := planned.book
		report.CandidatesProbed += result.probed
		report.CurrentObjects += result.currentObjects
		report.MissingObjects += result.missingObjects
		report.Failures = append(report.Failures, result.failures...)
		added := make([]Version, 0, len(result.found))
		for _, version := range result.found {
			if hasObjectIdentity(book.Versions, version) {
				report.AlreadyPresent++
				continue
			}
			added = append(added, version)
		}
		report.ObjectsFound += len(result.found)
		if len(added) == 0 {
			continue
		}
		book.Versions = append(append([]Version(nil), added...), book.Versions...)
		book.LastChangedAt = nowUTC()
		for _, version := range added {
			report.HistoricalAdded++
			summary := fmt.Sprintf("补录历史官方快照：%s · 对象时间 %s · %s", formatBackfillBytes(version.FileSize), version.UpstreamUpdatedAt, version.SourceURL)
			changes.Events = append(changes.Events, ChangeEvent{
				Type: "version_backfilled", Time: book.LastChangedAt, BookID: book.ID, Title: book.Metadata.Title,
				Summary: summary, VersionURL: version.SourceURL, FileSize: version.FileSize, MD5: version.MD5,
			})
		}
	}
	next = normalizeState(next)
	changed := !stateContentEqual(previous, next)
	if changed {
		if err := writeJSONFile(opts.StatePath, next); err != nil {
			runErr = err
			return report, runErr
		}
	}
	if report.HistoricalAdded > 0 {
		if err := writeJSONFile(opts.ChangesPath, changes); err != nil {
			runErr = err
			return report, runErr
		}
	}
	if changed || report.HistoricalAdded > 0 {
		if err := generateSite(next, changes, opts.SiteDir); err != nil {
			runErr = err
			return report, runErr
		}
	}
	report.Changed = changed || report.HistoricalAdded > 0
	report.Success = len(report.Failures) == 0 && fatalErr == nil
	if fatalErr != nil {
		runErr = fatalErr
		return report, runErr
	}
	if len(report.Failures) > 0 {
		runErr = fmt.Errorf("%d 个历史对象探测失败，详见补录报告", len(report.Failures))
		return report, runErr
	}
	return report, nil
}

func (r *BackfillReport) FinishAt(at string) {
	r.FinishedAt = at
	if r.Failures == nil {
		r.Failures = []Failure{}
	}
}

func nowUTC() string { return time.Now().UTC().Format(time.RFC3339) }

func formatBackfillBytes(size int64) string {
	const mib = 1024 * 1024
	if size >= mib {
		return fmt.Sprintf("%.1f MiB", float64(size)/mib)
	}
	return fmt.Sprintf("%d 字节", size)
}
