package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var fixedNow = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

type env struct {
	repo, raw, out string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	e := &env{repo: filepath.Join(dir, "repo"), raw: filepath.Join(dir, "raw"), out: filepath.Join(dir, "out", "nested")}
	require.NoError(t, os.MkdirAll(e.repo, 0o750))
	require.NoError(t, os.MkdirAll(e.raw, 0o750))
	return e
}

func put(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
	require.NoError(t, os.WriteFile(p, []byte(content), 0o600))
}

func (e *env) exec(extra ...string) (int, string, string) {
	args := append([]string{"--repo", e.repo, "--raw", e.raw, "--out", e.out}, extra...)
	var out, errb bytes.Buffer
	code := run(args, &out, &errb, fixedNow)
	return code, out.String(), errb.String()
}

func (e *env) fill(t *testing.T) {
	t.Helper()
	put(t, e.repo, "a.go", "package a\n")
	put(t, e.raw, "head", "deadbeef\n")
	put(t, e.raw, "git.log", "@@@h\tx@y\n1\t0\ta.go\n")
	put(t, e.raw, "modules/1/dir", ".")
	put(t, e.raw, "modules/1/gocognit.json", `[{"PkgName":"a","FuncName":"F","Complexity":5,"Pos":{"Filename":"a.go","Line":1}}]`)
}

func (e *env) report(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(e.out, "health.json"))
	require.NoError(t, err)
	var m map[string]any
	require.NoError(t, json.Unmarshal(data, &m))
	return m
}

func TestRunGoodRawDir(t *testing.T) {
	e := newEnv(t)
	e.fill(t)
	code, stdout, stderr := e.exec("--window-days", "30")
	assert.Equal(t, 0, code, stderr)
	assert.Empty(t, stderr)
	assert.Contains(t, stdout, filepath.Join(e.out, "health.json"))
	assert.Contains(t, stdout, filepath.Join(e.out, "health.md"))

	m := e.report(t)
	assert.Equal(t, "deadbeef", m["head"])
	assert.EqualValues(t, 30, m["window_days"])
	assert.Equal(t, "2026-03-04T05:06:07Z", m["generated_at"])
	assert.Equal(t, []any{}, m["errors"])
	hot, ok := m["hotspots"].([]any)
	require.True(t, ok)
	require.Len(t, hot, 1)
	assert.EqualValues(t, 5, hot[0].(map[string]any)["score"])

	md, err := os.ReadFile(filepath.Join(e.out, "health.md"))
	require.NoError(t, err)
	assert.Contains(t, string(md), "# Repo health")
	assert.Contains(t, string(md), "`a.go`")
}

func TestRunDefaultWindowDays(t *testing.T) {
	e := newEnv(t)
	e.fill(t)
	code, _, _ := e.exec()
	require.Equal(t, 0, code)
	assert.EqualValues(t, 90, e.report(t)["window_days"])
}

func TestRunRelativeRepoIsMadeAbsolute(t *testing.T) {
	e := newEnv(t)
	e.fill(t)
	t.Chdir(filepath.Dir(e.repo))
	e.repo = "repo"
	code, _, stderr := e.exec()
	assert.Equal(t, 0, code, stderr)
}

func TestRunIncompleteStillWritesReport(t *testing.T) {
	e := newEnv(t)
	e.fill(t)
	put(t, e.raw, "errors", "dupl broke\n")
	code, _, stderr := e.exec()
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "incomplete")
	assert.Equal(t, []any{"dupl broke"}, e.report(t)["errors"])
	md, err := os.ReadFile(filepath.Join(e.out, "health.md"))
	require.NoError(t, err)
	assert.Contains(t, string(md), "**Incomplete:**")
}

func TestRunUsageErrors(t *testing.T) {
	// Mutating the flag check lets a run through, which writes its report to
	// the relative --out: keep that out of the source tree.
	t.Chdir(t.TempDir())
	tests := map[string][]string{
		"no flags":    {},
		"no repo":     {"--raw", "r", "--out", "o"},
		"no raw":      {"--repo", "r", "--out", "o"},
		"no out":      {"--repo", "r", "--raw", "r"},
		"extra args":  {"--repo", "r", "--raw", "r", "--out", "o", "stray"},
		"unknown":     {"--bogus"},
		"bad integer": {"--repo", "r", "--raw", "r", "--out", "o", "--window-days", "x"},
	}
	for name, args := range tests {
		t.Run(name, func(t *testing.T) {
			var out, errb bytes.Buffer
			assert.Equal(t, 2, run(args, &out, &errb, fixedNow))
			assert.NotEmpty(t, errb.String())
		})
	}
}

func TestRunHelp(t *testing.T) {
	var out, errb bytes.Buffer
	assert.Equal(t, 0, run([]string{"--help"}, &out, &errb, fixedNow))
	assert.Contains(t, errb.String(), "-raw")
}

func TestRunUnreadableRawIsAnError(t *testing.T) {
	e := newEnv(t)
	put(t, e.raw, "modules", "a file, not a directory")
	code, _, stderr := e.exec()
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "health:")
}

func TestRunUnwritableOutIsAnError(t *testing.T) {
	e := newEnv(t)
	e.fill(t)
	blocker := filepath.Join(filepath.Dir(e.out), "blocker")
	require.NoError(t, os.MkdirAll(filepath.Dir(blocker), 0o750))
	require.NoError(t, os.WriteFile(blocker, nil, 0o600))
	e.out = filepath.Join(blocker, "out")
	code, _, stderr := e.exec()
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "report directory")
}

func TestRunSummaryNotWritable(t *testing.T) {
	e := newEnv(t)
	e.fill(t)
	require.NoError(t, os.MkdirAll(filepath.Join(e.out, "health.md"), 0o750))
	code, _, stderr := e.exec()
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "write summary")
}

func TestRunReportNotWritable(t *testing.T) {
	e := newEnv(t)
	e.fill(t)
	require.NoError(t, os.MkdirAll(filepath.Join(e.out, "health.json"), 0o750))
	code, _, stderr := e.exec()
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "write report")
}
