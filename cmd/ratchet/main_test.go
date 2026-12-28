package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const modPath = "example.com/m"

type env struct {
	dir      string
	baseline string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{dir: t.TempDir()}
	e.baseline = filepath.Join(e.dir, "baseline.txt")
	e.write(t, "go.mod", "module "+modPath+"\n\ngo 1.22\n")
	e.write(t, "a.go", "package m\n")
	e.write(t, "b/b.go", "package b\n")
	return e
}

func (e *env) write(t *testing.T, rel, content string) string {
	t.Helper()
	p := filepath.Join(e.dir, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
	require.NoError(t, os.WriteFile(p, []byte(content), 0o600))
	return p
}

func (e *env) profile(t *testing.T, aCovered, bCovered int) string {
	return e.write(t, "cover.out", "mode: set\n"+
		modPath+"/a.go:1.1,2.2 10 "+strconv.Itoa(aCovered)+"\n"+
		modPath+"/b/b.go:1.1,2.2 10 "+strconv.Itoa(bCovered)+"\n")
}

func (e *env) exec(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func (e *env) cov(mode, profile string) (int, string, string) {
	return e.exec("coverage", "--module", e.dir, "--baseline", e.baseline, "--mode", mode, "--profile", profile)
}

func (e *env) read(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(e.baseline)
	require.NoError(t, err)
	return string(data)
}

func TestCoverageRebaselineThenCheck(t *testing.T) {
	e := newEnv(t)
	code, _, _ := e.cov("rebaseline", e.profile(t, 1, 0))
	require.Equal(t, 0, code)
	body := e.read(t)
	assert.Contains(t, body, "# Per-package statement coverage")
	assert.Contains(t, body, ". 100.0\n./b 0.0\ntotal 50.0\n")

	code, out, _ := e.cov("check", e.profile(t, 1, 0))
	assert.Equal(t, 0, code)
	assert.Contains(t, out, "ok")
}

func TestCoverageCheckRegressionExit1(t *testing.T) {
	e := newEnv(t)
	e.write(t, "baseline.txt", "# keep\n. 100.0\n./b 100.0\ntotal 100.0\n")
	code, out, _ := e.cov("check", e.profile(t, 1, 0))
	assert.Equal(t, 1, code)
	assert.Regexp(t, `\./b\s+100\.0\s+0\.0\s+REGRESSED`, out)
	assert.Equal(t, "# keep\n. 100.0\n./b 100.0\ntotal 100.0\n", e.read(t), "check writes nothing")
}

func TestCoveragePruneTightens(t *testing.T) {
	e := newEnv(t)
	e.write(t, "baseline.txt", "# keep\n. 50.0\n./b 100.0\n./gone 90.0\n")
	e.write(t, "b/b.go", "package b\n")
	code, _, _ := e.cov("prune", e.profile(t, 1, 1))
	require.Equal(t, 0, code)
	assert.Equal(t, "# keep\n\n. 100.0\n./b 100.0\ntotal 100.0\n", e.read(t))
}

func TestCoveragePruneRegressionWritesNothing(t *testing.T) {
	e := newEnv(t)
	orig := ". 50.0\n./b 100.0\n"
	e.write(t, "baseline.txt", orig)
	code, _, _ := e.cov("prune", e.profile(t, 1, 0))
	assert.Equal(t, 1, code)
	assert.Equal(t, orig, e.read(t))
}

func TestCoverageNewPackageUnderFloor(t *testing.T) {
	e := newEnv(t)
	e.write(t, "baseline.txt", ". 100.0\n")
	code, out, _ := e.cov("check", e.profile(t, 1, 0))
	assert.Equal(t, 1, code)
	assert.Contains(t, out, "NEW (under floor)")
}

func TestCoverageUsageAndMeasureErrorsExit2(t *testing.T) {
	e := newEnv(t)
	p := e.profile(t, 1, 1)
	tests := map[string][]string{
		"no command":         {},
		"unknown command":    {"nope"},
		"bad flag":           {"coverage", "--wat"},
		"no mode":            {"coverage", "--module", e.dir, "--baseline", e.baseline, "--profile", p},
		"bad mode":           {"coverage", "--module", e.dir, "--baseline", e.baseline, "--mode", "x", "--profile", p},
		"no profile":         {"coverage", "--module", e.dir, "--baseline", e.baseline, "--mode", "check"},
		"unreadable profile": {"coverage", "--module", e.dir, "--baseline", e.baseline, "--mode", "check", "--profile", filepath.Join(e.dir, "absent")},
	}
	for name, args := range tests {
		t.Run(name, func(t *testing.T) {
			code, _, errOut := e.exec(args...)
			assert.Equal(t, 2, code)
			assert.NotEmpty(t, errOut)
		})
	}
}

func TestModuleAndBaselineAreEachRequired(t *testing.T) {
	e := newEnv(t)
	p := e.profile(t, 1, 1)
	for name, args := range map[string][]string{
		"no module":   {"coverage", "--baseline", e.baseline, "--mode", "rebaseline", "--profile", p},
		"no baseline": {"coverage", "--module", e.dir, "--mode", "rebaseline", "--profile", p},
	} {
		t.Run(name, func(t *testing.T) {
			code, _, errOut := e.exec(args...)
			assert.Equal(t, 2, code)
			assert.Contains(t, errOut, "--module and --baseline are required")
		})
	}
}

func TestMissingBaselineExit2(t *testing.T) {
	e := newEnv(t)
	for _, mode := range []string{"check", "prune"} {
		code, _, errOut := e.cov(mode, e.profile(t, 1, 1))
		assert.Equal(t, 2, code, mode)
		assert.Contains(t, errOut, "--mode rebaseline")
	}
}

func (e *env) report(t *testing.T, name string, muts ...string) string {
	return e.write(t, name, `{"schema_version":1,"files":[{"file_name":"f.go","mutations":[`+strings.Join(muts, ",")+`]}]}`)
}

func mut(status string, line int) string {
	return `{"type":"T","status":"` + status + `","line":` + strconv.Itoa(line) + `,"column":2}`
}

func (e *env) mutate(mode string, reports ...string) (int, string, string) {
	args := []string{"mutation", "--module", e.dir, "--baseline", e.baseline, "--mode", mode}
	for _, r := range reports {
		args = append(args, "--report", r)
	}
	return e.exec(args...)
}

func TestMutationFlow(t *testing.T) {
	e := newEnv(t)
	e.write(t, "baseline.txt", "# m\n./b 100.0\n./other 70.0\n")
	rootRep := e.report(t, "root.json", mut("KILLED", 1), mut("KILLED", 2), mut("LIVED", 3), mut("KILLED", 4))
	bRep := e.report(t, "b.json", mut("KILLED", 1), mut("LIVED", 5))

	code, out, _ := e.mutate("check", ".="+rootRep, "./b="+bRep)
	assert.Equal(t, 1, code, "b fell 50 points")
	assert.Contains(t, out, "Survivors")
	assert.Contains(t, out, "f.go:3:2 T")
	assert.Contains(t, out, "b/f.go:5:2 T")
	assert.NotContains(t, out, "none")
	assert.NotContains(t, out, "total")

	code, _, _ = e.mutate("rebaseline", "./b="+bRep)
	require.Equal(t, 0, code)
	assert.Equal(t, "# m\n\n./b 50.0\n./other 70.0\n", e.read(t), "un-run entries kept")

	code, out, _ = e.mutate("check", "./b="+bRep, ".="+rootRep)
	assert.Equal(t, 1, code, "new root package is 75, under the floor")
	assert.Contains(t, out, "NEW (under floor)")
}

func TestMutationListsErrored(t *testing.T) {
	e := newEnv(t)
	e.write(t, "baseline.txt", "./b 100.0\n")
	rep := e.report(t, "b.json", mut("KILLED", 1), mut("ERRORED", 2), mut("ERRORED", 3))

	code, out, _ := e.mutate("check", "./b="+rep)
	assert.Equal(t, 0, code)
	assert.Contains(t, out, "./b: 2 mutants ERRORED, left out of the score\n")
	assert.Contains(t, out, "Survivors\n  none\n")
}

func overMemory(line int) string {
	return strings.Replace(mut("ERRORED", line), `"line"`, `"reason":"memory_limit","line"`, 1)
}

func TestMutationListsOverMemory(t *testing.T) {
	e := newEnv(t)
	e.write(t, "baseline.txt", "./b 100.0\n")
	rep := e.report(t, "b.json", mut("KILLED", 1), overMemory(2))

	code, out, _ := e.mutate("check", "./b="+rep)
	assert.Equal(t, 0, code)
	assert.Contains(t, out, "./b: 1 mutants went over the memory limit (MUTATION_TEST_MEMORY), counted as caught\n")
	assert.NotContains(t, out, "ERRORED")
}

func TestMutationMemoryLimitTooLowExits2AndWritesNothing(t *testing.T) {
	e := newEnv(t)
	orig := "./b 50.0\n"
	e.write(t, "baseline.txt", orig)
	rep := e.report(t, "b.json", mut("KILLED", 1), overMemory(2), overMemory(3))
	for _, mode := range []string{"check", "prune", "rebaseline"} {
		code, _, errOut := e.mutate(mode, "./b="+rep)
		assert.Equal(t, 2, code, mode)
		assert.Contains(t, errOut, "raise MUTATION_TEST_MEMORY", mode)
		assert.Equal(t, orig, e.read(t), mode)
	}
}

func TestMutationErrorsExit2(t *testing.T) {
	e := newEnv(t)
	e.write(t, "baseline.txt", "./b 100.0\n")
	bad := e.write(t, "bad.json", "{")
	good := e.report(t, "good.json", mut("KILLED", 1))
	v06 := e.write(t, "v06.json", `{"files":[{"file_name":"f.go","mutations":[`+mut("KILLED", 1)+`]}]}`)
	for name, reports := range map[string][]string{
		"bad json":        {"./b=" + bad},
		"no schema":       {"./b=" + v06},
		"outside module":  {"../x=" + good},
		"malformed":       {"nopath"},
		"no reports":      {},
		"missing package": {"./nope=" + good},
	} {
		t.Run(name, func(t *testing.T) {
			code, _, errOut := e.mutate("check", reports...)
			assert.Equal(t, 2, code)
			assert.NotEmpty(t, errOut)
		})
	}
}

func TestCheckImprovementWritesNothing(t *testing.T) {
	e := newEnv(t)
	orig := "# keep\n. 50.0\n./b 50.0\ntotal 50.0\n"
	e.write(t, "baseline.txt", orig)
	code, out, _ := e.cov("check", e.profile(t, 1, 1))
	assert.Equal(t, 0, code)
	assert.Contains(t, out, "improved")
	assert.Equal(t, orig, e.read(t))
}

func TestCoverageStaleTotalPruned(t *testing.T) {
	e := newEnv(t)
	e.write(t, "baseline.txt", "# keep\n./gone 90.0\ntotal 90.0\n")
	empty := e.write(t, "empty.out", "mode: set\n")
	code, out, _ := e.cov("prune", empty)
	require.Equal(t, 0, code)
	assert.Regexp(t, `total\s+90\.0\s+-\s+stale`, out)
	assert.Equal(t, "# keep\n\n", e.read(t))
}

func TestMutationUndecidedBaselinePackage(t *testing.T) {
	e := newEnv(t)
	orig := "./b 95.0\n"
	e.write(t, "baseline.txt", orig)
	notCovered := e.report(t, "nc.json", mut("NOT COVERED", 1), mut("NOT VIABLE", 2))

	code, out, _ := e.mutate("check", "./b="+notCovered)
	assert.Equal(t, 1, code, "a run package with nothing decided is a regression")
	assert.Regexp(t, `\./b\s+95\.0\s+-\s+REGRESSED`, out)

	e.write(t, "baseline.txt", orig+"./gone 90.0\n./kept 90.0\n")
	e.write(t, "kept/k.go", "package k\n")
	killed := e.report(t, "k.json", mut("KILLED", 1))
	code, out, _ = e.mutate("prune", ".="+killed, "./b="+e.report(t, "ok.json", mut("KILLED", 1)))
	assert.Equal(t, 0, code, "unrun with source is ignored, unrun without source is stale")
	assert.Regexp(t, `\./gone\s+90\.0\s+-\s+stale`, out)
	assert.NotRegexp(t, `\./kept\s`, out)
	assert.Equal(t, ". 100.0\n./b 100.0\n./kept 90.0\n", e.read(t))
}

func TestCoverageNewPackageNamedAndOptInFails(t *testing.T) {
	e := newEnv(t)
	e.write(t, "baseline.txt", ". 100.0\ntotal 100.0\n")
	prof := e.profile(t, 1, 1)

	code, out, _ := e.cov("check", prof)
	assert.Equal(t, 0, code, "new is a warning by default")
	assert.Regexp(t, `\./b\s+-\s+100\.0\s+NEW\n`, out)
	assert.Contains(t, out, "prune records them: ./b\n")
	assert.NotContains(t, out, "FAIL")

	code, out, _ = e.exec("coverage", "--module", e.dir, "--baseline", e.baseline, "--mode", "check", "--new", "fail", "--profile", prof)
	assert.Equal(t, 1, code)
	assert.Contains(t, out, "prune records them: ./b\n")
	assert.Contains(t, out, "FAIL: --new fail")

	code, _, _ = e.exec("coverage", "--module", e.dir, "--baseline", e.baseline, "--mode", "prune", "--new", "fail", "--profile", prof)
	require.Equal(t, 0, code, "a prune is how a new package gets its entry")
	assert.Equal(t, ". 100.0\n./b 100.0\ntotal 100.0\n", e.read(t))

	code, out, _ = e.exec("coverage", "--module", e.dir, "--baseline", e.baseline, "--mode", "check", "--new", "fail", "--profile", prof)
	assert.Equal(t, 0, code)
	assert.NotContains(t, out, "No baseline entry")
}

func TestNewFailHintOnlyWhenNewPackageFailsTheRun(t *testing.T) {
	for name, tc := range map[string]struct{ policy, baseline string }{
		"new fails, but every package has an entry": {"fail", ". 100.0\n./b 100.0\ntotal 50.0\n"},
		"a new package, but new only warns":         {"warn", "./b 100.0\ntotal 50.0\n"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.write(t, "baseline.txt", tc.baseline)
			code, out, _ := e.exec("coverage", "--module", e.dir, "--baseline", e.baseline, "--mode", "check", "--new", tc.policy, "--profile", e.profile(t, 1, 0))
			assert.Equal(t, 1, code)
			assert.Regexp(t, `\./b\s+100\.0\s+0\.0\s+REGRESSED`, out)
			assert.Contains(t, out, "FAIL: regression")
			assert.NotContains(t, out, "--new fail")
		})
	}
}

func TestMutationNewPackageNamedAndOptInFails(t *testing.T) {
	e := newEnv(t)
	e.write(t, "baseline.txt", "./b 50.0\n")
	rootRep := e.report(t, "root.json", mut("KILLED", 1))
	bRep := e.report(t, "b.json", mut("KILLED", 1), mut("LIVED", 5))

	code, out, _ := e.mutate("check", ".="+rootRep, "./b="+bRep)
	assert.Equal(t, 0, code)
	assert.Contains(t, out, "prune records them: .\n")

	args := []string{"mutation", "--module", e.dir, "--baseline", e.baseline, "--mode", "check", "--new", "fail", "--report", ".=" + rootRep, "--report", "./b=" + bRep}
	code, out, _ = e.exec(args...)
	assert.Equal(t, 1, code)
	assert.Contains(t, out, "FAIL: --new fail")
}

func TestNewPolicyValidated(t *testing.T) {
	e := newEnv(t)
	e.write(t, "baseline.txt", ". 100.0\n")
	code, _, errOut := e.exec("coverage", "--module", e.dir, "--baseline", e.baseline, "--mode", "check", "--new", "yes", "--profile", e.profile(t, 1, 1))
	assert.Equal(t, 2, code)
	assert.Contains(t, errOut, `--new must be warn or fail, got "yes"`)
}
