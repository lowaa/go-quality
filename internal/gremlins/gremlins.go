// Package gremlins reads gremlins JSON reports into mutation scores.
package gremlins

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/lowaa/go-quality/internal/gosrc"
	"github.com/lowaa/go-quality/internal/ratchet"
)

// Counts holds a package's mutants by status. The ratchet counts both timeout
// types as caught for consistency with existing baselines. TimedOut includes
// build time, while RunTimedOut comes from the test binary itself.
type Counts struct {
	Killed, Lived, TimedOut, RunTimedOut int
	// No verdict: NotCovered (no test runs the line), NotViable (it doesn't
	// build), Errored (the tests crashed, were killed or didn't start),
	// Flaky (only under --confirm-kills) and Skipped (a //nomutant directive).
	NotCovered, NotViable, Errored, Flaky, Skipped int
}

// Score counts only the mutants the tests decided; ok is false when there
// were none.
func (c *Counts) Score() (float64, bool) {
	caught := c.Killed + c.TimedOut + c.RunTimedOut
	decided := caught + c.Lived
	if decided == 0 {
		return 0, false
	}
	return 100 * float64(caught) / float64(decided), true
}

type Survivor struct {
	File         string
	Line, Column int
	Type         string
}

func (s *Survivor) String() string {
	return fmt.Sprintf("%s:%d:%d %s", s.File, s.Line, s.Column, s.Type)
}

type Package struct {
	Name      string
	Counts    Counts
	Survivors []*Survivor
}

type Spec struct {
	Package string
	Path    string
}

// ParseSpec reads a PKG=FILE.json flag value.
func ParseSpec(s string) (*Spec, error) {
	pkg, file, ok := strings.Cut(s, "=")
	if !ok || pkg == "" || file == "" {
		return nil, fmt.Errorf("report %q: want PKG=FILE.json", s)
	}
	return &Spec{Package: pkg, Path: file}, nil
}

type Results struct {
	Packages map[string]*Package
}

// schemaVersion is the gremlins report schema read here. gremlins changes it
// only when a field is removed or changes meaning, which could change a score.
const schemaVersion = 1

type report struct {
	SchemaVersion int `json:"schema_version"`
	Files         []struct {
		FileName  string `json:"file_name"`
		Mutations []struct {
			Type   string `json:"type"`
			Status string `json:"status"`
			Line   int    `json:"line"`
			Column int    `json:"column"`
		} `json:"mutations"`
	} `json:"files"`
}

func (r *report) hasMutants() bool {
	for _, f := range r.Files {
		if len(f.Mutations) > 0 {
			return true
		}
	}
	return false
}

type Loader struct {
	ModuleDir string
}

func (l *Loader) Load(specs []*Spec) (*Results, error) {
	res := &Results{Packages: map[string]*Package{}}
	for _, s := range specs {
		name, err := l.packageName(s.Package)
		if err != nil {
			return nil, err
		}
		pkg := res.Packages[name]
		if pkg == nil {
			pkg = &Package{Name: name}
			res.Packages[name] = pkg
		}
		if err := l.readReport(s.Path, pkg); err != nil {
			return nil, err
		}
	}
	return res, nil
}

// packageName normalises PKG to "." or "./dir" and insists it is a directory
// inside the module.
func (l *Loader) packageName(p string) (string, error) {
	clean := path.Clean(strings.TrimPrefix(p, "./"))
	if clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
		return "", fmt.Errorf("package %q is outside the module", p)
	}
	if info, err := os.Stat(filepath.Join(l.ModuleDir, filepath.FromSlash(clean))); err != nil || !info.IsDir() {
		return "", fmt.Errorf("package %q is not a directory in the module", p)
	}
	if clean == "." {
		return ".", nil
	}
	return "./" + clean, nil
}

func (l *Loader) readReport(file string, pkg *Package) error {
	data, err := os.ReadFile(file) // #nosec G304 -- path is supplied by the user on the command line
	if err != nil {
		return fmt.Errorf("report: %w", err)
	}
	var rep report
	if err := json.Unmarshal(data, &rep); err != nil {
		return fmt.Errorf("report %s: %w", file, err)
	}
	if rep.SchemaVersion != schemaVersion {
		return fmt.Errorf("report %s: schema_version %d, want %d: is the pinned gremlins the one this go-quality reads?", file, rep.SchemaVersion, schemaVersion)
	}
	// gremlins writes a report with no mutants for a package it found nothing
	// to mutate in, which would otherwise pass as a package with no score.
	if !rep.hasMutants() {
		return fmt.Errorf("report %s: gremlins found nothing to mutate in %s; take it out of packages.txt", file, pkg.Name)
	}
	dir := strings.TrimPrefix(pkg.Name, "./")
	for _, f := range rep.Files {
		for _, m := range f.Mutations {
			s := &Survivor{File: path.Join(dir, f.FileName), Line: m.Line, Column: m.Column, Type: m.Type}
			if err := pkg.record(m.Status, s); err != nil {
				return fmt.Errorf("report %s: %w", file, err)
			}
		}
	}
	return nil
}

func (p *Package) record(status string, s *Survivor) error {
	switch status {
	case "KILLED":
		p.Counts.Killed++
	case "LIVED":
		p.Counts.Lived++
		p.Survivors = append(p.Survivors, s)
	case "TIMED OUT":
		p.Counts.TimedOut++
	case "RUN TIMED OUT":
		p.Counts.RunTimedOut++
	case "NOT COVERED":
		p.Counts.NotCovered++
	case "NOT VIABLE":
		p.Counts.NotViable++
	case "ERRORED":
		p.Counts.Errored++
	case "FLAKY":
		p.Counts.Flaky++
	case "SKIPPED":
		p.Counts.Skipped++
	default:
		return fmt.Errorf("unknown mutation status %q", status)
	}
	return nil
}

// Scores holds only packages with decided mutants.
func (r *Results) Scores() *ratchet.Scores {
	s := ratchet.NewScores()
	for name, p := range r.Packages {
		if v, ok := p.Counts.Score(); ok {
			s.Packages[name] = v
		}
	}
	return s
}

// AbsentPolicy returns the rule for baseline packages without a score. A
// package that was run but has none had nothing decided, so its tests have
// stopped catching anything; one not run is only stale once its source is
// gone, which keeps a run of a subset fine.
func (r *Results) AbsentPolicy(moduleDir string) func(pkg string) ratchet.AbsentPolicy {
	return func(pkg string) ratchet.AbsentPolicy {
		if _, ran := r.Packages[pkg]; ran {
			return ratchet.AbsentRegression
		}
		if !gosrc.HasSource(moduleDir, pkg) {
			return ratchet.AbsentStale
		}
		return ratchet.AbsentIgnore
	}
}

// Errored lists, by package name, how many mutants ERRORED: they are left out
// of the score, so a package whose tests crash under many mutants scores on
// the rest alone.
func (r *Results) Errored() map[string]int {
	out := map[string]int{}
	for name, p := range r.Packages {
		if p.Counts.Errored > 0 {
			out[name] = p.Counts.Errored
		}
	}
	return out
}

func (r *Results) Unscored() []string {
	var names []string
	for name, p := range r.Packages {
		if _, ok := p.Counts.Score(); !ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

func (r *Results) Survivors() []*Survivor {
	var all []*Survivor
	for _, p := range r.Packages {
		all = append(all, p.Survivors...)
	}
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Column < b.Column
	})
	return all
}
