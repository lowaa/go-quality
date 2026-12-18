package health

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testPaths() *Paths { return &Paths{Repo: "/repo", Module: "."} }

func TestParseDeadcode(t *testing.T) {
	const in = `[
  {"Path": "example.com/m/pkg", "Funcs": [
    {"Name": "unused", "Position": {"File": "/repo/pkg/a.go", "Line": 12, "Col": 6}, "Generated": false},
    {"Name": "gen", "Position": {"File": "/repo/pkg/g.go", "Line": 1, "Col": 1}, "Generated": true}
  ]},
  {"Path": "example.com/m", "Funcs": [
    {"Name": "(*T).m", "Position": {"File": "b.go", "Line": 3, "Col": 1}, "Generated": false}
  ]}
]`
	got, err := ParseDeadcode(strings.NewReader(in), testPaths())
	require.NoError(t, err)
	assert.Equal(t, []*DeadCode{
		{Location: Location{File: "pkg/a.go", Line: 12}, Symbol: "example.com/m/pkg.unused", Message: "unreachable from any main or test", Tool: "deadcode"},
		{Location: Location{File: "b.go", Line: 3}, Symbol: "example.com/m.(*T).m", Message: "unreachable from any main or test", Tool: "deadcode"},
	}, got)
}

func TestParseDeadcodeNothingDead(t *testing.T) {
	got, err := ParseDeadcode(strings.NewReader("null\n"), testPaths())
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestParseDeadcodeMalformed(t *testing.T) {
	for _, in := range []string{"", "{", `{"Path":"x"}`, "not json"} {
		_, err := ParseDeadcode(strings.NewReader(in), testPaths())
		require.Error(t, err, in)
		assert.Contains(t, err.Error(), "deadcode output")
	}
}

func TestParseStaticcheck(t *testing.T) {
	const in = `{"code":"U1000","severity":"error","location":{"file":"/repo/x.go","line":3,"column":6},"end":{"file":"/repo/x.go","line":3,"column":9},"message":"func foo is unused"}
{"code":"U1000","severity":"error","location":{"file":"/repo/sub/y.go","line":9,"column":2},"message":"field bar is unused"}
`
	got, err := ParseStaticcheck(strings.NewReader(in), testPaths())
	require.NoError(t, err)
	assert.Equal(t, []*DeadCode{
		{Location: Location{File: "x.go", Line: 3}, Message: "U1000: func foo is unused", Tool: "staticcheck"},
		{Location: Location{File: "sub/y.go", Line: 9}, Message: "U1000: field bar is unused", Tool: "staticcheck"},
	}, got)
}

func TestParseStaticcheckEmpty(t *testing.T) {
	got, err := ParseStaticcheck(strings.NewReader(""), testPaths())
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestParseStaticcheckBuildFailureIsAnError(t *testing.T) {
	const in = `{"code":"compile","severity":"error","location":{"file":"/repo/x.go","line":1,"column":1},"message":"undefined: y"}` + "\n"
	_, err := ParseStaticcheck(strings.NewReader(in), testPaths())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "x.go")
	assert.Contains(t, err.Error(), "compile")
	assert.Contains(t, err.Error(), "undefined: y")
}

func TestParseStaticcheckMalformed(t *testing.T) {
	_, err := ParseStaticcheck(strings.NewReader("{oops"), testPaths())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "staticcheck output")
}

func TestParseDupl(t *testing.T) {
	const in = `found 2 clones:
  a.go:3,20
  /repo/sub/b.go:5,22

found 3 clones:
  c.go:1,4
  d.go:10,11
  e.go:7,7

Found total 2 clone groups.
`
	got, err := ParseDupl(strings.NewReader(in), testPaths())
	require.NoError(t, err)
	assert.Equal(t, []*CloneGroup{
		{Tool: "dupl", Lines: 18, Clones: []*Location{{File: "a.go", Line: 3, EndLine: 20}, {File: "sub/b.go", Line: 5, EndLine: 22}}},
		{Tool: "dupl", Lines: 4, Clones: []*Location{{File: "c.go", Line: 1, EndLine: 4}, {File: "d.go", Line: 10, EndLine: 11}, {File: "e.go", Line: 7, EndLine: 7}}},
	}, got)
}

func TestParseDuplNoClones(t *testing.T) {
	got, err := ParseDupl(strings.NewReader(""), testPaths())
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestParseDuplMalformed(t *testing.T) {
	tests := map[string]string{
		"clone before a group": "  a.go:1,2\n",
		"clone after a blank":  "found 2 clones:\n  a.go:1,2\n\n  b.go:3,4\n",
		"group with no clones": "found 2 clones:\n\nFound total 1 clone groups.\n",
		"group at end":         "found 2 clones:\n",
	}
	for name, in := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := ParseDupl(strings.NewReader(in), testPaths())
			require.Error(t, err)
			assert.Contains(t, err.Error(), "dupl output")
		})
	}
}

func TestParseDuplLineTooLong(t *testing.T) {
	_, err := ParseDupl(strings.NewReader(strings.Repeat("x", 128*1024)), testPaths())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "dupl output")
}

func TestParseGocognit(t *testing.T) {
	const in = `[
  {"PkgName":"pkg","FuncName":"Run","Complexity":12,"Pos":{"Filename":"/repo/pkg/run.go","Offset":100,"Line":7,"Column":1}},
  {"PkgName":"pkg","FuncName":"(*T).Do","Complexity":3,"Pos":{"Filename":"t.go","Offset":0,"Line":2,"Column":1}},
  {"PkgName":"","FuncName":"bare","Complexity":1,"Pos":{"Filename":"b.go","Line":1}}
]`
	got, err := ParseGocognit(strings.NewReader(in), &Paths{Repo: "/repo", Module: "mod"})
	require.NoError(t, err)
	assert.Equal(t, []*Function{
		{Location: Location{File: "pkg/run.go", Line: 7}, Name: "pkg.Run", Complexity: 12, Tool: "gocognit"},
		{Location: Location{File: "mod/t.go", Line: 2}, Name: "pkg.(*T).Do", Complexity: 3, Tool: "gocognit"},
		{Location: Location{File: "mod/b.go", Line: 1}, Name: "bare", Complexity: 1, Tool: "gocognit"},
	}, got)
}

func TestParseGocognitEmptyAndMalformed(t *testing.T) {
	got, err := ParseGocognit(strings.NewReader("[]"), testPaths())
	require.NoError(t, err)
	assert.NotNil(t, got)
	assert.Empty(t, got)

	_, err = ParseGocognit(strings.NewReader("{}"), testPaths())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "gocognit output")
}
