package health

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"strings"
)

// The kinds of finding a repo's own command may report (README.md, "Health
// report"): each joins the report's section of that kind.
const (
	KindDeadCode    = "dead_code"
	KindDuplication = "duplication"
	KindComplexity  = "complexity"
	KindOther       = "other"
)

// ExtraOutput is what a repo's health command prints on stdout.
type ExtraOutput struct {
	Tool     string          `json:"tool"`
	Findings []*ExtraFinding `json:"findings"`
}

type ExtraFinding struct {
	Kind    string `json:"kind"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	EndLine int    `json:"end_line"`
	// Symbol names the function or export, for dead code and complexity.
	Symbol  string `json:"symbol"`
	Message string `json:"message"`
	// Score is a complexity finding's score; it adds to its file's
	// complexity for the hotspots.
	Score float64 `json:"score"`
	// Related are a duplication finding's other copies.
	Related []*Location `json:"related"`
}

// Sections is the findings of one or more tools, by report section.
type Sections struct {
	DeadCode    []*DeadCode
	Duplication []*CloneGroup
	Complexity  []*Function
	Other       []*Finding
}

// ParseExtra reads and checks a repo command's output. Its file names are
// relative to the repo root.
func ParseExtra(r io.Reader) (*Sections, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var out ExtraOutput
	if err := dec.Decode(&out); err != nil {
		return nil, fmt.Errorf("not the health command contract: %w", err)
	}
	if dec.More() {
		return nil, errors.New("not the health command contract: more than one JSON value")
	}
	if strings.TrimSpace(out.Tool) == "" {
		return nil, fmt.Errorf("no tool named")
	}
	s := &Sections{}
	for i, f := range out.Findings {
		if err := s.add(out.Tool, f); err != nil {
			return nil, fmt.Errorf("%s: finding %d: %w", out.Tool, i, err)
		}
	}
	return s, nil
}

func (s *Sections) add(tool string, f *ExtraFinding) error {
	if f == nil {
		return errors.New("null")
	}
	loc, err := extraLocation(f.File, f.Line, f.EndLine)
	if err != nil {
		return err
	}
	switch f.Kind {
	case KindDeadCode:
		s.DeadCode = append(s.DeadCode, &DeadCode{Location: *loc, Symbol: f.Symbol, Message: f.Message, Tool: tool})
	case KindDuplication:
		g := &CloneGroup{Tool: tool}
		g.add(loc)
		for _, r := range f.Related {
			if r == nil {
				return errors.New("related: null")
			}
			rl, err := extraLocation(r.File, r.Line, r.EndLine)
			if err != nil {
				return fmt.Errorf("related: %w", err)
			}
			g.add(rl)
		}
		s.Duplication = append(s.Duplication, g)
	case KindComplexity:
		if f.Score < 0 || f.Score != math.Trunc(f.Score) {
			return fmt.Errorf("complexity score %v is not a whole number", f.Score)
		}
		s.Complexity = append(s.Complexity, &Function{Location: *loc, Name: f.Symbol, Complexity: int(f.Score), Tool: tool})
	case KindOther:
		s.Other = append(s.Other, &Finding{Location: *loc, Tool: tool, Message: f.Message, Score: f.Score})
	default:
		return fmt.Errorf("unknown kind %q", f.Kind)
	}
	return nil
}

// extraLocation insists on a file inside the repo, so a finding can be
// matched with the file's churn.
func extraLocation(file string, line, end int) (*Location, error) {
	clean := path.Clean(strings.TrimPrefix(file, "./"))
	if file == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
		return nil, fmt.Errorf("file %q is not relative to the repo root", file)
	}
	if line < 0 || end < 0 || (end > 0 && end < line) {
		return nil, fmt.Errorf("%s: bad lines %d-%d", file, line, end)
	}
	return &Location{File: clean, Line: line, EndLine: end}, nil
}

// Merge appends o's findings to s's.
func (s *Sections) Merge(o *Sections) {
	s.DeadCode = append(s.DeadCode, o.DeadCode...)
	s.Duplication = append(s.Duplication, o.Duplication...)
	s.Complexity = append(s.Complexity, o.Complexity...)
	s.Other = append(s.Other, o.Other...)
}
