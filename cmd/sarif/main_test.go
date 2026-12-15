package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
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
	for _, args := range [][]string{nil, {"dedup"}, {"dedupe", "extra"}} {
		code, _, errs := exec(args, "")
		assert.Equal(t, 2, code, args)
		assert.Contains(t, errs, "usage: sarif dedupe", args)
	}
}
