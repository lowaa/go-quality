package health

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var fixedNow = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

type fixture struct {
	repo, raw string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	return &fixture{repo: t.TempDir(), raw: t.TempDir()}
}

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
	require.NoError(t, os.WriteFile(p, []byte(content), 0o600))
}

func (f *fixture) repoFile(t *testing.T, rel, content string) { writeFile(t, f.repo, rel, content) }
func (f *fixture) rawFile(t *testing.T, rel, content string)  { writeFile(t, f.raw, rel, content) }

func (f *fixture) build(t *testing.T) *Report {
	t.Helper()
	r, err := (&Builder{Repo: f.repo, Raw: f.raw, WindowDays: 90, Now: fixedNow, Coupling: DefaultCouplingOptions()}).Build()
	require.NoError(t, err)
	return r
}

func TestBuildEmptyRawDir(t *testing.T) {
	f := newFixture(t)
	r := f.build(t)
	assert.Equal(t, SchemaVersion, r.SchemaVersion)
	assert.Equal(t, fixedNow, r.GeneratedAt)
	assert.Equal(t, 90, r.WindowDays)
	assert.Empty(t, r.Head)

	data, err := json.Marshal(r)
	require.NoError(t, err)
	var generic map[string]any
	require.NoError(t, json.Unmarshal(data, &generic))
	for _, k := range []string{"errors", "test_sources", "test_strength", "hotspots", "weak_tests", "dead_code", "duplication", "complexity", "churn", "coupling", "other"} {
		assert.Equal(t, []any{}, generic[k], k)
	}
}

func TestBuildGeneratedAtIsUTC(t *testing.T) {
	f := newFixture(t)
	local := time.FixedZone("X", 3600)
	r, err := (&Builder{Repo: f.repo, Raw: f.raw, Now: time.Date(2026, 1, 1, 1, 0, 0, 0, local), Coupling: DefaultCouplingOptions()}).Build()
	require.NoError(t, err)
	assert.Equal(t, time.UTC, r.GeneratedAt.Location())
	assert.Equal(t, 0, r.GeneratedAt.Hour())
}

func TestBuildFull(t *testing.T) {
	f := newFixture(t)
	f.rawFile(t, "head", "abc123\n")
	f.rawFile(t, "errors", "\n  gocognit broke  \n\n")
	f.repoFile(t, "main.go", "package main\n")
	f.repoFile(t, "pkg/p.go", "package pkg\n")
	f.repoFile(t, "pkg/p_test.go", "package pkg\n")
	f.repoFile(t, "sub/go.mod", "module sub\n")
	f.repoFile(t, "sub/s.go", "package sub\n")
	f.repoFile(t, "quality_baseline/coverage.txt", "# header\n\n./pkg 91.5\n. 40.0\ntotal 70.0\n")
	f.repoFile(t, "mutation_baseline/score.txt", "# header\n\n./pkg 60.0\ntotal 60.0\n")
	f.repoFile(t, "sub/quality_baseline/coverage.txt", "# header\n\n. 10.0\ntotal 10.0\n")

	f.rawFile(t, "modules/1/dir", ".\n")
	f.rawFile(t, "modules/1/deadcode.json", `[{"Path":"m/pkg","Funcs":[{"Name":"old","Position":{"File":"/dead.go","Line":1}}]}]`)
	f.rawFile(t, "modules/1/dupl.txt", "found 2 clones:\n  pkg/p.go:1,5\n  main.go:1,9\n")
	f.rawFile(t, "modules/1/gocognit.json", `[{"PkgName":"pkg","FuncName":"A","Complexity":7,"Pos":{"Filename":"pkg/p.go","Line":3}},{"PkgName":"main","FuncName":"main","Complexity":2,"Pos":{"Filename":"main.go","Line":3}}]`)
	f.rawFile(t, "modules/1/coverage.updated", "2026-01-02\n")
	f.rawFile(t, "modules/2/dir", "sub")
	f.rawFile(t, "modules/2/gocognit.json", `[{"PkgName":"sub","FuncName":"S","Complexity":4,"Pos":{"Filename":"s.go","Line":1}}]`)
	f.rawFile(t, "modules/2/staticcheck.json", `{"code":"U1000","location":{"file":"s.go","line":1},"message":"func S is unused"}`+"\n")

	f.rawFile(t, "extra/1.name", "mycheck\n")
	f.rawFile(t, "extra/1.json", `{"tool":"mycheck","findings":[{"kind":"complexity","file":"main.go","line":1,"symbol":"X","score":10},{"kind":"other","file":"main.go","message":"hm"}]}`)

	f.rawFile(t, "git.log", "@@@h1\ta@x\n3\t1\tpkg/p.go\n1\t0\tmain.go\n1\t0\tgone.go\n1\t0\tsub/s.go\n"+
		"@@@h2\tb@x\n3\t1\tpkg/p.go\n1\t0\tmain.go\n"+
		"@@@h3\tb@x\n1\t0\tpkg/p.go\n1\t0\tmain.go\n")

	r := f.build(t)
	assert.Equal(t, "abc123", r.Head)
	assert.Equal(t, []string{"gocognit broke"}, r.Errors)

	assert.Equal(t, []*TestSource{
		{Kind: "coverage", File: "quality_baseline/coverage.txt", Updated: "2026-01-02"},
		{Kind: "mutation", File: "mutation_baseline/score.txt", Updated: "unknown"},
		{Kind: "coverage", File: "sub/quality_baseline/coverage.txt", Updated: "unknown"},
	}, r.TestSources)

	assert.Equal(t, []*PackageScore{
		{Module: ".", Package: ".", Coverage: f64(40)},
		{Module: ".", Package: "./pkg", Coverage: f64(91.5), Mutation: f64(60)},
		{Module: "sub", Package: ".", Coverage: f64(10)},
	}, r.TestStrength)

	require.Len(t, r.DeadCode, 2)
	assert.Equal(t, "/dead.go", r.DeadCode[0].File)
	assert.Equal(t, "sub/s.go", r.DeadCode[1].File)

	require.Len(t, r.Duplication, 1)
	assert.Equal(t, 9, r.Duplication[0].Lines)
	assert.Equal(t, "main.go", r.Duplication[0].Clones[0].File, "clones are sorted")

	require.Len(t, r.Complexity, 4)
	assert.Equal(t, 10, r.Complexity[0].Complexity)
	assert.Equal(t, "sub/s.go", r.Complexity[2].File)

	require.Len(t, r.Other, 1)

	assert.Equal(t, []*FileChurn{
		{File: "pkg/p.go", Commits: 3, LinesAdded: 7, LinesDeleted: 2, Authors: 2},
		{File: "main.go", Commits: 3, LinesAdded: 3, Authors: 2},
		{File: "sub/s.go", Commits: 1, LinesAdded: 1, Authors: 1},
	}, r.Churn, "gone.go is dropped")

	// main.go: 3 commits x (2 + 10); pkg/p.go: 3 x 7; sub/s.go: 1 x 4.
	assert.Equal(t, []*Hotspot{
		{File: "main.go", Commits: 3, Complexity: 12, Score: 36},
		{File: "pkg/p.go", Commits: 3, Complexity: 7, Score: 21},
		{File: "sub/s.go", Commits: 1, Complexity: 4, Score: 4},
	}, r.Hotspots)

	// main.go is in package "." at 40, pkg is 60 (mutation), sub has 10.
	require.Len(t, r.WeakTests, 3)
	assert.Equal(t, []string{"main.go", "pkg/p.go", "sub/s.go"}, []string{r.WeakTests[0].File, r.WeakTests[1].File, r.WeakTests[2].File})
	assert.InDelta(t, 1.8, r.WeakTests[0].Score, 1e-9)
	assert.InDelta(t, 1.2, r.WeakTests[1].Score, 1e-9)
	assert.Equal(t, "./pkg", r.WeakTests[1].Package)
	assert.Equal(t, "sub", r.WeakTests[2].Module)
	assert.Equal(t, ".", r.WeakTests[2].Package)

	require.Len(t, r.Coupling, 1)
	assert.Equal(t, "main.go", r.Coupling[0].A)
	assert.Equal(t, "pkg/p.go", r.Coupling[0].B)
}

func TestBuildCoupling(t *testing.T) {
	f := newFixture(t)
	f.repoFile(t, "a.go", "")
	f.repoFile(t, "b.go", "")
	var log string
	for range 3 {
		log += "@@@h\tx\n1\t0\ta.go\n1\t0\tb.go\n"
	}
	f.rawFile(t, "git.log", log)
	r := f.build(t)
	assert.Equal(t, []*Coupling{{A: "a.go", B: "b.go", SharedCommits: 3, Degree: 1}}, r.Coupling)
}

func TestBuildChurnIgnoresDirectoriesAndMissing(t *testing.T) {
	f := newFixture(t)
	require.NoError(t, os.MkdirAll(filepath.Join(f.repo, "dir"), 0o750))
	f.repoFile(t, "real.go", "")
	f.rawFile(t, "git.log", "@@@h\tx\n1\t0\tdir\n1\t0\treal.go\n1\t0\tmissing.go\n")
	r := f.build(t)
	require.Len(t, r.Churn, 1)
	assert.Equal(t, "real.go", r.Churn[0].File)
}

func TestBuildParseFailuresLandInErrors(t *testing.T) {
	f := newFixture(t)
	f.rawFile(t, "modules/1/dir", "sub")
	f.rawFile(t, "modules/1/deadcode.json", "{")
	f.rawFile(t, "modules/1/staticcheck.json", `{"code":"compile","location":{"file":"x.go","line":1},"message":"bad"}`)
	f.rawFile(t, "modules/1/dupl.txt", "  a.go:1,2\n")
	f.rawFile(t, "modules/1/gocognit.json", "nope")
	f.rawFile(t, "git.log", "garbage\n")
	f.rawFile(t, "extra/1.name", "mycheck")
	f.rawFile(t, "extra/1.json", `{"tool":"t","findings":[{"kind":"bogus","file":"a.go"}]}`)
	f.repoFile(t, "sub/quality_baseline/coverage.txt", "not a baseline\n")

	r := f.build(t)
	assert.Len(t, r.Errors, 7)
	for _, want := range []string{"deadcode output", "staticcheck: sub/x.go", "dupl output", "gocognit output", "git log line 1", "mycheck: ", "quality_baseline/coverage.txt"} {
		assert.Contains(t, joined(r.Errors), want)
	}
	assert.Empty(t, r.DeadCode)
	assert.Empty(t, r.Churn)
	assert.Empty(t, r.TestSources, "an unreadable baseline is not a source")
}

func joined(ss []string) string {
	out := ""
	for _, s := range ss {
		out += s + "\n"
	}
	return out
}

func TestBuildModulesInNumericOrder(t *testing.T) {
	f := newFixture(t)
	for _, n := range []string{"2", "10", "1"} {
		f.rawFile(t, "modules/"+n+"/dir", "m"+n)
		f.rawFile(t, "modules/"+n+"/gocognit.json", `[{"FuncName":"f","Complexity":`+n+`,"Pos":{"Filename":"x.go","Line":1}}]`)
	}
	r := f.build(t)
	require.Len(t, r.Complexity, 3)
	// Complexity ranks descending, so the order shows in the files only
	// through the modules each came from.
	assert.Equal(t, []string{"m10/x.go", "m2/x.go", "m1/x.go"}, []string{r.Complexity[0].File, r.Complexity[1].File, r.Complexity[2].File})
}

func TestBuildExtraNameWithoutJSONIsIgnored(t *testing.T) {
	f := newFixture(t)
	f.rawFile(t, "extra/1.name", "only a name")
	r := f.build(t)
	assert.Empty(t, r.Errors)
}

func TestBuildFailsWhenRawIsUnreadable(t *testing.T) {
	f := newFixture(t)
	// head is a directory, so reading it is not "missing".
	require.NoError(t, os.MkdirAll(filepath.Join(f.raw, "head"), 0o750))
	_, err := (&Builder{Repo: f.repo, Raw: f.raw, Coupling: DefaultCouplingOptions()}).Build()
	require.Error(t, err)

	f = newFixture(t)
	f.rawFile(t, "modules", "a file, not a directory")
	_, err = (&Builder{Repo: f.repo, Raw: f.raw, Coupling: DefaultCouplingOptions()}).Build()
	require.Error(t, err)

	f = newFixture(t)
	f.rawFile(t, "extra", "a file, not a directory")
	_, err = (&Builder{Repo: f.repo, Raw: f.raw, Coupling: DefaultCouplingOptions()}).Build()
	require.Error(t, err)
}

func TestBuildRecordsUnopenableToolFile(t *testing.T) {
	f := newFixture(t)
	f.rawFile(t, "modules/1/dir", ".")
	require.NoError(t, os.MkdirAll(filepath.Join(f.raw, "modules", "1", "dupl.txt"), 0o750))
	require.NoError(t, os.MkdirAll(filepath.Join(f.raw, "git.log"), 0o750))
	r := f.build(t)
	assert.NotEmpty(t, r.Errors)
}
