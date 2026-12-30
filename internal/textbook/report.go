package textbook

import "time"

const reportSchemaVersion = 3

type ReportCatalog struct {
	ModuleVersion int64 `json:"module_version"`
	Partitions    int   `json:"partitions"`
	Resources     int   `json:"resources"`
	Matched       int   `json:"matched"`
}

type ReportCounts struct {
	NewBooks        int `json:"new_books"`
	UpdatedVersions int `json:"updated_versions"`
	MetadataChanged int `json:"metadata_changed"`
	Unchanged       int `json:"unchanged"`
	Withdrawn       int `json:"withdrawn"`
	Restored        int `json:"restored"`
	Failures        int `json:"failures"`
}

type BookChange struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Action     string `json:"action"`
	VersionURL string `json:"version_url,omitempty"`
	FileSize   int64  `json:"file_size,omitempty"`
	MD5        string `json:"md5,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

type Failure struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Stage   string `json:"stage"`
	Message string `json:"message"`
}

// Report is written on every run so a scheduled sync leaves an audit trail as
// a workflow artifact without committing transient logs.
type Report struct {
	SchemaVersion int           `json:"schema_version"`
	Success       bool          `json:"success"`
	Changed       bool          `json:"changed"`
	StartedAt     string        `json:"started_at"`
	FinishedAt    string        `json:"finished_at"`
	Error         string        `json:"error,omitempty"`
	Catalog       ReportCatalog `json:"catalog"`
	Counts        ReportCounts  `json:"counts"`
	Books         []BookChange  `json:"books"`
	Failures      []Failure     `json:"failures"`
	Warnings      []string      `json:"warnings"`
}

func newReport(started time.Time) *Report {
	return &Report{
		SchemaVersion: reportSchemaVersion,
		StartedAt:     started.UTC().Format(time.RFC3339),
		Books:         []BookChange{},
		Failures:      []Failure{},
		Warnings:      []string{},
	}
}

func (r *Report) finish(at time.Time) {
	r.FinishedAt = at.UTC().Format(time.RFC3339)
	r.Counts.Failures = len(r.Failures)
	if r.Books == nil {
		r.Books = []BookChange{}
	}
	if r.Failures == nil {
		r.Failures = []Failure{}
	}
	if r.Warnings == nil {
		r.Warnings = []string{}
	}
}
