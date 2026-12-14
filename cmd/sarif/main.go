// Command sarif normalises a SARIF log for GitHub code scanning: scan.sh
// pipes govulncheck's report through it.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/lowaa/go-quality/internal/sarif"
)

const usage = "usage: sarif dedupe < IN.sarif > OUT.sarif"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) != 1 || args[0] != "dedupe" {
		_, _ = fmt.Fprintln(stderr, usage)
		return 2
	}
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
