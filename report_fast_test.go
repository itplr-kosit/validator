package validator

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/lestrrat-go/helium"
)

const mixedInvoice = `<i:doc xmlns:i="urn:invoice" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:xs="http://www.w3.org/2001/XMLSchema" xsi:schemaLocation="urn:invoice ignored.xsd" xml:lang="de" i:code="A&amp;&lt;"> before <![CDATA[<&]]><i:line/><i:line xsi:type="xs:base64Binary">QUJD</i:line><!-- ignored --> after <?x ignored?></i:doc>`

func TestDocumentTable(t *testing.T) {
	original, err := parse([]byte(mixedInvoice), "")
	if err != nil {
		t.Fatal(err)
	}
	const start = `<table xmlns="http://www.w3.org/1999/xhtml" class="document">`
	doc, err := parse([]byte(start+"</table>"), "")
	if err != nil {
		t.Fatal(err)
	}
	table := documentTable{doc: doc, table: doc.DocumentElement()}
	table.row(original.DocumentElement(), 1)
	if table.err != nil {
		t.Fatal(table.err)
	}
	const want = declaration + start +
		`<tr class="row" id="0001"><td class="pos">0001</td><td class="element level1" title="doc"><div class="val"> before &lt;&amp;</div><div class="val"> after </div><div class="attribute" title="lang">de</div><div class="attribute" title="code">A&amp;&lt;</div></td></tr>` +
		`<tr class="row" id="0002"><td class="pos">0002</td><td class="element level2" title="line"/></tr>` +
		`<tr class="row" id="0003"><td class="pos">0003</td><td class="element level2" title="line"><div class="val">QUJD</div><div class="attribute" title="type">xs:base64Binary</div></td></tr>` +
		`</table>`
	if got := string(serialize(doc)); got != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
	table.count = 9998
	table.row(original.DocumentElement(), 1)
	if table.err != nil || !bytes.Contains(serialize(doc), []byte(`id="10000"><td class="pos">10000</td>`)) {
		t.Fatalf("incorrect row numbering: %v", table.err)
	}
}

func TestUnknownReportStylesheet(t *testing.T) {
	dir := t.TempDir()
	repo, err := newRepository(Config{Repository: dir}, nil)
	if err != nil {
		t.Fatal(err)
	}
	entry := []byte(`<xsl:stylesheet version="2.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform"/>`)
	for _, name := range []string{"default-report.xsl", "xrechnung-report.xsl"} {
		if compileFastReport(repo, name, entry) != nil {
			t.Fatalf("unexpected specialization for %s", name)
		}
	}
}

// Use the same timestamp and diagnostics in both transformations. Check
// standalone XHTML as well as the complete XML result, including namespaces.
func TestRepositoryReportParity(t *testing.T) {
	v, inputs := repositoryInputs(t)
	ctx := context.Background()
	checked := 0
	inputs = append(inputs, Input{Name: "mixed.xml", Data: []byte(mixedInvoice)})
	for _, in := range inputs {
		scenario := v.fallback
		doc, err := parse(in.Data, documentURI(in.Name))
		if err != nil {
			msg := parseMessage(in.Name, err)
			doc, err = parse([]byte("<error-message>"+textEscape.Replace(msg)+"</error-message>"), inputNS)
			if err != nil {
				t.Fatal(err)
			}
		} else {
			scenario = v.selectScenario(ctx, doc)
		}
		if scenario.report == nil || scenario.report.fastReport == nil {
			continue
		}
		result := v.CheckInput(in)
		input, err := parse(result.ReportInput, "")
		if err != nil {
			t.Fatal(err)
		}
		checkReportParity(t, scenario, input, doc, in.Name)
		checked++
	}
	if checked == 0 {
		t.Skip("no supported report stylesheets in repository")
	}
	t.Logf("%d report comparisons", checked)
	for _, s := range v.scenarios {
		if s.report != nil && s.report.fastReport != nil && s.report.fastReport.matched != nil {
			t.Run("metadata and severity overrides", func(t *testing.T) { checkReportOverrides(t, s) })
			t.Run("stylesheet snapshot", func(t *testing.T) { checkReportSource(t, s) })
			break
		}
	}
}

func checkReportParity(t *testing.T, s *compiledScenario, input, original *helium.Document, name string) {
	t.Helper()
	ctx := context.Background()
	slow, err := s.repo.transform(ctx, s.report.sheet, input, original)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	fast, _ := s.report.fastReport.render(ctx, input, original, false)
	if fast == nil {
		t.Fatalf("%s: optimized report unexpectedly unavailable", name)
	}
	if !bytes.Equal(serialize(fast), serialize(slow)) && s.definition != nil && bytes.Contains(input.DocumentElement().Content(), []byte("\u00a0")) {
		// If necessary, retry the complete stylesheet with XML whitespace
		// spelled out explicitly. Helium treats NBSP as a separator in
		// normalize-space, unlike Saxon. Keep the original table templates.
		source := *s.report.fastReport.imports
		read := source.custom
		source.custom = func(uri string) ([]byte, error) {
			data, err := read(uri)
			return reportXMLWhitespace(data), err
		}
		sheet, err := source.stylesheet(s.definition.Report.Resource.Location)
		if err != nil {
			t.Fatal(err)
		}
		slow, err = s.repo.transform(ctx, sheet, input, original)
		if err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(serialize(fast), serialize(slow)) {
		t.Errorf("%s: XML report differs from the reference XSLT", name)
	}
	if !reflect.DeepEqual((&Result{Document: fast}).HTML(), (&Result{Document: slow}).HTML()) {
		t.Errorf("%s: standalone XHTML differs from the original XSLT", name)
	}
}

// Include paths and corner cases independent of the installed invoice corpus.
func checkReportOverrides(t *testing.T, s *compiledScenario) {
	original, err := parse([]byte(`<doc xmlns:b="urn:oasis:names:specification:ubl:schema:xsd:CommonBasicComponents-2"><b:ID>A&amp;B<!-- comment -->ö</b:ID><b:ID>another&lt;id</b:ID><b:IssueDate/><b:IssueDate>2025-03-19</b:IssueDate></doc>`), "")
	if err != nil {
		t.Fatal(err)
	}
	synthetic := &compiledScenario{
		definition: &Scenario{
			Schemas:    []Resource{{"Schema 1", "a.xsd"}, {"Schema 2", "b.xsd"}},
			Schematron: []Schematron{{Resource: Resource{"Validator <&>", "z.xsl"}}},
		},
		scenarioXML: []byte(`<scenario><name>Name &amp; Ü</name><createReport><customLevel level="warning">BR-A BR-B</customLevel><customLevel level="error">BR-D</customLevel></createReport></scenario>`),
	}
	id := identification{"2024-01-02T03:04:05.000Z", "SHA-256", "YWJjZA=="}
	for _, tc := range []struct{ name, messages string }{
		{"no diagnostics", ""},
		{"demoted error", `<ns2:failed-assert id="BR-A" location="/doc/f &amp; x" flag="fatal"><ns2:text>  1   2 &#xD; foo &amp; &#xA0; &lt; &#x20; </ns2:text></ns2:failed-assert>`},
		{"promoted information", `<ns2:successful-report id="BR-D" role="info"><ns2:text>test</ns2:text></ns2:successful-report>`},
		{"mixed content and roles", `<ns2:failed-assert flag="warning"><ns2:text>Text <ns2:emph>bold</ns2:emph> xx</ns2:text></ns2:failed-assert><ns2:successful-report id="id2" role="error" flag="warn"><ns2:text/></ns2:successful-report>`},
	} {
		r := &Result{Name: "Ref <a>&.xml", schemaEvaluated: true}
		raw := r.createReportInput(id, synthetic, []schOutput{{xml: []byte(`<ns2:schematron-output>` + tc.messages + `</ns2:schematron-output>`)}})
		input, err := parse(raw, "")
		if err != nil {
			t.Fatal(err)
		}
		if s.report.fastReport.matched.render(input, original) == nil {
			t.Fatalf("%s: full report specialization unexpectedly unavailable", tc.name)
		}
		checkReportParity(t, s, input, original, tc.name)
	}
}

// An updated import must turn specialization off for new validators without
// changing the stylesheet an existing validator uses for its fallback.
func checkReportSource(t *testing.T, s *compiledScenario) {
	entry, err := s.report.fastReport.imports.read(s.definition.Report.Resource.Location)
	if err != nil {
		t.Fatal(err)
	}
	uri, err := s.repo.base.Parse(s.definition.Report.Resource.Location)
	if err != nil {
		t.Fatal(err)
	}
	base, err := uri.Parse("./default-report.xsl")
	if err != nil {
		t.Fatal(err)
	}
	module, err := s.report.fastReport.imports.read(base.String())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "default-report.xsl")
	if err := os.WriteFile(path, module, 0600); err != nil {
		t.Fatal(err)
	}
	repo, err := newRepository(Config{Repository: dir}, nil)
	if err != nil {
		t.Fatal(err)
	}
	const location = "xrechnung-report.xsl"
	f := compileFastReport(repo, location, entry)
	if f == nil {
		t.Fatal("unmodified modules unexpectedly unsupported")
	}
	if err := os.WriteFile(path, append(bytes.Clone(module), '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if compileFastReport(repo, location, entry) != nil {
		t.Fatal("accepted modified import")
	}
	snapshot, err := f.source(repo).read("default-report.xsl")
	if err != nil || !bytes.Equal(snapshot, module) {
		t.Fatalf("fallback import changed: %v", err)
	}
}

func TestReportWhitespace(t *testing.T) {
	const input = `<in:validationResultsSchematron xmlns:in="` + inputNS + `" xmlns:svrl="` + svrlNS + `"><in:results><svrl:schematron-output>
	<svrl:failed-assert id="UBL"><svrl:text>  tax &#xD;&#xA;&#x9;amount. &#xA0; &#xA0;  </svrl:text></svrl:failed-assert>
	<svrl:failed-assert id="UBL2"><svrl:text>payable.&#xA0; </svrl:text></svrl:failed-assert>
	</svrl:schematron-output></in:results></in:validationResultsSchematron>`
	doc, err := parse([]byte(input), "")
	if err != nil {
		t.Fatal(err)
	}
	var m reportMessages
	var b xmlBuffer
	if !m.step(&b, doc.DocumentElement(), "val-sch.1", nil) {
		t.Fatal("failed to render SVRL diagnostics")
	}
	for _, want := range []string{"<td>tax amount. \u00a0 \u00a0</td>", "<td>payable.\u00a0</td>"} {
		if !bytes.Contains(m.detail.Bytes(), []byte(want)) {
			t.Errorf("want %q in %q", want, m.detail.String())
		}
	}
}

// Helium implements normalize-space with strings.Fields, which also
// removes nonbreaking spaces. Spell out XML whitespace for diagnostic
// text only in this test's reference run for reports containing NBSP.
func reportXMLWhitespace(sheet []byte) []byte {
	const whitespace = `[ &#x9;&#xA;&#xD;]+`
	return bytes.Replace(sheet, []byte(`select="normalize-space(.)"`),
		[]byte(`select="replace(replace(., '^`+whitespace+`|`+whitespace+`$', ''), '`+whitespace+`', ' ')"`), 1)
}
