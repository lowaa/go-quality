package health

import (
	"path"
	"path/filepath"
	"strings"
)

// Paths turns the file names a tool reports into repo-relative, slash
// separated ones. Tools run from a module's directory and report either
// absolute paths or paths relative to it.
type Paths struct {
	// Repo is the repo root, absolute.
	Repo string
	// Module is the module's directory relative to Repo, "." for the root.
	Module string
}

// Rel returns the repo-relative path, or name unchanged (cleaned) when it is
// outside the repo, which is then plain to see in the report.
func (p *Paths) Rel(name string) string {
	if !filepath.IsAbs(name) {
		return path.Join(filepath.ToSlash(p.Module), filepath.ToSlash(name))
	}
	for _, root := range p.roots() {
		if rel, err := filepath.Rel(root, name); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(filepath.Clean(name))
}

// roots is the repo's path as given and with symlinks resolved, as a tool
// may report either. They are often the same path, which is harmless.
func (p *Paths) roots() []string {
	roots := []string{p.Repo}
	if real, err := filepath.EvalSymlinks(p.Repo); err == nil {
		roots = append(roots, real)
	}
	return roots
}
