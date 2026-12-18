package health

import (
	"path"
	"sort"
	"strings"
)

// WeakFloor is the score under which a package's tests count as weak: the
// floor the coverage and mutation ratchets hold a new package to.
const WeakFloor = 80.0

// Hotspots ranks the files that both change often and are complex: commits
// in the window times the file's total complexity. Files with no complexity
// measured (not code a tool reads) are left out.
func Hotspots(churn []*FileChurn, funcs []*Function) []*Hotspot {
	complexity := map[string]int{}
	for _, f := range funcs {
		complexity[f.File] += f.Complexity
	}
	var out []*Hotspot
	for _, c := range churn {
		cx := complexity[c.File]
		if cx == 0 {
			continue
		}
		out = append(out, &Hotspot{File: c.File, Commits: c.Commits, Complexity: cx, Score: c.Commits * cx})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].File < out[j].File
	})
	return out
}

// Packages maps Go files to their package's test scores.
type Packages struct {
	// Modules are the Go modules' directories, relative to the repo root.
	Modules []string
	scores  map[string]*PackageScore
}

func NewPackages(modules []string, scores []*PackageScore) *Packages {
	p := &Packages{Modules: modules, scores: map[string]*PackageScore{}}
	for _, s := range scores {
		p.scores[s.Module+"\x00"+s.Package] = s
	}
	return p
}

// Of returns the module and package (as the baselines name it: "." or
// "./dir") of a repo-relative Go file, and ok false when no module holds it.
func (p *Packages) Of(file string) (module, pkg string, ok bool) {
	best := -1
	// The innermost module holding the file: a nested module's files are
	// under the root's directory too.
	for _, m := range p.Modules {
		depth := 0
		if m != "." {
			if !strings.HasPrefix(file, m+"/") {
				continue
			}
			depth = len(m)
		}
		if depth > best {
			best, module = depth, m
		}
	}
	if best < 0 {
		return "", "", false
	}
	rel := strings.TrimPrefix(file, module+"/")
	if module == "." {
		rel = file
	}
	dir := path.Dir(rel)
	if dir == "." {
		return module, ".", true
	}
	return module, "./" + dir, true
}

// Score returns the package's scores, or an empty one when neither baseline
// has it.
func (p *Packages) Score(module, pkg string) *PackageScore {
	if s := p.scores[module+"\x00"+pkg]; s != nil {
		return s
	}
	return &PackageScore{Module: module, Package: pkg}
}

// weakest is the lower of the measured scores; a package with neither
// measured counts as 0, as nothing shows its tests check anything.
func weakest(s *PackageScore) float64 {
	switch {
	case s.Coverage != nil && s.Mutation != nil:
		return min(*s.Coverage, *s.Mutation)
	case s.Coverage != nil:
		return *s.Coverage
	case s.Mutation != nil:
		return *s.Mutation
	}
	return 0
}

// WeakTests ranks the Go source files that changed in the window and whose
// package's weakest score is under WeakFloor: commits times how far short
// of full marks that score is.
func (p *Packages) WeakTests(churn []*FileChurn) []*WeakTest {
	var out []*WeakTest
	for _, c := range churn {
		if !strings.HasSuffix(c.File, ".go") || strings.HasSuffix(c.File, "_test.go") {
			continue
		}
		module, pkg, ok := p.Of(c.File)
		if !ok {
			continue
		}
		s := p.Score(module, pkg)
		w := weakest(s)
		if w >= WeakFloor {
			continue
		}
		out = append(out, &WeakTest{
			File: c.File, Module: module, Package: pkg, Commits: c.Commits,
			Coverage: s.Coverage, Mutation: s.Mutation,
			Score: float64(c.Commits) * (100 - w) / 100,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].File < out[j].File
	})
	return out
}
