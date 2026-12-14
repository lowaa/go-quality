package sarif

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func dedupe(t *testing.T, in string) (map[string]any, int) {
	t.Helper()
	d := &Deduper{}
	var out bytes.Buffer
	require.NoError(t, d.Dedupe(strings.NewReader(in), &out))
	var log map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &log))
	return log, d.Dropped
}

func result(t *testing.T, log map[string]any, i int) map[string]any {
	t.Helper()
	run := log["runs"].([]any)[0].(map[string]any)
	return run["results"].([]any)[i].(map[string]any)
}

func TestDedupeDropsDuplicateStacksKeepingFirstSeenOrder(t *testing.T) {
	log, dropped := dedupe(t, `{"version":"2.1.0","runs":[{"results":[
		{"ruleId":"A","stacks":[{"message":{"text":"b"}},{"message":{"text":"a"}},{"message":{"text":"b"}},{"message":{"text":"a"}}]},
		{"ruleId":"B","stacks":[{"message":{"text":"c"}}]}
	]}]}`)

	assert.Equal(t, 2, dropped)
	assert.Equal(t, []any{
		map[string]any{"message": map[string]any{"text": "b"}},
		map[string]any{"message": map[string]any{"text": "a"}},
	}, result(t, log, 0)["stacks"])
	assert.Len(t, result(t, log, 1)["stacks"], 1)
}

func TestDedupeComparesItemsWhateverTheirKeyOrder(t *testing.T) {
	log, dropped := dedupe(t, `{"runs":[{"results":[{"relatedLocations":[
		{"id":1,"message":{"text":"x"}},
		{"message":{"text":"x"},"id":1},
		{"id":2,"message":{"text":"x"}}
	]}]}]}`)

	assert.Equal(t, 1, dropped)
	assert.Len(t, result(t, log, 0)["relatedLocations"], 2)
}

// codeFlows may repeat in SARIF, so it is left as written.
func TestDedupeLeavesArraysThatMayRepeat(t *testing.T) {
	log, dropped := dedupe(t, `{"runs":[{"results":[{"codeFlows":[{"message":{"text":"x"}},{"message":{"text":"x"}}]}]}]}`)

	assert.Zero(t, dropped)
	assert.Len(t, result(t, log, 0)["codeFlows"], 2)
}

func TestDedupeKeepsEverythingElseAsRead(t *testing.T) {
	in := `{"$schema":"https://json.schemastore.org/sarif-2.1.0.json","version":"2.1.0","runs":[{
		"tool":{"driver":{"name":"govulncheck","rules":[{"id":"A"}]}},
		"properties":{"big":12345678901234567890,"html":"<a>&"},
		"results":[{"ruleId":"A","level":"error","stacks":[]}]
	}]}`
	d := &Deduper{}
	var out bytes.Buffer
	require.NoError(t, d.Dedupe(strings.NewReader(in), &out))

	assert.JSONEq(t, in, out.String())
	assert.Contains(t, out.String(), "12345678901234567890", "numbers are not rounded through float64")
	assert.Contains(t, out.String(), `"<a>&"`, "HTML is not escaped")
}

func TestDedupeToleratesALogWithoutResults(t *testing.T) {
	for _, in := range []string{`{}`, `{"runs":[]}`, `{"runs":[{}]}`, `{"runs":[{"results":[{}, "odd"]}]}`} {
		_, dropped := dedupe(t, in)
		assert.Zero(t, dropped, in)
	}
}

func TestDedupeRejectsWhatIsNotOneJSONObject(t *testing.T) {
	for in, want := range map[string]string{
		``:         "reading SARIF",
		`{"runs":`: "reading SARIF",
		`[]`:       "reading SARIF",
		`{} {}`:    "trailing data",
		`{} junk`:  "trailing data",
	} {
		d := &Deduper{}
		var out bytes.Buffer
		err := d.Dedupe(strings.NewReader(in), &out)
		require.Error(t, err, in)
		assert.Contains(t, err.Error(), want, in)
		assert.Zero(t, out.Len(), "nothing is written for %q", in)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestDedupeReportsAWriteFailure(t *testing.T) {
	err := (&Deduper{}).Dedupe(strings.NewReader(`{"runs":[]}`), failingWriter{})

	require.ErrorContains(t, err, "writing SARIF: disk full")
}

// A decoded log always encodes; a value that doesn't is caught, not
// compared as equal to another.
func TestDedupeRunReportsAnItemThatDoesNotEncode(t *testing.T) {
	run := map[string]any{"results": []any{map[string]any{"stacks": []any{json.Number("not a number")}}}}

	err := (&Deduper{}).dedupeRun(run)

	require.ErrorContains(t, err, "encoding a SARIF item")
}
