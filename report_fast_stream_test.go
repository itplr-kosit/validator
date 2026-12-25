package validator

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestCheckReport(t *testing.T) {
	v := loadTest(t)
	for _, test := range []struct {
		file string
		want Recommendation
	}{
		{"simple.xml", Acceptable},
		{"simple-schematron-invalid.xml", Acceptable},
		{"foo-schematron-invalid.xml", Reject},
		{"simple-schema-invalid.xml", Reject},
		{"unknown.xml", Reject},
		{"simple-not-wellformed.xml", Undefined},
	} {
		in := Input{Name: test.file, Data: readTest(t, simple+"input/"+test.file), SinglePass: true}
		report, decision := v.CheckReport(in)
		if decision != test.want || len(report) == 0 {
			t.Errorf("%s: got %s with %d report bytes, want %s and a report", test.file, decision, len(report), test.want)
		}
	}
}

func TestStreamedDocumentTable(t *testing.T) {
	for _, raw := range []string{
		mixedInvoice,
		`<ä a="" b="&lt;&amp;&quot;&#xD;">&#xD;&amp;&lt;&gt;<![CDATA[ã]]><空/><t> </t></ä>`,
		"<root>" + strings.Repeat("<item/>", 10001) + "</root>",
	} {
		doc, err := parse([]byte(`<table xmlns="http://www.w3.org/1999/xhtml" class="document"/>`), "")
		if err != nil {
			t.Fatal(err)
		}
		original, err := parse([]byte(raw), "")
		if err != nil {
			t.Fatal(err)
		}
		table := documentTable{doc: doc, table: doc.DocumentElement()}
		got := serializeInvoiceReport(doc, table.table, original.DocumentElement(), len(raw))
		if table.table.FirstChild() != nil {
			t.Fatal("serializing rows modified the table")
		}
		table.row(original.DocumentElement(), 1)
		if table.err != nil {
			t.Fatal(table.err)
		}
		if want := serialize(doc); !bytes.Equal(got, want) {
			t.Fatalf("streamed rows differ from DOM for %q", raw[:min(len(raw), 60)])
		}
	}
}

func TestStreamedAcceptanceGate(t *testing.T) {
	const uri = "http://www.xoev.de/de/validator/varl/1"
	const path = "/rep:report/rep:assessment[1]/rep:accept[1]"
	for _, tc := range []struct {
		expr, ns string
		want     bool
	}{
		{path, uri, true},
		{path, "urn:another", false},
		{path + "[.//*[local-name()='tr']]", uri, false},
		{"", uri, false},
	} {
		def := &Scenario{AcceptMatch: tc.expr, Namespaces: []Namespace{{Prefix: "rep", URI: tc.ns}}}
		s := &compiledScenario{definition: def}
		if tc.expr != "" {
			var err error
			s.accept, err = compileXPath(tc.expr, map[string]string{"rep": tc.ns})
			if err != nil {
				t.Fatal(err)
			}
		}
		if s.canStreamRows() != tc.want {
			t.Errorf("unexpected gate for %q, namespace %q", tc.expr, tc.ns)
		}
	}
}

// Use a fixed timestamp for both complete validation runs. Compare every
// report byte and the acceptance outcome with the normal, public DOM path.
func TestRepositoryCheckReportParity(t *testing.T) {
	v, inputs := repositoryInputs(t)
	now := time.Date(2026, 1, 2, 3, 4, 5, 6000000, time.UTC)
	streamed := 0
	var sample Input
	var checkedCustom bool
	for _, in := range inputs {
		in.SinglePass = true
		in.OmitReportInput = true
		want := v.checkInput(in, now, nil)
		var stream reportStream
		got := v.checkInput(in, now, &stream)
		if !bytes.Equal(got.Report, want.Report) || got.Recommendation != want.Recommendation || got.IsProcessingSuccessful() != want.IsProcessingSuccessful() {
			t.Errorf("%s: report or decision differs from DOM path", in.Name)
		}
		if stream.result != nil {
			if !bytes.Contains(got.Report, []byte(`<tr class="row"`)) {
				t.Errorf("%s: missing invoice rows", in.Name)
			}
			if streamed == 0 {
				sample = in
			}
			if !checkedCustom && want.IsSchemaValid() && want.IsProcessingSuccessful() {
				s := v.selectScenario(context.Background(), stream.invoice)
				checkTableAcceptance(t, v, s, in)
				checkedCustom = true
			}
			streamed++
		}
		stream.release()
	}
	t.Logf("%d report comparisons, %d streamed tables", len(inputs), streamed)
	if streamed > 0 {
		// Hold returned byte slices across concurrent requests. Reusing the
		// temporary document slabs must never overwrite a prior response.
		for i := range 4 {
			in := sample
			in.Name = fmt.Sprintf("retained-%d.xml", i)
			t.Run(in.Name, func(t *testing.T) {
				t.Parallel()
				report, decision := v.CheckReport(in)
				want := bytes.Clone(report)
				if !bytes.Contains(report, []byte(in.Name)) {
					t.Fatal("missing document reference")
				}
				for range 3 {
					next, rec := v.CheckReport(in)
					if rec != decision || !bytes.Contains(next, []byte(in.Name)) || !bytes.Equal(report, want) {
						t.Fatal("reports are not independent")
					}
				}
			})
		}
	}
}

// A changed XPath that needs the rows must still see the complete DOM,
// even when CheckReport is used with the supported report stylesheet.
func checkTableAcceptance(t *testing.T, v *Validator, scenario *compiledScenario, in Input) {
	t.Helper()
	def := *scenario.definition
	def.AcceptMatch = `exists(//*[local-name()='table' and @class='document']/*[local-name()='tr'])`
	s := *scenario
	s.definition = &def
	var err error
	s.accept, err = compileXPath(def.AcceptMatch, nil)
	if err != nil {
		t.Fatal(err)
	}
	custom := *v
	custom.scenarios = []*compiledScenario{&s}
	if report, rec := custom.CheckReport(in); rec != Acceptable || !bytes.Contains(report, []byte(`<tr class="row"`)) {
		t.Errorf("table-dependent acceptance returned %s for %s", rec, in.Name)
	}
}
