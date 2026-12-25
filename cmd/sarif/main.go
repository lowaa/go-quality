// Command sarif works on the SARIF logs scan.sh writes: dedupe normalises
// one for GitHub code scanning, and check fails when any has a finding.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/lowaa/go-quality/internal/sarif"
)

const usage = `usage:
  sarif dedupe < IN.sarif > OUT.sarif
  sarif check DIR    exits 1 when a *.sarif in DIR has a result, 2 when DIR has none or one can't be read`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	switch {
	case len(args) == 1 && args[0] == "dedupe":
		return dedupe(stdin, stdout, stderr)
	case len(args) == 2 && args[0] == "check":
		return check(args[1], stdout, stderr)
	default:
		_, _ = fmt.Fprintln(stderr, usage)
		return 2
	}
}

func dedupe(stdin io.Reader, stdout, stderr io.Writer) int {
	d := &sarif.Deduper{}
	if err := d.Dedupe(stdin, stdout); err != nil {
		_, _ = fmt.Fprintln(stderr, "sarif:", err)
		return 1
	}
	if d.Dropped > 0 {
		_, _ = fmt.Fprintf(stderr, "sarif: dropped %d duplicate items\n", d.Dropped)
	}
	return 0
}

func check(dir string, stdout, stderr io.Writer) int {
	findings, err := (&sarif.Checker{Reports: os.DirFS(dir)}).Findings()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "sarif: checking %s: %v\n", dir, err)
		return 2
	}
	for i := range findings {
		_, _ = fmt.Fprintln(stdout, &findings[i])
	}
	if len(findings) > 0 {
		_, _ = fmt.Fprintf(stderr, "sarif: %d finding(s) in %s\n", len(findings), dir)
		return 1
	}
	_, _ = fmt.Fprintf(stderr, "sarif: no findings in %s\n", dir)
	return 0
}
