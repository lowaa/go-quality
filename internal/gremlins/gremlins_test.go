package gremlins

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lowaa/go-quality/internal/ratchet"
)

func mut(typ, status string, line, col int) string {
	return `{"type":"` + typ + `","status":"` + status + `","line":` + itoa(line) + `,"column":` + itoa(col) + `}`
}

func itoa(n int) string {
	return strconv.Itoa(n)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func TestLoadScoresAndSurvivors(t *testing.T) {
	mod := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(mod, "internal", "x"), 0o750))
	root := filepath.Join(mod, "root.json")
	writeFile(t, root, `{"schema_version":1,"files":[{"file_name":"fsm.go","mutations":[`+
		mut("CONDITIONALS_BOUNDARY", "KILLED", 12, 7)+","+
		mut("CONDITIONALS_NEGATION", "TIMED OUT", 13, 1)+","+
		mut("ARITHMETIC_BASE", "LIVED", 20, 3)+","+
		mut("ARITHMETIC_BASE", "NOT COVERED", 30, 3)+","+
		mut("ARITHMETIC_BASE", "NOT VIABLE", 31, 3)+`]}]}`)
	sub := filepath.Join(mod, "sub.json")
	writeFile(t, sub, `{"schema_version":1,"files":[{"file_name":"a.go","mutations":[`+mut("X", "LIVED", 2, 4)+`]},{"file_name":"b.go","mutations":[`+mut("Y", "KILLED", 1, 1)+`]}]}`)
	empty := filepath.Join(mod, "empty.json")
	writeFile(t, empty, `{"schema_version":1,"files":[{"file_name":"c.go","mutations":[`+mut("X", "NOT COVERED", 2, 4)+`]}]}`)

	l := &Loader{ModuleDir: mod}
	res, err := l.Load([]*Spec{{"internal/x", sub}, {".", root}, {"./", empty}})
	require.NoError(t, err)

	scores := res.Scores()
	assert.InDelta(t, 66.667, scores.Packages["."], 0.001, "(killed+timeout)/(killed+lived+timeout)")
	assert.InDelta(t, 50, scores.Packages["./internal/x"], 0.001)
	assert.Equal(t, 2, res.Packages["."].Counts.NotCovered, "reports for one package merge")

	var got []string
	for _, s := range res.Survivors() {
		got = append(got, s.String())
	}
	assert.Equal(t, []string{"fsm.go:20:3 ARITHMETIC_BASE", "internal/x/a.go:2:4 X"}, got)
}

func TestStatusesWithoutVerdictAreNotScored(t *testing.T) {
	mod := t.TempDir()
	r := filepath.Join(mod, "r.json")
	writeFile(t, r, `{"schema_version":1,"files":[{"file_name":"c.go","mutations":[`+
		mut("X", "KILLED", 1, 1)+","+mut("X", "RUN TIMED OUT", 2, 1)+","+mut("X", "LIVED", 3, 1)+","+
		mut("X", "ERRORED", 4, 1)+","+mut("X", "FLAKY", 5, 1)+","+mut("X", "SKIPPED", 6, 1)+","+
		mut("X", "NOT VIABLE", 7, 1)+","+mut("X", "NOT COVERED", 8, 1)+","+mut("X", "TIMED OUT", 9, 1)+`]}]}`)
	require.NoError(t, os.MkdirAll(filepath.Join(mod, "clean"), 0o750))
	clean := filepath.Join(mod, "clean.json")
	writeFile(t, clean, `{"schema_version":1,"files":[{"file_name":"c.go","mutations":[`+mut("X", "KILLED", 1, 1)+`]}]}`)
	res, err := (&Loader{ModuleDir: mod}).Load([]*Spec{{".", r}, {"./clean", clean}})
	require.NoError(t, err)

	assert.InDelta(t, 75, res.Scores().Packages["."], 0.001, "RUN TIMED OUT is caught; ERRORED, FLAKY, SKIPPED are left out")
	assert.Equal(t, Counts{Killed: 1, TimedOut: 1, RunTimedOut: 1, Lived: 1, Errored: 1, Flaky: 1, Skipped: 1, NotViable: 1, NotCovered: 1}, res.Packages["."].Counts)
	assert.Equal(t, map[string]int{".": 1}, res.Errored())
}

func overMemory(line int) string {
	return `{"type":"X","status":"ERRORED","reason":"memory_limit","line":` + itoa(line) + `,"column":1}`
}

func loadMutants(t *testing.T, muts ...string) *Results {
	t.Helper()
	mod := t.TempDir()
	r := filepath.Join(mod, "r.json")
	writeFile(t, r, `{"schema_version":1,"files":[{"file_name":"c.go","mutations":[`+strings.Join(muts, ",")+`]}]}`)
	res, err := (&Loader{ModuleDir: mod}).Load([]*Spec{{".", r}})
	require.NoError(t, err)
	return res
}

func TestOverTheMemoryLimitIsCaught(t *testing.T) {
	res := loadMutants(t, mut("X", "KILLED", 1, 1), mut("X", "LIVED", 2, 1), overMemory(3), mut("X", "ERRORED", 4, 1),
		`{"type":"X","status":"ERRORED","reason":"signal","line":5,"column":1}`)

	assert.Equal(t, Counts{Killed: 1, Lived: 1, OverMemory: 1, Errored: 2}, res.Packages["."].Counts)
	assert.InDelta(t, 66.667, res.Scores().Packages["."], 0.001, "(killed+over memory)/(those+lived)")
	assert.Equal(t, map[string]int{".": 1}, res.OverMemory())
	assert.Equal(t, map[string]int{".": 2}, res.Errored(), "any other reason is no verdict")
	assert.Empty(t, loadMutants(t, mut("X", "KILLED", 1, 1)).OverMemory())
}

func TestCheckMemoryLimit(t *testing.T) {
	killed, lived, timedOut := mut("X", "KILLED", 1, 1), mut("X", "LIVED", 2, 1), mut("X", "TIMED OUT", 3, 1)
	notCovered := mut("X", "NOT COVERED", 4, 1)
	tests := map[string]struct {
		muts []string
		low  string
	}{
		"none over":                   {[]string{killed}, ""},
		"nothing decided":             {[]string{notCovered}, ""},
		"half over":                   {[]string{overMemory(5), killed}, ""},
		"half over, others count too": {[]string{overMemory(5), overMemory(6), lived, timedOut}, ""},
		"every one over":              {[]string{overMemory(5)}, ". (1 of 1)"},
		"most over":                   {[]string{overMemory(5), overMemory(6), killed}, ". (2 of 3)"},
		"undecided don't dilute":      {[]string{overMemory(5), notCovered, notCovered}, ". (1 of 1)"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			err := loadMutants(t, tt.muts...).CheckMemoryLimit()
			if tt.low == "" {
				assert.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, "went over the memory limit in "+tt.low+",")
			assert.ErrorContains(t, err, "raise MUTATION_TEST_MEMORY")
		})
	}
}

func TestCheckMemoryLimitNamesEachPackageInOrder(t *testing.T) {
	over := &Package{Counts: Counts{OverMemory: 2}}
	res := &Results{Packages: map[string]*Package{"./c": over, "./a": over, "./b": {Counts: Counts{Killed: 1}}}}
	assert.ErrorContains(t, res.CheckMemoryLimit(), "in ./a (2 of 2), ./c (2 of 2),")
}

func TestNotViableIsNotScored(t *testing.T) {
	mod := t.TempDir()
	r := filepath.Join(mod, "r.json")
	writeFile(t, r, `{"schema_version":1,"files":[{"file_name":"c.go","mutations":[`+
		mut("X", "KILLED", 1, 1)+","+mut("X", "NOT VIABLE", 2, 1)+","+mut("X", "NOT VIABLE", 3, 1)+`]}]}`)
	res, err := (&Loader{ModuleDir: mod}).Load([]*Spec{{".", r}})
	require.NoError(t, err)
	assert.InDelta(t, 100, res.Scores().Packages["."], 0.001)

	onlyNotViable := filepath.Join(mod, "nv.json")
	writeFile(t, onlyNotViable, `{"schema_version":1,"files":[{"file_name":"c.go","mutations":[`+mut("X", "NOT VIABLE", 1, 1)+`]}]}`)
	res, err = (&Loader{ModuleDir: mod}).Load([]*Spec{{".", onlyNotViable}})
	require.NoError(t, err)
	assert.Empty(t, res.Scores().Packages)
}

func TestAbsentPolicy(t *testing.T) {
	mod := t.TempDir()
	writeFile(t, filepath.Join(mod, "run", "r.go"), "package r\n")
	writeFile(t, filepath.Join(mod, "kept", "k.go"), "package k\n")
	writeFile(t, filepath.Join(mod, "testsonly", "a_test.go"), "package a\n")
	rep := filepath.Join(mod, "r.json")
	writeFile(t, rep, `{"schema_version":1,"files":[{"file_name":"r.go","mutations":[`+mut("X", "NOT COVERED", 1, 1)+`]}]}`)
	res, err := (&Loader{ModuleDir: mod}).Load([]*Spec{{"./run", rep}})
	require.NoError(t, err)

	policy := res.AbsentPolicy(mod)
	assert.Equal(t, ratchet.AbsentRegression, policy("./run"), "run but nothing decided")
	assert.Equal(t, ratchet.AbsentIgnore, policy("./kept"), "not run, source remains")
	assert.Equal(t, ratchet.AbsentStale, policy("./deleted"))
	assert.Equal(t, ratchet.AbsentStale, policy("./testsonly"))
}

func TestUnscoredPackage(t *testing.T) {
	mod := t.TempDir()
	r := filepath.Join(mod, "r.json")
	writeFile(t, r, `{"schema_version":1,"files":[{"file_name":"c.go","mutations":[`+mut("X", "NOT COVERED", 2, 4)+`]}]}`)
	res, err := (&Loader{ModuleDir: mod}).Load([]*Spec{{".", r}})
	require.NoError(t, err)
	assert.Empty(t, res.Scores().Packages)
	assert.Equal(t, []string{"."}, res.Unscored())
}

func TestLoadErrors(t *testing.T) {
	mod := t.TempDir()
	good := filepath.Join(mod, "good.json")
	files := `"files":[{"file_name":"a.go","mutations":[` + mut("X", "KILLED", 1, 1) + `]}]}`
	writeFile(t, good, `{"schema_version":1,`+files)
	bad := filepath.Join(mod, "bad.json")
	writeFile(t, bad, `{nope`)
	status := filepath.Join(mod, "status.json")
	writeFile(t, status, `{"schema_version":1,"files":[{"file_name":"a.go","mutations":[`+mut("X", "WAT", 1, 1)+`]}]}`)
	runnable := filepath.Join(mod, "runnable.json")
	writeFile(t, runnable, `{"schema_version":1,"files":[{"file_name":"a.go","mutations":[`+mut("X", "RUNNABLE", 1, 1)+`]}]}`)
	noSchema := filepath.Join(mod, "v06.json")
	writeFile(t, noSchema, "{"+files)
	none := filepath.Join(mod, "none.json")
	writeFile(t, none, `{"schema_version":1,"files":[{"file_name":"a.go","mutations":[]}]}`)
	newSchema := filepath.Join(mod, "v2.json")
	writeFile(t, newSchema, `{"schema_version":2,`+files)
	_, err := (&Loader{ModuleDir: mod}).Load([]*Spec{{".", none}})
	assert.ErrorContains(t, err, "gremlins found nothing to mutate in .; take it out of packages.txt")

	tests := map[string]*Spec{
		"runnable":       {".", runnable},
		"no mutants":     {".", none},
		"no schema":      {".", noSchema},
		"newer schema":   {".", newSchema},
		"outside":        {"../other", good},
		"missing dir":    {"./nope", good},
		"bad json":       {".", bad},
		"missing file":   {".", filepath.Join(mod, "absent.json")},
		"unknown status": {".", status},
	}
	for name, s := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := (&Loader{ModuleDir: mod}).Load([]*Spec{s})
			assert.Error(t, err)
		})
	}
}

func TestPackageOutsideModule(t *testing.T) {
	mod := filepath.Join(t.TempDir(), "mod")
	sibling := filepath.Join(filepath.Dir(mod), "sibling")
	require.NoError(t, os.MkdirAll(mod, 0o750))
	require.NoError(t, os.MkdirAll(sibling, 0o750))
	// All exist, so only the outside check can refuse them.
	for _, pkg := range []string{"..", "../sibling", "/"} {
		t.Run(pkg, func(t *testing.T) {
			_, err := (&Loader{ModuleDir: mod}).Load([]*Spec{{pkg, "unread.json"}})
			assert.ErrorContains(t, err, "is outside the module")
		})
	}
}

func TestParseSpec(t *testing.T) {
	s, err := ParseSpec("./internal/x=/tmp/a=b.json")
	require.NoError(t, err)
	assert.Equal(t, &Spec{"./internal/x", "/tmp/a=b.json"}, s)
	for _, in := range []string{"nope", "=x", "x="} {
		_, err := ParseSpec(in)
		assert.Error(t, err, in)
	}
}
