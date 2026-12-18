package health

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lowaa/go-quality/internal/ratchet"
)

// The raw directory scripts/health.sh fills and Builder reads:
//
//	head                    the commit reported on
//	errors                  one line per collector that broke
//	git.log                 the window's history (CommitMarker)
//	modules/N/dir           a Go module's directory, relative to the repo
//	modules/N/deadcode.json, staticcheck.json, dupl.txt, gocognit.json
//	modules/N/coverage.updated, mutation.updated
//	                        when each baseline was last committed
//	extra/N.name, extra/N.json
//	                        a repo command and what it printed
//
// A tool's file is missing when the tool broke, which errors says.
const (
	rawHead     = "head"
	rawErrors   = "errors"
	rawGitLog   = "git.log"
	rawModules  = "modules"
	rawExtra    = "extra"
	rawDir      = "dir"
	updatedExt  = ".updated"
	coverageRel = "quality_baseline/coverage.txt"
	mutationRel = "mutation_baseline/score.txt"
)

type Builder struct {
	// Repo is the repo root, absolute.
	Repo string
	// Raw is the directory health.sh collected the tools' output in.
	Raw        string
	WindowDays int
	Now        time.Time
	Coupling   *CouplingOptions

	report   *Report
	sections *Sections
	modules  []string
	scores   []*PackageScore
}

// Build reads everything collected and ranks it. A file that can't be
// parsed is an error in the report, not a failure: the rest still counts.
func (b *Builder) Build() (*Report, error) {
	b.report = &Report{SchemaVersion: SchemaVersion, GeneratedAt: b.Now.UTC(), WindowDays: b.WindowDays}
	b.sections = &Sections{}
	head, err := b.readOptional(rawHead)
	if err != nil {
		return nil, err
	}
	b.report.Head = strings.TrimSpace(head)
	errs, err := b.readOptional(rawErrors)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(errs, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			b.report.Errors = append(b.report.Errors, line)
		}
	}
	if err := b.readModules(); err != nil {
		return nil, err
	}
	if err := b.readExtra(); err != nil {
		return nil, err
	}
	b.rank()
	return b.report, nil
}

func (b *Builder) fail(format string, args ...any) {
	b.report.Errors = append(b.report.Errors, fmt.Sprintf(format, args...))
}

func (b *Builder) readOptional(rel string) (string, error) {
	data, err := os.ReadFile(filepath.Join(b.Raw, filepath.FromSlash(rel))) // #nosec G304 -- under the raw directory health.sh made
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("raw output: %w", err)
	}
	return string(data), nil
}

// numbered lists a directory's entries in the order of their leading
// number, which is the order health.sh ran them in.
func (b *Builder) numbered(rel, suffix string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(b.Raw, rel))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("raw output: %w", err)
	}
	var names []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), suffix) {
			names = append(names, strings.TrimSuffix(e.Name(), suffix))
		}
	}
	sort.Slice(names, func(i, j int) bool {
		a, _ := strconv.Atoi(names[i])
		c, _ := strconv.Atoi(names[j])
		return a < c
	})
	return names, nil
}

type parser[T any] func(r io.Reader, p *Paths) ([]T, error)

// parseRaw parses one tool's output file, recording a parse failure in the
// report. A missing file is the tool having broken, already recorded.
func parseRaw[T any](b *Builder, rel string, p *Paths, parse parser[T]) []T {
	f, err := os.Open(filepath.Join(b.Raw, filepath.FromSlash(rel))) // #nosec G304 -- under the raw directory health.sh made
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		b.fail("%s: %v", rel, err)
		return nil
	}
	defer func() { _ = f.Close() }()
	out, err := parse(f, p)
	if err != nil {
		b.fail("module %s: %v", p.Module, err)
		return nil
	}
	return out
}

func (b *Builder) readModules() error {
	ns, err := b.numbered(rawModules, "")
	if err != nil {
		return err
	}
	for _, n := range ns {
		base := path.Join(rawModules, n)
		dir, err := b.readOptional(path.Join(base, rawDir))
		if err != nil {
			return err
		}
		p := &Paths{Repo: b.Repo, Module: path.Clean(strings.TrimSpace(dir))}
		b.modules = append(b.modules, p.Module)
		b.sections.DeadCode = append(b.sections.DeadCode, parseRaw(b, path.Join(base, "deadcode.json"), p, ParseDeadcode)...)
		b.sections.DeadCode = append(b.sections.DeadCode, parseRaw(b, path.Join(base, "staticcheck.json"), p, ParseStaticcheck)...)
		b.sections.Duplication = append(b.sections.Duplication, parseRaw(b, path.Join(base, "dupl.txt"), p, ParseDupl)...)
		b.sections.Complexity = append(b.sections.Complexity, parseRaw(b, path.Join(base, "gocognit.json"), p, ParseGocognit)...)
		if err := b.readBaselines(base, p.Module); err != nil {
			return err
		}
	}
	return nil
}

// readBaselines takes a module's coverage and mutation scores from its
// committed baselines, and when each was last committed.
func (b *Builder) readBaselines(base, module string) error {
	byPkg := map[string]*PackageScore{}
	for _, src := range []struct {
		kind, rel string
		set       func(s *PackageScore, v float64)
	}{
		{"coverage", coverageRel, func(s *PackageScore, v float64) { s.Coverage = &v }},
		{"mutation", mutationRel, func(s *PackageScore, v float64) { s.Mutation = &v }},
	} {
		file := path.Join(module, src.rel)
		bl, err := ratchet.ReadBaseline(filepath.Join(b.Repo, filepath.FromSlash(file)))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			b.fail("%v", err)
			continue
		}
		updated, err := b.readOptional(path.Join(base, src.kind+updatedExt))
		if err != nil {
			return err
		}
		if updated = strings.TrimSpace(updated); updated == "" {
			updated = "unknown"
		}
		b.report.TestSources = append(b.report.TestSources, &TestSource{Kind: src.kind, File: file, Updated: updated})
		for pkg, v := range bl.Scores.Packages {
			s := byPkg[pkg]
			if s == nil {
				s = &PackageScore{Module: module, Package: pkg}
				byPkg[pkg] = s
			}
			src.set(s, v)
		}
	}
	for _, s := range byPkg {
		b.scores = append(b.scores, s)
	}
	return nil
}

func (b *Builder) readExtra() error {
	ns, err := b.numbered(rawExtra, ".json")
	if err != nil {
		return err
	}
	for _, n := range ns {
		name, err := b.readOptional(path.Join(rawExtra, n+".name"))
		if err != nil {
			return err
		}
		name = strings.TrimSpace(name)
		f, err := os.Open(filepath.Join(b.Raw, rawExtra, n+".json")) // #nosec G304 -- under the raw directory health.sh made
		if err != nil {
			return fmt.Errorf("raw output: %w", err)
		}
		s, err := ParseExtra(f)
		_ = f.Close()
		if err != nil {
			b.fail("%s: %v", name, err)
			continue
		}
		b.sections.Merge(s)
	}
	return nil
}

// exists keeps churn to files still in the tree: a deleted file is no
// longer anyone's to fix.
func (b *Builder) exists(file string) bool {
	info, err := os.Stat(filepath.Join(b.Repo, filepath.FromSlash(file)))
	return err == nil && info.Mode().IsRegular()
}

func (b *Builder) rank() {
	r, s := b.report, b.sections
	sortDeadCode(s.DeadCode)
	sortClones(s.Duplication)
	sortFunctions(s.Complexity)
	r.DeadCode, r.Duplication, r.Complexity, r.Other = s.DeadCode, s.Duplication, s.Complexity, s.Other

	sort.Slice(b.scores, func(i, j int) bool {
		if b.scores[i].Module != b.scores[j].Module {
			return b.scores[i].Module < b.scores[j].Module
		}
		return b.scores[i].Package < b.scores[j].Package
	})
	r.TestStrength = b.scores

	if hist := b.history(); hist != nil {
		r.Churn = hist.Churn(b.exists)
		r.Coupling = hist.Coupling(b.Coupling, b.exists)
	}
	r.Hotspots = Hotspots(r.Churn, r.Complexity)
	r.WeakTests = NewPackages(b.modules, b.scores).WeakTests(r.Churn)
	r.fillEmpty()
}

func (b *Builder) history() *History {
	f, err := os.Open(filepath.Join(b.Raw, rawGitLog)) // #nosec G304 -- under the raw directory health.sh made
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		b.fail("%s: %v", rawGitLog, err)
		return nil
	}
	defer func() { _ = f.Close() }()
	h, err := ParseGitLog(f)
	if err != nil {
		b.fail("%v", err)
		return nil
	}
	return h
}

func sortDeadCode(d []*DeadCode) {
	sort.SliceStable(d, func(i, j int) bool { return d[i].Location.less(&d[j].Location) })
}

// sortClones puts the longest copies first.
func sortClones(g []*CloneGroup) {
	for _, c := range g {
		sort.Slice(c.Clones, func(i, j int) bool { return c.Clones[i].less(c.Clones[j]) })
	}
	sort.SliceStable(g, func(i, j int) bool {
		if g[i].Lines != g[j].Lines {
			return g[i].Lines > g[j].Lines
		}
		return g[i].Clones[0].less(g[j].Clones[0])
	})
}

// sortFunctions puts the most complex first.
func sortFunctions(f []*Function) {
	sort.SliceStable(f, func(i, j int) bool {
		if f[i].Complexity != f[j].Complexity {
			return f[i].Complexity > f[j].Complexity
		}
		return f[i].Location.less(&f[j].Location)
	})
}

func (l *Location) less(o *Location) bool {
	if l.File != o.File {
		return l.File < o.File
	}
	return l.Line < o.Line
}

// fillEmpty makes every empty section [] rather than null, so a reader can
// tell "none" from a schema it doesn't know.
func (r *Report) fillEmpty() {
	r.Errors = nonNil(r.Errors)
	r.TestSources = nonNil(r.TestSources)
	r.TestStrength = nonNil(r.TestStrength)
	r.Hotspots = nonNil(r.Hotspots)
	r.WeakTests = nonNil(r.WeakTests)
	r.DeadCode = nonNil(r.DeadCode)
	r.Duplication = nonNil(r.Duplication)
	r.Complexity = nonNil(r.Complexity)
	r.Churn = nonNil(r.Churn)
	r.Coupling = nonNil(r.Coupling)
	r.Other = nonNil(r.Other)
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
