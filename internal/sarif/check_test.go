package sarif

import (
	"errors"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const cleanReport = `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"govulncheck"}},"results":[]}]}`

func reports(files map[string]string) *Checker {
	dir := fstest.MapFS{}
	for name, body := range files {
		dir[name] = &fstest.MapFile{Data: []byte(body)}
	}
	return &Checker{Reports: dir}
}

// oneFinding checks a report with the one result given.
func oneFinding(t *testing.T, result string) Finding {
	t.Helper()
	findings, err := reports(map[string]string{
		"scan.sarif": `{"runs":[{"tool":{"driver":{"name":"scanner"}},"results":[` + result + `]}]}`,
	}).Findings()
	require.NoError(t, err)
	require.Len(t, findings, 1)
	return findings[0]
}

func TestFindingsOfCleanReports(t *testing.T) {
	findings, err := reports(map[string]string{
		"govulncheck-root.sarif": cleanReport,
		"gitleaks.sarif":         cleanReport,
		"notes.txt":              "not a report",
	}).Findings()

	require.NoError(t, err)
	assert.Empty(t, findings)
}

func TestFindingsDescribesEachResult(t *testing.T) {
	f := oneFinding(t, `{"ruleId":"private-key","level":"error","message":{"text":"found a key\nand more"},
		"locations":[{"physicalLocation":{"artifactLocation":{"uri":"internal/x.go"},"region":{"startLine":7}}}]}`)

	assert.Equal(t, Finding{
		Report: "scan.sarif", Tool: "scanner", Rule: "private-key", Level: "error",
		Location: "internal/x.go:7", Message: "found a key",
	}, f)
	assert.Equal(t, "scan.sarif: scanner private-key [error] internal/x.go:7: found a key", f.String())
}

func TestFindingsCountsEveryLevelRunAndReport(t *testing.T) {
	findings, err := reports(map[string]string{
		"a.sarif": `{"runs":[{"results":[{"ruleId":"1","level":"note"}]},{"results":[{"ruleId":"2","level":"none"},{"ruleId":"3"}]}]}`,
		"b.sarif": `{"runs":[{"results":[{"ruleId":"4","level":"warning"}]}]}`,
		"c.sarif": cleanReport,
	}).Findings()

	require.NoError(t, err)
	var rules []string
	for _, f := range findings {
		rules = append(rules, f.Report+" "+f.Rule)
	}
	assert.Equal(t, []string{"a.sarif 1", "a.sarif 2", "a.sarif 3", "b.sarif 4"}, rules)
}

func TestFindingLocation(t *testing.T) {
	for name, tc := range map[string]struct{ locations, want string }{
		"logical only": {`[{"logicalLocations":[{"fullyQualifiedName":"shop/home"}]}]`, "shop/home"},
		"both: the file": {`[{"logicalLocations":[{"fullyQualifiedName":"shop/home"}],
			"physicalLocation":{"artifactLocation":{"uri":"policy.go"},"region":{"startLine":1}}}]`, "policy.go:1"},
		"a file without a line": {`[{"physicalLocation":{"artifactLocation":{"uri":"go.mod"}}}]`, "go.mod"},
		"an empty location":     {`[{}]`, ""},
		"none":                  {`[]`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, oneFinding(t, `{"locations":`+tc.locations+`}`).Location)
		})
	}
}

func TestFindingStringMarksWhatIsMissing(t *testing.T) {
	assert.Equal(t, "x.sarif: - - [-] -: -", (&Finding{Report: "x.sarif"}).String())
}

func TestFindingsRefusesNoReports(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"empty":           {},
		"no SARIF in it":  {"notes.txt": "x"},
		"only one nested": {"old/scan.sarif": cleanReport},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := reports(files).Findings()
			require.EqualError(t, err, "no SARIF reports")
		})
	}
}

// One broken report fails the check even beside a clean one.
func TestFindingsRefusesABrokenReport(t *testing.T) {
	for body, want := range map[string]string{
		``:                    "gitleaks.sarif: reading SARIF",
		`{"runs":`:            "gitleaks.sarif: reading SARIF",
		`{"version":"2.1.0"}`: "gitleaks.sarif: no runs",
		`{"runs":[]}`:         "gitleaks.sarif: no runs",
	} {
		_, err := reports(map[string]string{"gitleaks.sarif": body, "a.sarif": cleanReport}).Findings()
		require.ErrorContains(t, err, want, body)
	}
}

func TestFindingsReportsAnUnreadableReport(t *testing.T) {
	c := reports(nil)
	c.Reports.(fstest.MapFS)["scan.sarif/inside"] = &fstest.MapFile{}

	_, err := c.Findings()

	require.ErrorContains(t, err, "scan.sarif")
}

type unlistable struct{ fstest.MapFS }

func (unlistable) Glob(string) ([]string, error) { return nil, errors.New("disk gone") }

func TestFindingsReportsAFailureToList(t *testing.T) {
	_, err := (&Checker{Reports: unlistable{}}).Findings()

	require.EqualError(t, err, "listing the reports: disk gone")
}
