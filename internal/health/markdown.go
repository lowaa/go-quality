package health

import (
	"fmt"
	"io"
	"strings"
)

// How much of each section the summary shows; health.json has it all.
const (
	mdTop      = 10
	mdLongList = 30
)

// MarkdownWriter writes the report's readable summary.
type MarkdownWriter struct {
	w   io.Writer
	err error
}

func NewMarkdownWriter(w io.Writer) *MarkdownWriter {
	return &MarkdownWriter{w: w}
}

func (m *MarkdownWriter) printf(format string, args ...any) {
	if m.err == nil {
		_, m.err = fmt.Fprintf(m.w, format, args...)
	}
}

// Write writes the summary, returning the first write error.
func (m *MarkdownWriter) Write(r *Report) error {
	m.header(r)
	m.hotspots(r)
	m.weakTests(r)
	m.unmutated(r)
	m.deadCode(r)
	m.duplication(r)
	m.complexity(r)
	m.coupling(r)
	m.testStrength(r)
	m.other(r)
	return m.err
}

func (m *MarkdownWriter) header(r *Report) {
	m.printf("# Repo health\n\n")
	m.printf("Commit `%s`, %s. Churn over the last %d days. Report-only: nothing here fails a gate. Every list in full is in `health.json` (schema %d).\n\n",
		orDash(r.Head), r.GeneratedAt.Format("2006-01-02 15:04 MST"), r.WindowDays, r.SchemaVersion)
	if len(r.Errors) > 0 {
		m.printf("**Incomplete:** these collectors broke, so their sections are partial:\n\n")
		for _, e := range r.Errors {
			m.printf("- %s\n", e)
		}
		m.printf("\n")
	}
}

// section writes a heading, then the line for an empty section or the
// count shown of the total.
func (m *MarkdownWriter) section(title string, total, shown int, empty string) bool {
	m.printf("## %s\n\n", title)
	if total == 0 {
		m.printf("%s\n\n", empty)
		return false
	}
	if shown < total {
		m.printf("The top %d of %d.\n\n", shown, total)
	}
	return true
}

func (m *MarkdownWriter) hotspots(r *Report) {
	n := min(len(r.Hotspots), mdTop)
	if !m.section("Hotspots", len(r.Hotspots), n, "None: no complex file changed in the window.") {
		return
	}
	m.printf("Files that change often and are complex: commits × total cognitive complexity.\n\n")
	m.printf("| File | Commits | Complexity | Score |\n|---|--:|--:|--:|\n")
	for _, h := range r.Hotspots[:n] {
		m.printf("| `%s` | %d | %d | %d |\n", h.File, h.Commits, h.Complexity, h.Score)
	}
	m.printf("\n")
}

func (m *MarkdownWriter) weakTests(r *Report) {
	n := min(len(r.WeakTests), mdTop)
	if !m.section("Weakest-tested hot code", len(r.WeakTests), n, fmt.Sprintf("None: every Go file that changed in the window is in a package scoring at least %.0f%%.", WeakFloor)) {
		return
	}
	m.printf("Go files that changed in the window, in packages whose weaker score is under %.0f%%: commits × (100 − that score) / 100. A dash is not measured, and counts as 0.\n\n", WeakFloor)
	m.printf("| File | Package | Commits | Coverage | Mutation | Score |\n|---|---|--:|--:|--:|--:|\n")
	for _, w := range r.WeakTests[:n] {
		m.printf("| `%s` | `%s` | %d | %s | %s | %.1f |\n", w.File, pkgLabel(w.Module, w.Package), w.Commits, pct(w.Coverage), pct(w.Mutation), w.Score)
	}
	m.printf("\n")
}

// unmutated names the packages with a coverage score and no mutation score:
// the weak-tests ranking can't rank a score that was never measured, and in
// the test-strength table they are only a dash.
func (m *MarkdownWriter) unmutated(r *Report) {
	var pkgs []*PackageScore
	for _, s := range r.TestStrength {
		if s.Coverage != nil && s.Mutation == nil {
			pkgs = append(pkgs, s)
		}
	}
	n := min(len(pkgs), mdLongList)
	if !m.section("Not mutation-tested", len(pkgs), n, "None: every package with a coverage score has a mutation score.") {
		return
	}
	m.printf("Packages with a coverage score and no mutation score, so nothing measures whether their tests would notice a fault. `mutation_baseline/packages.txt` lists the packages mutated.\n\n")
	for _, s := range pkgs[:n] {
		m.printf("- `%s`: coverage %s\n", pkgLabel(s.Module, s.Package), pct(s.Coverage))
	}
	m.printf("\n")
}

func (m *MarkdownWriter) deadCode(r *Report) {
	n := min(len(r.DeadCode), mdLongList)
	if !m.section("Dead code", len(r.DeadCode), n, "None found.") {
		return
	}
	for _, d := range r.DeadCode[:n] {
		m.printf("- `%s` %s%s (%s)\n", d.Location.String(), symbolOr(d.Symbol), d.Message, d.Tool)
	}
	m.printf("\n")
}

func symbolOr(s string) string {
	if s == "" {
		return ""
	}
	return "`" + s + "`: "
}

func (m *MarkdownWriter) duplication(r *Report) {
	n := min(len(r.Duplication), mdLongList)
	if !m.section("Duplicates", len(r.Duplication), n, "None found.") {
		return
	}
	for _, g := range r.Duplication[:n] {
		locs := make([]string, len(g.Clones))
		for i, c := range g.Clones {
			locs[i] = "`" + c.String() + "`"
		}
		m.printf("- %d lines, %d copies (%s): %s\n", g.Lines, len(g.Clones), g.Tool, strings.Join(locs, ", "))
	}
	m.printf("\n")
}

func (m *MarkdownWriter) complexity(r *Report) {
	n := min(len(r.Complexity), mdTop)
	if !m.section("Most complex functions", len(r.Complexity), n, "None measured.") {
		return
	}
	m.printf("| Function | Where | Complexity |\n|---|---|--:|\n")
	for _, f := range r.Complexity[:n] {
		m.printf("| `%s` | `%s` | %d |\n", f.Name, f.Location.String(), f.Complexity)
	}
	m.printf("\n")
}

func (m *MarkdownWriter) coupling(r *Report) {
	n := min(len(r.Coupling), mdTop)
	if !m.section("Change coupling", len(r.Coupling), n, "None: no files usually changed together in the window.") {
		return
	}
	m.printf("| File | Changes with | Shared commits | Degree |\n|---|---|--:|--:|\n")
	for _, c := range r.Coupling[:n] {
		m.printf("| `%s` | `%s` | %d | %.0f%% |\n", c.A, c.B, c.SharedCommits, 100*c.Degree)
	}
	m.printf("\n")
}

func (m *MarkdownWriter) testStrength(r *Report) {
	m.printf("## Test strength\n\n")
	if len(r.TestSources) == 0 {
		m.printf("No coverage or mutation baseline.\n\n")
		return
	}
	m.printf("From the committed baselines, which `--prune` only raises: each score is at most what was last measured. Last committed:\n\n")
	for _, s := range r.TestSources {
		m.printf("- %s: `%s`, %s\n", s.Kind, s.File, s.Updated)
	}
	m.printf("\n| Package | Coverage | Mutation |\n|---|--:|--:|\n")
	for _, s := range r.TestStrength {
		m.printf("| `%s` | %s | %s |\n", pkgLabel(s.Module, s.Package), pct(s.Coverage), pct(s.Mutation))
	}
	m.printf("\n")
}

func (m *MarkdownWriter) other(r *Report) {
	if len(r.Other) == 0 {
		return
	}
	n := min(len(r.Other), mdLongList)
	m.section("Other findings", len(r.Other), n, "")
	for _, f := range r.Other[:n] {
		m.printf("- `%s` %s (%s)\n", f.Location.String(), f.Message, f.Tool)
	}
	m.printf("\n")
}

func (l *Location) String() string {
	switch {
	case l.Line == 0:
		return l.File
	case l.EndLine > l.Line:
		return fmt.Sprintf("%s:%d-%d", l.File, l.Line, l.EndLine)
	}
	return fmt.Sprintf("%s:%d", l.File, l.Line)
}

func pkgLabel(module, pkg string) string {
	if module == "." {
		return pkg
	}
	return module + " " + pkg
}

func pct(v *float64) string {
	if v == nil {
		return "–"
	}
	return fmt.Sprintf("%.1f%%", *v)
}

func orDash(s string) string {
	if s == "" {
		return "–"
	}
	return s
}
