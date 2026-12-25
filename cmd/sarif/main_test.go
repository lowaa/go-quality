package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func exec(args []string, stdin string) (int, string, string) {
	var out, errb bytes.Buffer
	code := run(args, strings.NewReader(stdin), &out, &errb)
	return code, out.String(), errb.String()
}

func TestDedupeWritesTheLogAndSaysWhatItDropped(t *testing.T) {
	code, out, errs := exec([]string{"dedupe"}, `{"runs":[{"results":[{"stacks":[{"x":1},{"x":1}]}]}]}`)

	assert.Equal(t, 0, code)
	assert.JSONEq(t, `{"runs":[{"results":[{"stacks":[{"x":1}]}]}]}`, out)
	assert.Equal(t, "sarif: dropped 1 duplicate items\n", errs)
}

func TestDedupeIsQuietWhenNothingIsDropped(t *testing.T) {
	code, _, errs := exec([]string{"dedupe"}, `{"runs":[]}`)

	assert.Equal(t, 0, code)
	assert.Empty(t, errs)
}

func TestDedupeFailsOnInvalidInput(t *testing.T) {
	code, out, errs := exec([]string{"dedupe"}, `not json`)

	assert.Equal(t, 1, code)
	assert.Empty(t, out)
	assert.Contains(t, errs, "sarif: reading SARIF")
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"dedup"}, {"dedupe", "extra"}, {"check"}, {"check", "a", "b"}, {"chek", "a"}} {
		code, _, errs := exec(args, "")
		assert.Equal(t, 2, code, args)
		assert.Contains(t, errs, "usage:\n  sarif dedupe", args)
	}
}

func reportDir(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "scan.sarif"), []byte(body), 0o600))
	return dir
}

func TestCheckFailsOnAFindingAndPrintsIt(t *testing.T) {
	dir := reportDir(t, `{"runs":[{"tool":{"driver":{"name":"scanner"}},"results":[
		{"ruleId":"A","level":"error","message":{"text":"bad"}},{"ruleId":"B","message":{"text":"worse"}}]}]}`)

	code, out, errs := exec([]string{"check", dir}, "")

	assert.Equal(t, 1, code)
	assert.Equal(t, "scan.sarif: scanner A [error] -: bad\nscan.sarif: scanner B [-] -: worse\n", out)
	assert.Equal(t, "sarif: 2 finding(s) in "+dir+"\n", errs)
}

func TestCheckPassesACleanReport(t *testing.T) {
	dir := reportDir(t, `{"runs":[{"results":[]}]}`)

	code, out, errs := exec([]string{"check", dir}, "")

	assert.Equal(t, 0, code)
	assert.Empty(t, out)
	assert.Equal(t, "sarif: no findings in "+dir+"\n", errs)
}

func TestCheckRefusesADirectoryWithoutReports(t *testing.T) {
	for name, dir := range map[string]string{
		"empty":   t.TempDir(),
		"missing": filepath.Join(t.TempDir(), "absent"),
	} {
		t.Run(name, func(t *testing.T) {
			code, out, errs := exec([]string{"check", dir}, "")
			assert.Equal(t, 2, code)
			assert.Empty(t, out)
			assert.Equal(t, "sarif: checking "+dir+": no SARIF reports\n", errs)
		})
	}
}
