package health

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPathsRel(t *testing.T) {
	repo := t.TempDir()
	tests := []struct {
		name   string
		module string
		in     string
		want   string
	}{
		{"relative at the root", ".", "a/b.go", "a/b.go"},
		{"relative with dot prefix", ".", "./a.go", "a.go"},
		{"relative in a nested module", "sub/mod", "x/y.go", "sub/mod/x/y.go"},
		{"absolute at the root", ".", filepath.Join(repo, "a", "b.go"), "a/b.go"},
		{"absolute in a nested module", "sub/mod", filepath.Join(repo, "sub", "mod", "x.go"), "sub/mod/x.go"},
		{"absolute outside the repo", ".", "/elsewhere/x.go", "/elsewhere/x.go"},
		{"absolute sibling sharing the repo's prefix", ".", repo + "-other/x.go", repo + "-other/x.go"},
		{"absolute parent of the repo", ".", filepath.Dir(repo), filepath.Dir(repo)},
		{"absolute outside is cleaned", ".", "/elsewhere/../else/x.go", "/else/x.go"},
		{"relative escaping the module", "sub", "../x.go", "x.go"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := &Paths{Repo: repo, Module: tt.module}
			assert.Equal(t, tt.want, p.Rel(tt.in))
		})
	}
}

func TestPathsRelResolvesSymlinkedRepo(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(real, link))

	// The tool saw the resolved path, the caller gave the symlink.
	p := &Paths{Repo: link, Module: "."}
	assert.Equal(t, "a.go", p.Rel(filepath.Join(real, "a.go")))
	assert.Equal(t, "a.go", p.Rel(filepath.Join(link, "a.go")))
}
