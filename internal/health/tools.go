package health

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

const (
	toolDeadcode    = "deadcode"
	toolStaticcheck = "staticcheck"
	toolDupl        = "dupl"
	toolGocognit    = "gocognit"

	unusedCheck = "U1000"
)

// ParseDeadcode reads `deadcode -json`: the functions unreachable from any
// main or test, by package. It prints null when there are none.
func ParseDeadcode(r io.Reader, p *Paths) ([]*DeadCode, error) {
	var pkgs []struct {
		Path  string
		Funcs []struct {
			Name     string
			Position struct {
				File string
				Line int
			}
			Generated bool
		}
	}
	if err := json.NewDecoder(r).Decode(&pkgs); err != nil {
		return nil, fmt.Errorf("deadcode output: %w", err)
	}
	var out []*DeadCode
	for _, pkg := range pkgs {
		for _, f := range pkg.Funcs {
			if f.Generated {
				continue
			}
			out = append(out, &DeadCode{
				Location: Location{File: p.Rel(f.Position.File), Line: f.Position.Line},
				Symbol:   pkg.Path + "." + f.Name,
				Message:  "unreachable from any main or test",
				Tool:     toolDeadcode,
			})
		}
	}
	return out, nil
}

// ParseStaticcheck reads `staticcheck -checks U1000 -f json`, one finding
// a line.
func ParseStaticcheck(r io.Reader, p *Paths) ([]*DeadCode, error) {
	var out []*DeadCode
	dec := json.NewDecoder(r)
	for {
		var f struct {
			Code     string
			Message  string
			Location struct {
				File string
				Line int
			}
		}
		err := dec.Decode(&f)
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("staticcheck output: %w", err)
		}
		// It reports a package it can't build as a finding, not an error.
		if f.Code != unusedCheck {
			return nil, fmt.Errorf("staticcheck: %s: %s: %s", p.Rel(f.Location.File), f.Code, f.Message)
		}
		out = append(out, &DeadCode{
			Location: Location{File: p.Rel(f.Location.File), Line: f.Location.Line},
			Message:  f.Code + ": " + f.Message,
			Tool:     toolStaticcheck,
		})
	}
}

var (
	duplGroupRe = regexp.MustCompile(`^found \d+ clones:$`)
	duplCloneRe = regexp.MustCompile(`^\s+(.+):(\d+),(\d+)$`)
)

// ParseDupl reads dupl's text output: a "found N clones:" line, then one
// "  FILE:START,END" line per clone.
func ParseDupl(r io.Reader, p *Paths) ([]*CloneGroup, error) {
	var (
		out []*CloneGroup
		cur *CloneGroup
	)
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		if duplGroupRe.MatchString(line) {
			cur = &CloneGroup{Tool: toolDupl}
			out = append(out, cur)
			continue
		}
		m := duplCloneRe.FindStringSubmatch(line)
		if m == nil {
			cur = nil
			continue
		}
		if cur == nil {
			return nil, fmt.Errorf("dupl output: clone outside a group: %q", line)
		}
		start, _ := strconv.Atoi(m[2])
		end, _ := strconv.Atoi(m[3])
		cur.add(&Location{File: p.Rel(m[1]), Line: start, EndLine: end})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("dupl output: %w", err)
	}
	for _, g := range out {
		if len(g.Clones) == 0 {
			return nil, errors.New("dupl output: a group with no clones")
		}
	}
	return out, nil
}

func (g *CloneGroup) add(l *Location) {
	g.Clones = append(g.Clones, l)
	if n := l.EndLine - l.Line + 1; l.EndLine > 0 && n > g.Lines {
		g.Lines = n
	}
}

// ParseGocognit reads `gocognit -json`: every function's cognitive
// complexity.
func ParseGocognit(r io.Reader, p *Paths) ([]*Function, error) {
	var stats []struct {
		PkgName    string
		FuncName   string
		Complexity int
		Pos        struct {
			Filename string
			Line     int
		}
	}
	if err := json.NewDecoder(r).Decode(&stats); err != nil {
		return nil, fmt.Errorf("gocognit output: %w", err)
	}
	out := make([]*Function, 0, len(stats))
	for _, s := range stats {
		out = append(out, &Function{
			Location:   Location{File: p.Rel(s.Pos.Filename), Line: s.Pos.Line},
			Name:       strings.TrimPrefix(s.PkgName+"."+s.FuncName, "."),
			Complexity: s.Complexity,
			Tool:       toolGocognit,
		})
	}
	return out, nil
}
