package schema_test

import (
	"bytes"
	"slices"
	"testing"

	"github.com/itplr-kosit/validator"
)

func TestSchemaDiagnosticsInReports(t *testing.T) {
	v, err := validator.Load(validator.Config{
		Scenarios: "../../src/test/resources/examples/simple/scenarios-with-relative-paths.xml",
	})
	if err != nil {
		t.Fatal(err)
	}
	// The sample report stylesheet copies the report input into the result.
	// Both representations must preserve the same messages as the Go API.
	doc := `<simple xmlns="http://validator.kosit.de/test-sample" xmlns:q="urn:alias"
    xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:xs="http://www.w3.org/2001/XMLSchema">
<content xsi:type="xs:date">aaa
  bbb</content>
<q:Other/><q:Other/>
</simple>`
	r := v.Check("invalid.xml", []byte(doc))
	want := []validator.XMLError{
		{Message: "cvc-datatype-valid.1.2.1: 'aaa\n  bbb' is not a valid value for 'date'.", Severity: "SEVERITY_ERROR", Row: 4, Column: 16},
		{Message: "cvc-type.3.1.3: The value 'aaa\n  bbb' of element 'content' is not valid.", Severity: "SEVERITY_ERROR", Row: 4, Column: 16},
		{Message: "cvc-complex-type.2.4.d: Invalid content was found starting with element 'q:Other'. No child element is expected at this point.", Severity: "SEVERITY_ERROR", Row: 5, Column: 11},
	}
	if !slices.Equal(r.SchemaErrors, want) {
		t.Errorf("got %#v, want %#v", r.SchemaErrors, want)
	}
	for name, report := range map[string][]byte{"reportInput": r.ReportInput, "report": r.Report} {
		for _, issue := range want {
			if !bytes.Contains(report, []byte(issue.Message)) {
				t.Errorf("%s is missing %q", name, issue.Message)
			}
		}
	}
}
