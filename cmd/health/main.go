// Command health assembles the repo health report from the raw tool output
// scripts/health.sh collects: health.json and health.md in --out.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/lowaa/go-quality/internal/health"
)

const (
	exitOK         = 0
	exitIncomplete = 1
	exitError      = 2
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, time.Now()))
}

type options struct {
	repo, raw, out string
	windowDays     int
}

func run(args []string, stdout, stderr io.Writer, now time.Time) int {
	opts, err := parseFlags(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "health:", err)
		return exitError
	}
	report, err := (&health.Builder{
		Repo: opts.repo, Raw: opts.raw, WindowDays: opts.windowDays, Now: now,
		Coupling: health.DefaultCouplingOptions(),
	}).Build()
	if err == nil {
		err = write(opts.out, report)
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "health:", err)
		return exitError
	}
	_, _ = fmt.Fprintf(stdout, "health: wrote %s and %s\n", filepath.Join(opts.out, "health.json"), filepath.Join(opts.out, "health.md"))
	if len(report.Errors) > 0 {
		_, _ = fmt.Fprintf(stderr, "health: the report is incomplete: %d collector(s) broke; see its errors\n", len(report.Errors))
		return exitIncomplete
	}
	return exitOK
}

func parseFlags(args []string, stderr io.Writer) (*options, error) {
	o := &options{}
	fs := flag.NewFlagSet("health", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.repo, "repo", "", "repo root")
	fs.StringVar(&o.raw, "raw", "", "directory of raw tool output, from health.sh")
	fs.StringVar(&o.out, "out", "", "directory to write health.json and health.md to")
	fs.IntVar(&o.windowDays, "window-days", 90, "the churn window the git log covers, in days")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if o.repo == "" || o.raw == "" || o.out == "" {
		return nil, errors.New("--repo, --raw and --out are required")
	}
	if fs.NArg() > 0 {
		return nil, fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	repo, err := filepath.Abs(o.repo)
	if err != nil {
		return nil, fmt.Errorf("--repo: %w", err)
	}
	o.repo = repo
	return o, nil
}

func write(dir string, r *health.Report) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("report directory: %w", err)
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return fmt.Errorf("encode report: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "health.json"), append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("write report: %w", err)
	}
	f, err := os.Create(filepath.Join(dir, "health.md")) // #nosec G304 -- the report directory the caller names
	if err != nil {
		return fmt.Errorf("write summary: %w", err)
	}
	if err := health.NewMarkdownWriter(f).Write(r); err != nil {
		_ = f.Close()
		return fmt.Errorf("write summary: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("write summary: %w", err)
	}
	return nil
}
