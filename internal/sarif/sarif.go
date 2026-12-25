// Package sarif normalises SARIF logs so GitHub code scanning accepts them, and
// reads the findings out of a scan's reports.
package sarif

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// uniqueResultArrays are the properties of a result that the SARIF 2.1.0
// schema declares uniqueItems. upload-sarif validates against that schema
// and rejects the whole log over one duplicate, and govulncheck (v1.7.0 to
// at least v1.11.0) writes the same call stack more than once per result.
var uniqueResultArrays = []string{
	"stacks", "graphs", "graphTraversals", "relatedLocations", "suppressions",
	"attachments", "workItemUris", "fixes", "taxa",
}

// Deduper drops the duplicate items of a log's uniqueItems arrays.
type Deduper struct {
	// Dropped counts the items Dedupe dropped, over every call.
	Dropped int
}

// Dedupe reads one SARIF log from r and writes it to w with each result's
// uniqueItems arrays deduplicated, keeping the first of equal items in
// order. Items are equal when their JSON is, whatever their key order, as
// the schema validator compares them, but for numbers, which compare as
// written: 1 and 1.0 differ here, where the validator calls them equal.
// govulncheck writes only integers, and a kept duplicate fails the upload
// loudly, where a wrongly dropped item would lose data unseen. Everything
// else is written as read, but for object key order and indentation.
func (d *Deduper) Dedupe(r io.Reader, w io.Writer) error {
	dec := json.NewDecoder(r)
	// Numbers stay as written, rather than going through float64.
	dec.UseNumber()
	var log map[string]any
	if err := dec.Decode(&log); err != nil {
		return fmt.Errorf("reading SARIF: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("reading SARIF: trailing data after the log")
	}
	runs, _ := log["runs"].([]any)
	for _, run := range runs {
		if err := d.dedupeRun(run); err != nil {
			return err
		}
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(log); err != nil {
		return fmt.Errorf("writing SARIF: %w", err)
	}
	return nil
}

func (d *Deduper) dedupeRun(run any) error {
	runObj, _ := run.(map[string]any)
	results, _ := runObj["results"].([]any)
	for _, res := range results {
		resObj, ok := res.(map[string]any)
		if !ok {
			continue
		}
		for _, key := range uniqueResultArrays {
			items, ok := resObj[key].([]any)
			if !ok {
				continue
			}
			kept, err := d.unique(items)
			if err != nil {
				return err
			}
			resObj[key] = kept
		}
	}
	return nil
}

func (d *Deduper) unique(items []any) ([]any, error) {
	seen := make(map[string]bool, len(items))
	kept := make([]any, 0, len(items))
	for _, item := range items {
		// encoding/json writes object keys sorted, so equal items have
		// equal encodings whatever order their keys were read in.
		key, err := canonical(item)
		if err != nil {
			return nil, err
		}
		if seen[key] {
			d.Dropped++
			continue
		}
		seen[key] = true
		kept = append(kept, item)
	}
	return kept, nil
}

func canonical(v any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", fmt.Errorf("encoding a SARIF item: %w", err)
	}
	return buf.String(), nil
}
