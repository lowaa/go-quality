package health

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseExtraKinds(t *testing.T) {
	const in = `{"tool":"mycheck","findings":[
  {"kind":"dead_code","file":"a.go","line":3,"symbol":"Foo","message":"never called"},
  {"kind":"duplication","file":"./b.go","line":1,"end_line":10,"related":[{"file":"c.go","line":5,"end_line":20}]},
  {"kind":"complexity","file":"d.go","line":7,"symbol":"Big","score":42},
  {"kind":"other","file":"e.go","message":"smell","score":1.5}
]}`
	s, err := ParseExtra(strings.NewReader(in))
	require.NoError(t, err)
	assert.Equal(t, []*DeadCode{{Location: Location{File: "a.go", Line: 3}, Symbol: "Foo", Message: "never called", Tool: "mycheck"}}, s.DeadCode)
	assert.Equal(t, []*CloneGroup{{Tool: "mycheck", Lines: 16, Clones: []*Location{{File: "b.go", Line: 1, EndLine: 10}, {File: "c.go", Line: 5, EndLine: 20}}}}, s.Duplication)
	assert.Equal(t, []*Function{{Location: Location{File: "d.go", Line: 7}, Name: "Big", Complexity: 42, Tool: "mycheck"}}, s.Complexity)
	assert.Equal(t, []*Finding{{Location: Location{File: "e.go"}, Tool: "mycheck", Message: "smell", Score: 1.5}}, s.Other)
}

func TestParseExtraNoFindings(t *testing.T) {
	s, err := ParseExtra(strings.NewReader(`{"tool":"t","findings":[]}`))
	require.NoError(t, err)
	assert.Empty(t, s.DeadCode)
	s, err = ParseExtra(strings.NewReader(`{"tool":"t"}`))
	require.NoError(t, err)
	assert.Empty(t, s.Other)
}

func TestParseExtraErrors(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"empty input", ``, "contract"},
		{"not json", `nope`, "contract"},
		{"unknown field", `{"tool":"t","findings":[],"extra":1}`, "contract"},
		{"unknown finding field", `{"tool":"t","findings":[{"kind":"other","file":"a.go","bogus":1}]}`, "contract"},
		{"missing tool", `{"findings":[]}`, "no tool"},
		{"blank tool", `{"tool":"  ","findings":[]}`, "no tool"},
		{"unknown kind", `{"tool":"t","findings":[{"kind":"style","file":"a.go"}]}`, `unknown kind "style"`},
		{"missing kind", `{"tool":"t","findings":[{"file":"a.go"}]}`, "unknown kind"},
		{"fractional complexity", `{"tool":"t","findings":[{"kind":"complexity","file":"a.go","score":1.5}]}`, "not a whole number"},
		{"negative complexity", `{"tool":"t","findings":[{"kind":"complexity","file":"a.go","score":-1}]}`, "not a whole number"},
		{"no file", `{"tool":"t","findings":[{"kind":"other"}]}`, "not relative"},
		{"dot file", `{"tool":"t","findings":[{"kind":"other","file":"."}]}`, "not relative"},
		{"dot slash file", `{"tool":"t","findings":[{"kind":"other","file":"./"}]}`, "not relative"},
		{"absolute file", `{"tool":"t","findings":[{"kind":"other","file":"/etc/passwd"}]}`, "not relative"},
		{"parent file", `{"tool":"t","findings":[{"kind":"other","file":"../x.go"}]}`, "not relative"},
		{"parent via dir", `{"tool":"t","findings":[{"kind":"other","file":"a/../../x.go"}]}`, "not relative"},
		{"double dot", `{"tool":"t","findings":[{"kind":"other","file":".."}]}`, "not relative"},
		{"negative line", `{"tool":"t","findings":[{"kind":"other","file":"a.go","line":-1}]}`, "bad lines"},
		{"negative end", `{"tool":"t","findings":[{"kind":"other","file":"a.go","end_line":-1}]}`, "bad lines"},
		{"end before line", `{"tool":"t","findings":[{"kind":"other","file":"a.go","line":5,"end_line":4}]}`, "bad lines"},
		{"bad related", `{"tool":"t","findings":[{"kind":"duplication","file":"a.go","related":[{"file":"/abs.go"}]}]}`, "related"},
		{"error names the finding", `{"tool":"mytool","findings":[{"kind":"other","file":"a.go"},{"kind":"zzz","file":"a.go"}]}`, "mytool: finding 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseExtra(strings.NewReader(tt.in))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestParseExtraLinesBoundaries(t *testing.T) {
	for _, in := range []string{
		`{"tool":"t","findings":[{"kind":"other","file":"a.go","line":5,"end_line":5}]}`,
		`{"tool":"t","findings":[{"kind":"other","file":"a.go","line":0,"end_line":0}]}`,
		`{"tool":"t","findings":[{"kind":"other","file":"a/../b.go","line":5}]}`,
	} {
		_, err := ParseExtra(strings.NewReader(in))
		assert.NoError(t, err, in)
	}
}

func TestParseExtraCleansFile(t *testing.T) {
	s, err := ParseExtra(strings.NewReader(`{"tool":"t","findings":[{"kind":"other","file":"a/../b//c.go"}]}`))
	require.NoError(t, err)
	assert.Equal(t, "b/c.go", s.Other[0].File)
}

// A repo command's output is outside go-quality's control, so a malformed
// one must be an error in the report, not a crash.
func TestParseExtraMalformed(t *testing.T) {
	for name, in := range map[string]string{
		"null finding": `{"tool":"t","findings":[null]}`,
		"null related": `{"tool":"t","findings":[{"kind":"duplication","file":"a.go","related":[null]}]}`,
		"two values":   `{"tool":"t","findings":[]}{"tool":"u","findings":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			assert.NotPanics(t, func() {
				_, err := ParseExtra(strings.NewReader(in))
				assert.Error(t, err)
			})
		})
	}
}

func TestSectionsMerge(t *testing.T) {
	a := &Sections{DeadCode: []*DeadCode{{Symbol: "a"}}, Other: []*Finding{{Message: "a"}}}
	b := &Sections{
		DeadCode: []*DeadCode{{Symbol: "b"}}, Duplication: []*CloneGroup{{Lines: 1}},
		Complexity: []*Function{{Name: "b"}}, Other: []*Finding{{Message: "b"}},
	}
	a.Merge(b)
	assert.Len(t, a.DeadCode, 2)
	assert.Equal(t, "b", a.DeadCode[1].Symbol)
	assert.Len(t, a.Duplication, 1)
	assert.Len(t, a.Complexity, 1)
	assert.Len(t, a.Other, 2)
}
