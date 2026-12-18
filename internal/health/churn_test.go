package health

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func keepAll(string) bool { return true }

func TestParseGitLog(t *testing.T) {
	const in = "@@@h1\talice@x.com\n" +
		"\n" +
		"10\t2\ta.go\n" +
		"-\t-\timg.png\n" +
		"@@@h2\tbob@x.com\n" +
		"1\t0\tdir/with space.go\n" +
		"@@@h3\t\n"
	h, err := ParseGitLog(strings.NewReader(in))
	require.NoError(t, err)
	assert.Equal(t, []*Commit{
		{Hash: "h1", Author: "alice@x.com", Files: []*FileChange{{Path: "a.go", Added: 10, Deleted: 2}, {Path: "img.png"}}},
		{Hash: "h2", Author: "bob@x.com", Files: []*FileChange{{Path: "dir/with space.go", Added: 1}}},
		{Hash: "h3"},
	}, h.Commits)
}

func TestParseGitLogEmpty(t *testing.T) {
	h, err := ParseGitLog(strings.NewReader(""))
	require.NoError(t, err)
	assert.Empty(t, h.Commits)
}

func TestParseGitLogMalformed(t *testing.T) {
	tests := map[string]struct{ in, want string }{
		"file before a commit": {"1\t2\ta.go\n", "line 1"},
		"too few fields":       {"@@@h\ta\n1\ta.go\n", "line 2"},
		"empty path":           {"@@@h\ta\n1\t2\t\n", "line 2"},
		"bad added":            {"@@@h\ta\nx\t2\ta.go\n", "lines added"},
		"bad deleted":          {"@@@h\ta\n1\ty\ta.go\n", "lines deleted"},
		"one side binary":      {"@@@h\ta\n-\t2\ta.go\n", "lines added"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := ParseGitLog(strings.NewReader(tt.in))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestParseGitLogLineTooLong(t *testing.T) {
	_, err := ParseGitLog(strings.NewReader("@@@" + strings.Repeat("x", 2*1024*1024)))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "git log")
}

func commit(author string, files ...string) *Commit {
	c := &Commit{Hash: "h", Author: author}
	for _, f := range files {
		c.Files = append(c.Files, &FileChange{Path: f, Added: 1})
	}
	return c
}

func TestChurnTotalsAndOrdering(t *testing.T) {
	h := &History{Commits: []*Commit{
		{Author: "a", Files: []*FileChange{{Path: "hot.go", Added: 5, Deleted: 1}, {Path: "big.go", Added: 100}, {Path: "small.go", Added: 1}, {Path: "alpha.go", Added: 1}}},
		{Author: "b", Files: []*FileChange{{Path: "hot.go", Added: 1, Deleted: 1}}},
		{Author: "a", Files: []*FileChange{{Path: "hot.go", Added: 1}, {Path: "bin.png"}}},
		{Author: "b", Files: []*FileChange{{Path: "big.go", Added: 1}, {Path: "small.go", Added: 1}}},
		{Author: "b", Files: []*FileChange{{Path: "big.go", Added: 1}}},
	}}
	got := h.Churn(keepAll)
	assert.Equal(t, []*FileChurn{
		{File: "big.go", Commits: 3, LinesAdded: 102, Authors: 2},
		{File: "hot.go", Commits: 3, LinesAdded: 7, LinesDeleted: 2, Authors: 2},
		{File: "small.go", Commits: 2, LinesAdded: 2, Authors: 2},
		{File: "alpha.go", Commits: 1, LinesAdded: 1, Authors: 1},
		{File: "bin.png", Commits: 1, Authors: 1},
	}, got)
}

func TestChurnCountsAnAuthorOnce(t *testing.T) {
	h := &History{Commits: []*Commit{commit("a", "f.go"), commit("a", "f.go"), commit("a", "f.go")}}
	got := h.Churn(keepAll)
	require.Len(t, got, 1)
	assert.Equal(t, 3, got[0].Commits)
	assert.Equal(t, 1, got[0].Authors)
}

func TestChurnTiesBreakByName(t *testing.T) {
	h := &History{Commits: []*Commit{commit("a", "b.go", "a.go")}}
	got := h.Churn(keepAll)
	require.Len(t, got, 2)
	assert.Equal(t, "a.go", got[0].File)
}

func TestChurnKeep(t *testing.T) {
	h := &History{Commits: []*Commit{commit("a", "keep.go", "gone.go")}}
	got := h.Churn(func(f string) bool { return f == "keep.go" })
	require.Len(t, got, 1)
	assert.Equal(t, "keep.go", got[0].File)
	assert.Empty(t, (&History{}).Churn(keepAll))
}

func TestCouplingThresholds(t *testing.T) {
	opts := &CouplingOptions{MinShared: 3, MinDegree: 0.5, MaxFiles: 30}
	together := func(n int) []*Commit {
		var cs []*Commit
		for range n {
			cs = append(cs, commit("a", "a.go", "b.go"))
		}
		return cs
	}
	alone := func(n int) []*Commit {
		var cs []*Commit
		for range n {
			cs = append(cs, commit("a", "a.go"))
		}
		return cs
	}

	t.Run("exactly MinShared counts", func(t *testing.T) {
		got := (&History{Commits: together(3)}).Coupling(opts, keepAll)
		assert.Equal(t, []*Coupling{{A: "a.go", B: "b.go", SharedCommits: 3, Degree: 1}}, got)
	})
	t.Run("below MinShared does not", func(t *testing.T) {
		assert.Empty(t, (&History{Commits: together(2)}).Coupling(opts, keepAll))
	})
	t.Run("exactly MinDegree counts", func(t *testing.T) {
		// a.go has 6 commits, 3 shared: 3/min(6,3) is 1, so make b.go the
		// busier one too.
		cs := append(together(3), alone(3)...)
		for range 3 {
			cs = append(cs, commit("a", "b.go"))
		}
		got := (&History{Commits: cs}).Coupling(opts, keepAll)
		require.Len(t, got, 1)
		assert.InDelta(t, 0.5, got[0].Degree, 1e-9)
	})
	t.Run("below MinDegree does not", func(t *testing.T) {
		cs := append(together(3), alone(4)...)
		for range 4 {
			cs = append(cs, commit("a", "b.go"))
		}
		assert.Empty(t, (&History{Commits: cs}).Coupling(opts, keepAll))
	})
	t.Run("degree is over the less-changed file", func(t *testing.T) {
		cs := append(together(3), alone(97)...)
		got := (&History{Commits: cs}).Coupling(opts, keepAll)
		require.Len(t, got, 1)
		assert.InDelta(t, 1.0, got[0].Degree, 1e-9)
	})
}

func TestCouplingMaxFilesBoundary(t *testing.T) {
	names := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = string(rune('a'+i/26)) + string(rune('a'+i%26)) + ".go"
		}
		return out
	}
	opts := &CouplingOptions{MinShared: 1, MinDegree: 0.1, MaxFiles: 4}

	exact := (&History{Commits: []*Commit{commit("a", names(4)...)}}).Coupling(opts, keepAll)
	assert.Len(t, exact, 6, "4 files pair up 6 ways")

	over := (&History{Commits: []*Commit{commit("a", names(5)...)}}).Coupling(opts, keepAll)
	assert.Empty(t, over)
}

func TestCouplingMaxFilesCountsFilesBeforeKeep(t *testing.T) {
	// The sweep is judged by what the commit touched, not by what is left.
	opts := &CouplingOptions{MinShared: 1, MinDegree: 0.1, MaxFiles: 2}
	h := &History{Commits: []*Commit{commit("a", "a.go", "b.go", "gone.go")}}
	got := h.Coupling(opts, func(f string) bool { return f != "gone.go" })
	assert.Empty(t, got)
}

func TestCouplingKeepAndOrdering(t *testing.T) {
	opts := &CouplingOptions{MinShared: 2, MinDegree: 0.5, MaxFiles: 30}
	h := &History{Commits: []*Commit{
		commit("a", "a.go", "b.go", "c.go", "gone.go"),
		commit("a", "a.go", "b.go", "c.go", "gone.go"),
		commit("a", "a.go", "b.go", "gone.go"),
		commit("a", "d.go", "e.go"),
		commit("a", "d.go", "e.go"),
	}}
	got := h.Coupling(opts, func(f string) bool { return f != "gone.go" })
	assert.Equal(t, []*Coupling{
		{A: "a.go", B: "b.go", SharedCommits: 3, Degree: 1},
		{A: "a.go", B: "c.go", SharedCommits: 2, Degree: 1},
		{A: "b.go", B: "c.go", SharedCommits: 2, Degree: 1},
		{A: "d.go", B: "e.go", SharedCommits: 2, Degree: 1},
	}, got)
}

func TestCouplingStrongerTieBreaks(t *testing.T) {
	base := &Coupling{A: "b", B: "b", SharedCommits: 2, Degree: 0.5}
	tests := []struct {
		name string
		o    *Coupling
		want bool
	}{
		{"fewer shared", &Coupling{A: "b", B: "b", SharedCommits: 1, Degree: 0.9}, true},
		{"more shared", &Coupling{A: "b", B: "b", SharedCommits: 3, Degree: 0.1}, false},
		{"lower degree", &Coupling{A: "b", B: "b", SharedCommits: 2, Degree: 0.4}, true},
		{"higher degree", &Coupling{A: "b", B: "b", SharedCommits: 2, Degree: 0.6}, false},
		{"later A", &Coupling{A: "c", B: "b", SharedCommits: 2, Degree: 0.5}, true},
		{"earlier A", &Coupling{A: "a", B: "b", SharedCommits: 2, Degree: 0.5}, false},
		{"later B", &Coupling{A: "b", B: "c", SharedCommits: 2, Degree: 0.5}, true},
		{"equal", &Coupling{A: "b", B: "b", SharedCommits: 2, Degree: 0.5}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, base.stronger(tt.o))
		})
	}
}

func TestDefaultCouplingOptions(t *testing.T) {
	assert.Equal(t, &CouplingOptions{MinShared: 3, MinDegree: 0.5, MaxFiles: 30}, DefaultCouplingOptions())
}
