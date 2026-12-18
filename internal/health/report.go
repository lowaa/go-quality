// Package health assembles the repo health report: dead code, duplication,
// complexity, test strength and churn, read from the tools' raw outputs.
// It decides nothing pass or fail; it measures and ranks.
package health

import "time"

// SchemaVersion is the report's schema version (README.md, "Health
// report"). Bump it on any change a reader of the JSON would notice, other
// than an added field.
const SchemaVersion = 1

type Report struct {
	SchemaVersion int       `json:"schema_version"`
	GeneratedAt   time.Time `json:"generated_at"`
	Head          string    `json:"head"`
	WindowDays    int       `json:"window_days"`
	// Errors lists the collectors that broke: their sections are partial.
	Errors       []string        `json:"errors"`
	TestSources  []*TestSource   `json:"test_sources"`
	TestStrength []*PackageScore `json:"test_strength"`
	Hotspots     []*Hotspot      `json:"hotspots"`
	WeakTests    []*WeakTest     `json:"weak_tests"`
	DeadCode     []*DeadCode     `json:"dead_code"`
	Duplication  []*CloneGroup   `json:"duplication"`
	Complexity   []*Function     `json:"complexity"`
	Churn        []*FileChurn    `json:"churn"`
	Coupling     []*Coupling     `json:"coupling"`
	Other        []*Finding      `json:"other"`
}

// Location is a repo-relative, slash-separated file and line range. EndLine
// is 0 when the tool gives none.
type Location struct {
	File    string `json:"file"`
	Line    int    `json:"line,omitempty"`
	EndLine int    `json:"end_line,omitempty"`
}

type DeadCode struct {
	Location
	Symbol  string `json:"symbol,omitempty"`
	Message string `json:"message,omitempty"`
	Tool    string `json:"tool"`
}

// CloneGroup is a set of code fragments that are copies of each other.
type CloneGroup struct {
	Tool   string      `json:"tool"`
	Clones []*Location `json:"clones"`
	// Lines is the longest clone's length, which ranks the groups.
	Lines int `json:"lines"`
}

type Function struct {
	Location
	Name       string `json:"name"`
	Complexity int    `json:"complexity"`
	Tool       string `json:"tool"`
}

type FileChurn struct {
	File         string `json:"file"`
	Commits      int    `json:"commits"`
	LinesAdded   int    `json:"lines_added"`
	LinesDeleted int    `json:"lines_deleted"`
	Authors      int    `json:"authors"`
}

// LinesChanged is what churn ranks by.
func (f *FileChurn) LinesChanged() int { return f.LinesAdded + f.LinesDeleted }

type Coupling struct {
	A             string  `json:"a"`
	B             string  `json:"b"`
	SharedCommits int     `json:"shared_commits"`
	Degree        float64 `json:"degree"`
}

type Hotspot struct {
	File       string `json:"file"`
	Commits    int    `json:"commits"`
	Complexity int    `json:"complexity"`
	Score      int    `json:"score"`
}

// TestSource is one baseline the test strength came from, and when it was
// last committed: Updated is "uncommitted" when the working tree's copy
// differs from the last commit's.
type TestSource struct {
	Kind    string `json:"kind"`
	File    string `json:"file"`
	Updated string `json:"updated"`
}

// PackageScore is a package's coverage and mutation score in percent; nil
// is not measured.
type PackageScore struct {
	Module   string   `json:"module"`
	Package  string   `json:"package"`
	Coverage *float64 `json:"coverage"`
	Mutation *float64 `json:"mutation"`
}

type WeakTest struct {
	File     string   `json:"file"`
	Module   string   `json:"module"`
	Package  string   `json:"package"`
	Commits  int      `json:"commits"`
	Coverage *float64 `json:"coverage"`
	Mutation *float64 `json:"mutation"`
	Score    float64  `json:"score"`
}

// Finding is a repo command's finding of a kind the report has no section
// for.
type Finding struct {
	Location
	Tool    string  `json:"tool"`
	Message string  `json:"message"`
	Score   float64 `json:"score,omitempty"`
}
