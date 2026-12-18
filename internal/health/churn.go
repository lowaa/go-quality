package health

import (
	"bufio"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// CommitMarker starts each commit in the log ParseGitLog reads:
//
//	git log --no-merges --no-renames --numstat --format='@@@%H%x09%aE'
//
// The author is only counted, never reported.
const CommitMarker = "@@@"

type Commit struct {
	Hash   string
	Author string
	Files  []*FileChange
}

// FileChange is one file's line counts in a commit; a binary file has none.
type FileChange struct {
	Path           string
	Added, Deleted int
}

type History struct {
	Commits []*Commit
}

func ParseGitLog(r io.Reader) (*History, error) {
	h := &History{}
	var cur *Commit
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if rest, ok := strings.CutPrefix(line, CommitMarker); ok {
			hash, author, _ := strings.Cut(rest, "\t")
			cur = &Commit{Hash: hash, Author: author}
			h.Commits = append(h.Commits, cur)
			continue
		}
		if line == "" {
			continue
		}
		if cur == nil {
			return nil, fmt.Errorf("git log line %d: a file before any commit", n)
		}
		fc, err := parseNumstat(line)
		if err != nil {
			return nil, fmt.Errorf("git log line %d: %w", n, err)
		}
		cur.Files = append(cur.Files, fc)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("git log: %w", err)
	}
	return h, nil
}

// parseNumstat reads "ADDED\tDELETED\tPATH", where a binary file has "-"
// for both counts.
func parseNumstat(line string) (*FileChange, error) {
	fields := strings.SplitN(line, "\t", 3)
	if len(fields) != 3 || fields[2] == "" {
		return nil, fmt.Errorf("want ADDED<tab>DELETED<tab>PATH, got %q", line)
	}
	fc := &FileChange{Path: fields[2]}
	if fields[0] == "-" && fields[1] == "-" {
		return fc, nil
	}
	var err error
	if fc.Added, err = strconv.Atoi(fields[0]); err != nil {
		return nil, fmt.Errorf("lines added in %q: %w", line, err)
	}
	if fc.Deleted, err = strconv.Atoi(fields[1]); err != nil {
		return nil, fmt.Errorf("lines deleted in %q: %w", line, err)
	}
	return fc, nil
}

// Churn totals each file's changes, for the files keep accepts (those that
// still exist), most commits first, then most lines changed.
func (h *History) Churn(keep func(file string) bool) []*FileChurn {
	files := map[string]*FileChurn{}
	authors := map[string]map[string]bool{}
	for _, c := range h.Commits {
		for _, f := range c.Files {
			if !keep(f.Path) {
				continue
			}
			fc := files[f.Path]
			if fc == nil {
				fc = &FileChurn{File: f.Path}
				files[f.Path] = fc
				authors[f.Path] = map[string]bool{}
			}
			fc.Commits++
			fc.LinesAdded += f.Added
			fc.LinesDeleted += f.Deleted
			authors[f.Path][c.Author] = true
		}
	}
	out := make([]*FileChurn, 0, len(files))
	for name, fc := range files {
		fc.Authors = len(authors[name])
		out = append(out, fc)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Commits != b.Commits {
			return a.Commits > b.Commits
		}
		if a.LinesChanged() != b.LinesChanged() {
			return a.LinesChanged() > b.LinesChanged()
		}
		return a.File < b.File
	})
	return out
}

// CouplingOptions are the thresholds for change coupling.
type CouplingOptions struct {
	// MinShared is the fewest commits a pair must share.
	MinShared int
	// MinDegree is the least shared/min(commits of either) a pair needs.
	MinDegree float64
	// MaxFiles leaves out commits touching more files than this: a
	// reformat or a rename sweep couples everything with everything.
	MaxFiles int
}

func DefaultCouplingOptions() *CouplingOptions {
	return &CouplingOptions{MinShared: 3, MinDegree: 0.5, MaxFiles: 30}
}

type filePair struct{ a, b string }

// Coupling finds the pairs of files that usually change together, among
// the files keep accepts, strongest first.
func (h *History) Coupling(opts *CouplingOptions, keep func(file string) bool) []*Coupling {
	commits, shared := h.coChanges(opts.MaxFiles, keep)
	var out []*Coupling
	for pair, n := range shared {
		if n < opts.MinShared {
			continue
		}
		degree := float64(n) / float64(min(commits[pair.a], commits[pair.b]))
		if degree >= opts.MinDegree {
			out = append(out, &Coupling{A: pair.a, B: pair.b, SharedCommits: n, Degree: degree})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].stronger(out[j]) })
	return out
}

// coChanges counts, over the commits touching at most maxFiles files, each
// kept file's commits and each pair's shared ones.
func (h *History) coChanges(maxFiles int, keep func(file string) bool) (map[string]int, map[filePair]int) {
	commits := map[string]int{}
	shared := map[filePair]int{}
	for _, c := range h.Commits {
		if len(c.Files) > maxFiles {
			continue
		}
		var names []string
		for _, f := range c.Files {
			if keep(f.Path) {
				names = append(names, f.Path)
			}
		}
		sort.Strings(names)
		for i, a := range names {
			commits[a]++
			for _, b := range names[i+1:] {
				shared[filePair{a, b}]++
			}
		}
	}
	return commits, shared
}

func (c *Coupling) stronger(o *Coupling) bool {
	if c.SharedCommits != o.SharedCommits {
		return c.SharedCommits > o.SharedCommits
	}
	if c.Degree != o.Degree {
		return c.Degree > o.Degree
	}
	if c.A != o.A {
		return c.A < o.A
	}
	return c.B < o.B
}
