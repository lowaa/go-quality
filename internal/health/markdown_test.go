package health

import (
	"bytes"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func render(t *testing.T, r *Report) string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, NewMarkdownWriter(&buf).Write(r))
	return buf.String()
}

func emptyReport() *Report {
	return &Report{SchemaVersion: SchemaVersion, GeneratedAt: time.Date(2026, 3, 4, 5, 6, 0, 0, time.UTC), WindowDays: 30}
}

func TestMarkdownEmptyReport(t *testing.T) {
	out := render(t, emptyReport())
	assert.Contains(t, out, "# Repo health")
	assert.Contains(t, out, "Commit `–`, 2026-03-04 05:06 UTC. Churn over the last 30 days.")
	assert.Contains(t, out, "(schema 1)")
	for _, h := range []string{"## Hotspots", "## Weakest-tested hot code", "## Not mutation-tested", "## Dead code", "## Duplicates", "## Most complex functions", "## Change coupling", "## Test strength"} {
		assert.Contains(t, out, h)
	}
	assert.Contains(t, out, "None: no complex file changed in the window.")
	assert.Contains(t, out, "None: every Go file that changed in the window is in a package scoring at least 80%.")
	assert.Contains(t, out, "None measured.")
	assert.Contains(t, out, "None: no files usually changed together in the window.")
	assert.Contains(t, out, "No coverage or mutation baseline.")
	assert.Contains(t, out, "None: every package with a coverage score has a mutation score.")
	assert.Equal(t, 2, countOf(out, "None found."))
	assert.NotContains(t, out, "Incomplete")
	assert.NotContains(t, out, "Other findings")
	assert.NotContains(t, out, "The top")
}

func countOf(s, sub string) int {
	n := 0
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			n++
		}
	}
	return n
}

func TestMarkdownSections(t *testing.T) {
	r := emptyReport()
	r.Head = "abc"
	r.Hotspots = []*Hotspot{{File: "hot.go", Commits: 3, Complexity: 7, Score: 21}}
	r.WeakTests = []*WeakTest{
		{File: "w.go", Module: ".", Package: "./w", Commits: 2, Coverage: f64(50), Score: 1},
		{File: "sub/v.go", Module: "sub", Package: ".", Commits: 1, Mutation: f64(12.34), Score: 0.5},
	}
	r.DeadCode = []*DeadCode{
		{Location: Location{File: "d.go", Line: 3}, Symbol: "pkg.F", Message: "unreachable", Tool: "deadcode"},
		{Location: Location{File: "e.go"}, Message: "U1000: unused", Tool: "staticcheck"},
	}
	r.Duplication = []*CloneGroup{{Tool: "dupl", Lines: 5, Clones: []*Location{{File: "a.go", Line: 1, EndLine: 5}, {File: "b.go", Line: 2, EndLine: 6}}}}
	r.Complexity = []*Function{{Location: Location{File: "c.go", Line: 9}, Name: "pkg.Big", Complexity: 33}}
	r.Coupling = []*Coupling{{A: "a.go", B: "b.go", SharedCommits: 4, Degree: 0.756}}
	r.TestSources = []*TestSource{{Kind: "coverage", File: "quality_baseline/coverage.txt", Updated: "2026-01-02"}}
	r.TestStrength = []*PackageScore{
		{Module: ".", Package: "./w", Coverage: f64(50)},
		{Module: "sub", Package: ".", Mutation: f64(70)},
		{Module: "sub", Package: "./both", Coverage: f64(90), Mutation: f64(85)},
	}
	r.Other = []*Finding{{Location: Location{File: "o.go", Line: 1}, Tool: "mine", Message: "smell"}}

	out := render(t, r)
	for _, want := range []string{
		"Commit `abc`",
		"| `hot.go` | 3 | 7 | 21 |",
		"| `w.go` | `./w` | 2 | 50.0% | – | 1.0 |",
		"| `sub/v.go` | `sub .` | 1 | – | 12.3% | 0.5 |",
		"- `d.go:3` `pkg.F`: unreachable (deadcode)",
		"- `e.go` U1000: unused (staticcheck)",
		"- 5 lines, 2 copies (dupl): `a.go:1-5`, `b.go:2-6`",
		"| `pkg.Big` | `c.go:9` | 33 |",
		"| `a.go` | `b.go` | 4 | 76% |",
		"- coverage: `quality_baseline/coverage.txt`, 2026-01-02",
		"| `./w` | 50.0% | – |",
		"| `sub .` | – | 70.0% |",
		"## Not mutation-tested\n\nPackages with a coverage score and no mutation score",
		"- `./w`: coverage 50.0%\n\n",
		"## Other findings",
		"- `o.go:1` smell (mine)",
	} {
		assert.Contains(t, out, want)
	}
	assert.NotContains(t, out, "None")
	assert.NotContains(t, out, "No coverage or mutation baseline")
	assert.NotContains(t, out, "- `sub .`:", "no coverage score")
	assert.NotContains(t, out, "- `sub ./both`:", "has a mutation score")
}

func TestMarkdownTruncation(t *testing.T) {
	r := emptyReport()
	for i := range 12 {
		r.Hotspots = append(r.Hotspots, &Hotspot{File: fmt.Sprintf("h%02d.go", i), Commits: 1, Complexity: 1, Score: 1})
	}
	for i := range 35 {
		r.DeadCode = append(r.DeadCode, &DeadCode{Location: Location{File: fmt.Sprintf("d%02d.go", i)}, Tool: "t"})
		r.Other = append(r.Other, &Finding{Location: Location{File: fmt.Sprintf("o%02d.go", i)}, Tool: "t"})
		r.TestStrength = append(r.TestStrength, &PackageScore{Module: ".", Package: fmt.Sprintf("./u%02d", i), Coverage: f64(1)})
	}
	out := render(t, r)
	assert.Contains(t, out, "The top 10 of 12.")
	assert.Contains(t, out, "`h09.go`")
	assert.NotContains(t, out, "`h10.go`")
	assert.Contains(t, out, "The top 30 of 35.")
	assert.Contains(t, out, "`d29.go`")
	assert.NotContains(t, out, "`d30.go`")
	assert.NotContains(t, out, "`o30.go`")
	assert.Contains(t, out, "- `./u29`:")
	assert.NotContains(t, out, "- `./u30`:")
	assert.Equal(t, 4, countOf(out, "The top"))
}

func TestMarkdownNoTruncationAtTheLimit(t *testing.T) {
	r := emptyReport()
	for i := range 10 {
		r.Hotspots = append(r.Hotspots, &Hotspot{File: fmt.Sprintf("h%02d.go", i)})
	}
	out := render(t, r)
	assert.NotContains(t, out, "The top")
	assert.Contains(t, out, "`h09.go`")
}

func TestMarkdownIncompleteBlock(t *testing.T) {
	r := emptyReport()
	r.Errors = []string{"gocognit broke", "module sub: dupl output: boom"}
	out := render(t, r)
	assert.Contains(t, out, "**Incomplete:**")
	assert.Contains(t, out, "- gocognit broke\n")
	assert.Contains(t, out, "- module sub: dupl output: boom\n")
}

func TestLocationString(t *testing.T) {
	tests := []struct {
		l    Location
		want string
	}{
		{Location{File: "a.go"}, "a.go"},
		{Location{File: "a.go", Line: 4}, "a.go:4"},
		{Location{File: "a.go", Line: 4, EndLine: 4}, "a.go:4"},
		{Location{File: "a.go", Line: 4, EndLine: 9}, "a.go:4-9"},
		{Location{File: "a.go", EndLine: 9}, "a.go"},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, tt.l.String())
	}
}

type failWriter struct{ writes int }

func (w *failWriter) Write([]byte) (int, error) {
	w.writes++
	return 0, errors.New("disk full")
}

func TestMarkdownReturnsFirstWriteError(t *testing.T) {
	w := &failWriter{}
	err := NewMarkdownWriter(w).Write(emptyReport())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "disk full")
	assert.Equal(t, 1, w.writes, "stops writing after the first error")
}
