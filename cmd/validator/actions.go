package main

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/itplr-kosit/validator"
)

func (c *command) reportName(base string) string {
	if ext := filepath.Ext(base); strings.EqualFold(ext, ".xml") {
		base = strings.TrimSuffix(base, ext)
	}
	if c.prefix != "" {
		base = c.prefix + "-" + base
	}
	if c.postfix != "" {
		base += "-" + c.postfix
	} else if c.prefix == "" {
		base += "-report"
	}
	return base + ".xml"
}

func (c *command) writeResult(dir *os.Root, r *validator.Result, assertions *assertionSet) error {
	file := filepath.Base(r.Name)
	base := strings.TrimSuffix(file, filepath.Ext(file))
	c.log("INFO", "Checking content of %s", r.Name)
	if r.Scenario != "" {
		c.log("INFO", "Scenario %s identified for %s", r.Scenario, r.Name)
	}
	for _, issue := range r.WellformednessErrors {
		fmt.Fprintln(c.stderr, issue.Message)
	}

	write := func(name string, data []byte) error {
		c.log("INFO", "Serializing result to %s", filepath.Join(c.outputDir, name))
		return dir.WriteFile(name, data, 0644)
	}
	if len(r.Report) != 0 {
		if c.html {
			for _, html := range r.HTML() {
				if err := write(base+"-"+html.Type+".html", html.Content); err != nil {
					return err
				}
			}
		}
		if err := write(c.reportName(base), r.Report); err != nil {
			return err
		}
	}
	if c.serializeInput && len(r.ReportInput) != 0 {
		if err := write(base+"-reportInput.xml", r.ReportInput); err != nil {
			return err
		}
	}
	if c.printReport && len(r.Report) != 0 {
		fmt.Fprintln(c.stdout, string(r.Report))
	}
	if assertions != nil {
		if err := c.verify(r, base, assertions); err != nil {
			return err
		}
	}
	if c.memory && levels[c.logLevel] <= levels["INFO"] {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		c.log("INFO", "free memory: %dMB; allocated memory: %dMB", m.HeapIdle>>20, m.Alloc>>20)
		c.log("INFO", "total memory: %dMB", m.Sys>>20)
	}
	return nil
}

type assertion struct {
	Document    string `xml:"report-doc,attr"`
	Test        string `xml:"test,attr"`
	Description string `xml:",chardata"`
}

type assertionSet struct {
	missing     error
	namespaces  map[string]string
	documents   []string
	byDocument  map[string][]assertion
	run, failed int
}

func loadAssertions(path string) (*assertionSet, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		// In the reference CLI a missing file is detected by the assertion
		// action, after the first XML report has been written.
		return &assertionSet{missing: err}, nil
	}
	if err != nil {
		return nil, err
	}
	if err := validator.ValidateAssertions(data); err != nil {
		return nil, err
	}
	var doc struct {
		Namespaces []validator.Namespace `xml:"namespace"`
		Assertions []assertion           `xml:"assertion"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	set := &assertionSet{namespaces: make(map[string]string), byDocument: make(map[string][]assertion)}
	for _, ns := range doc.Namespaces {
		set.namespaces[ns.Prefix] = strings.TrimSpace(ns.URI)
	}
	for _, a := range doc.Assertions {
		if _, ok := set.byDocument[a.Document]; !ok {
			set.documents = append(set.documents, a.Document)
		}
		set.byDocument[a.Document] = append(set.byDocument[a.Document], a)
	}
	mapOrder(set.documents)
	return set, nil
}

func (c *command) verify(r *validator.Result, base string, set *assertionSet) error {
	c.log("INFO", "Checking assertions for %s", r.Name)
	if set.missing != nil {
		return set.missing
	}
	for _, doc := range set.documents {
		if !strings.HasPrefix(doc, base) && !strings.HasSuffix(base+".xml", doc) {
			continue
		}
		for _, a := range set.byDocument[doc] {
			ok, err := r.Matches(a.Test, set.namespaces)
			if errors.Is(err, validator.ErrInvalidXPath) {
				return fmt.Errorf("Can not compile xpath match expression '%s': %w", a.Test, err)
			}
			if err != nil {
				c.log("ERROR", "Error evaluating assertion %q for %s: %v", a.Test, doc, err)
				ok = false
			}
			set.run++
			if !ok {
				c.log("ERROR", "Assertion mismatch: %s", strings.TrimSpace(a.Description))
				set.failed++
			}
		}
		return nil
	}
	c.log("WARN", "Can not find assertions for %s", base)
	return nil
}
