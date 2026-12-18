package health

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func f64(v float64) *float64 { return &v }

func TestHotspots(t *testing.T) {
	churn := []*FileChurn{
		{File: "a.go", Commits: 5},
		{File: "b.go", Commits: 2},
		{File: "README.md", Commits: 50},
		{File: "c.go", Commits: 10},
		{File: "zero.go", Commits: 9},
		{File: "d.go", Commits: 1},
	}
	funcs := []*Function{
		{Location: Location{File: "a.go"}, Complexity: 4},
		{Location: Location{File: "a.go"}, Complexity: 6},
		{Location: Location{File: "b.go"}, Complexity: 25},
		{Location: Location{File: "c.go"}, Complexity: 1},
		{Location: Location{File: "zero.go"}, Complexity: 0},
		{Location: Location{File: "unchanged.go"}, Complexity: 99},
		{Location: Location{File: "d.go"}, Complexity: 50},
	}
	assert.Equal(t, []*Hotspot{
		{File: "a.go", Commits: 5, Complexity: 10, Score: 50},
		{File: "b.go", Commits: 2, Complexity: 25, Score: 50},
		{File: "d.go", Commits: 1, Complexity: 50, Score: 50},
		{File: "c.go", Commits: 10, Complexity: 1, Score: 10},
	}, Hotspots(churn, funcs))
}

func TestHotspotsNothing(t *testing.T) {
	assert.Empty(t, Hotspots(nil, nil))
	assert.Empty(t, Hotspots([]*FileChurn{{File: "a.go", Commits: 3}}, nil))
}

func TestPackagesOf(t *testing.T) {
	p := NewPackages([]string{".", "tools", "tools/inner", "toolsx"}, nil)
	tests := []struct {
		file, module, pkg string
		ok                bool
	}{
		{"main.go", ".", ".", true},
		{"internal/x/y.go", ".", "./internal/x", true},
		{"tools/go.go", "tools", ".", true},
		{"tools/sub/z.go", "tools", "./sub", true},
		{"tools/inner/i.go", "tools/inner", ".", true},
		{"tools/inner/deep/i.go", "tools/inner", "./deep", true},
		{"toolsx/a.go", "toolsx", ".", true},
		{"toolsy/a.go", ".", "./toolsy", true},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			m, pkg, ok := p.Of(tt.file)
			assert.Equal(t, tt.ok, ok)
			assert.Equal(t, tt.module, m)
			assert.Equal(t, tt.pkg, pkg)
		})
	}
}

func TestPackagesOfNoRootModule(t *testing.T) {
	p := NewPackages([]string{"svc"}, nil)
	_, _, ok := p.Of("other/x.go")
	assert.False(t, ok)
	m, pkg, ok := p.Of("svc/a/b.go")
	assert.True(t, ok)
	assert.Equal(t, "svc", m)
	assert.Equal(t, "./a", pkg)

	_, _, ok = NewPackages(nil, nil).Of("a.go")
	assert.False(t, ok)
}

func TestPackagesScore(t *testing.T) {
	p := NewPackages([]string{"."}, []*PackageScore{{Module: ".", Package: "./a", Coverage: f64(50)}})
	assert.Equal(t, f64(50), p.Score(".", "./a").Coverage)
	empty := p.Score(".", "./missing")
	assert.Equal(t, &PackageScore{Module: ".", Package: "./missing"}, empty)
	assert.Equal(t, &PackageScore{Module: "m", Package: "./a"}, p.Score("m", "./a"), "module is part of the key")
}

func TestWeakest(t *testing.T) {
	tests := []struct {
		name string
		s    *PackageScore
		want float64
	}{
		{"both unknown", &PackageScore{}, 0},
		{"coverage only", &PackageScore{Coverage: f64(70)}, 70},
		{"mutation only", &PackageScore{Mutation: f64(60)}, 60},
		{"coverage lower", &PackageScore{Coverage: f64(10), Mutation: f64(90)}, 10},
		{"mutation lower", &PackageScore{Coverage: f64(90), Mutation: f64(30)}, 30},
		{"both known, equal", &PackageScore{Coverage: f64(55), Mutation: f64(55)}, 55},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.InDelta(t, tt.want, weakest(tt.s), 1e-9)
		})
	}
}

func TestWeakTestsFloorBoundary(t *testing.T) {
	p := NewPackages([]string{"."}, []*PackageScore{
		{Module: ".", Package: "./at", Coverage: f64(80.0), Mutation: f64(100)},
		{Module: ".", Package: "./below", Coverage: f64(79.9), Mutation: f64(100)},
		{Module: ".", Package: "./mutbelow", Coverage: f64(100), Mutation: f64(79.9)},
	})
	got := p.WeakTests([]*FileChurn{
		{File: "at/a.go", Commits: 1},
		{File: "below/a.go", Commits: 1},
		{File: "mutbelow/a.go", Commits: 1},
	})
	files := make([]string, len(got))
	for i, w := range got {
		files[i] = w.File
	}
	assert.ElementsMatch(t, []string{"below/a.go", "mutbelow/a.go"}, files)
}

func TestWeakTests(t *testing.T) {
	p := NewPackages([]string{".", "tools"}, []*PackageScore{
		{Module: ".", Package: "./a", Coverage: f64(50), Mutation: f64(20)},
		{Module: ".", Package: ".", Coverage: f64(60)},
		{Module: "tools", Package: "./a", Coverage: f64(10), Mutation: f64(95)},
		{Module: ".", Package: "./tools/a", Coverage: f64(1)},
	})
	got := p.WeakTests([]*FileChurn{
		{File: "a/x.go", Commits: 4},
		{File: "a/x_test.go", Commits: 40},
		{File: "a/notes.md", Commits: 40},
		{File: "main.go", Commits: 5},
		{File: "unknown/u.go", Commits: 2},
		{File: "tools/a/t.go", Commits: 3},
	})
	assert.Equal(t, []*WeakTest{
		{File: "a/x.go", Module: ".", Package: "./a", Commits: 4, Coverage: f64(50), Mutation: f64(20), Score: 3.2},
		{File: "tools/a/t.go", Module: "tools", Package: "./a", Commits: 3, Coverage: f64(10), Mutation: f64(95), Score: 2.7},
		{File: "main.go", Module: ".", Package: ".", Commits: 5, Coverage: f64(60), Score: 2},
		{File: "unknown/u.go", Module: ".", Package: "./unknown", Commits: 2, Score: 2},
	}, roundScores(got))
}

// roundScores strips float noise so the table above can use plain decimals.
func roundScores(ws []*WeakTest) []*WeakTest {
	for _, w := range ws {
		w.Score = float64(int(w.Score*1000+0.5)) / 1000
	}
	return ws
}

func TestWeakTestsNoModule(t *testing.T) {
	p := NewPackages([]string{"svc"}, nil)
	assert.Empty(t, p.WeakTests([]*FileChurn{{File: "other/a.go", Commits: 9}}))
}

func TestWeakTestsTieBreaksByName(t *testing.T) {
	p := NewPackages([]string{"."}, nil)
	got := p.WeakTests([]*FileChurn{{File: "b.go", Commits: 1}, {File: "a.go", Commits: 1}})
	assert.Equal(t, "a.go", got[0].File)
	assert.InDelta(t, 1.0, got[0].Score, 1e-9, "unknown scores count as 0")
}
