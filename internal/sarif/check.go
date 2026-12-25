package sarif

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

// Finding is one result of a report.
type Finding struct {
	Report   string // the report's file name
	Tool     string
	Rule     string
	Level    string
	Location string
	Message  string // its first line
}

// String is the finding on one line, with a - for what the report left out.
func (f *Finding) String() string {
	return fmt.Sprintf("%s: %s %s [%s] %s: %s", f.Report,
		orDash(f.Tool), orDash(f.Rule), orDash(f.Level), orDash(f.Location), orDash(f.Message))
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// Checker reads the reports a scan wrote.
type Checker struct {
	// Reports is the directory that holds them, as *.sarif.
	Reports fs.FS
}

// Findings returns every result in the reports, whatever its level. A scanner
// that broke may leave no report, or one without a run, and neither may read
// as clean: both are errors.
func (c *Checker) Findings() ([]Finding, error) {
	names, err := fs.Glob(c.Reports, "*.sarif")
	if err != nil {
		return nil, fmt.Errorf("listing the reports: %w", err)
	}
	if len(names) == 0 {
		return nil, errors.New("no SARIF reports")
	}
	var findings []Finding
	for _, name := range names {
		found, err := c.read(name)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		findings = append(findings, found...)
	}
	return findings, nil
}

// checkedLog is the part of a SARIF 2.1.0 log a Finding is made from.
type checkedLog struct {
	Runs []struct {
		Tool struct {
			Driver struct {
				Name string `json:"name"`
			} `json:"driver"`
		} `json:"tool"`
		Results []checkedResult `json:"results"`
	} `json:"runs"`
}

type checkedResult struct {
	RuleID  string `json:"ruleId"`
	Level   string `json:"level"`
	Message struct {
		Text string `json:"text"`
	} `json:"message"`
	Locations []checkedLocation `json:"locations"`
}

type checkedLocation struct {
	PhysicalLocation struct {
		ArtifactLocation struct {
			URI string `json:"uri"`
		} `json:"artifactLocation"`
		Region struct {
			StartLine int `json:"startLine"`
		} `json:"region"`
	} `json:"physicalLocation"`
	LogicalLocations []struct {
		FullyQualifiedName string `json:"fullyQualifiedName"`
	} `json:"logicalLocations"`
}

func (c *Checker) read(name string) ([]Finding, error) {
	raw, err := fs.ReadFile(c.Reports, name)
	if err != nil {
		return nil, err
	}
	var log checkedLog
	if err := json.Unmarshal(raw, &log); err != nil {
		return nil, fmt.Errorf("reading SARIF: %w", err)
	}
	if len(log.Runs) == 0 {
		return nil, errors.New("no runs, so not a scan's report")
	}
	var findings []Finding
	for i := range log.Runs {
		run := &log.Runs[i]
		for j := range run.Results {
			res := &run.Results[j]
			message, _, _ := strings.Cut(res.Message.Text, "\n")
			findings = append(findings, Finding{
				Report:   name,
				Tool:     run.Tool.Driver.Name,
				Rule:     res.RuleID,
				Level:    res.Level,
				Location: res.location(),
				Message:  message,
			})
		}
	}
	return findings, nil
}

// location is where the result's first location is: a file and line, or, for
// a tool that scans something other than files, its logical name.
func (r *checkedResult) location() string {
	if len(r.Locations) == 0 {
		return ""
	}
	loc := &r.Locations[0]
	if uri := loc.PhysicalLocation.ArtifactLocation.URI; uri != "" {
		if line := loc.PhysicalLocation.Region.StartLine; line > 0 {
			return fmt.Sprintf("%s:%d", uri, line)
		}
		return uri
	}
	if len(loc.LogicalLocations) > 0 {
		return loc.LogicalLocations[0].FullyQualifiedName
	}
	return ""
}
