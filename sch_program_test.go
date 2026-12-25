package validator

import (
	"bytes"
	"context"
	"reflect"
	"strconv"
	"testing"

	"github.com/lestrrat-go/helium/xpath3"
)

func TestSchLookup(t *testing.T) {
	doc, err := parse([]byte(`<d xmlns:q="a" xmlns:x="b"><q:v n="1"><q:v n="2"/></q:v><x:v n="3"/><g><q:v n="4"/><q:v n="5"/></g></d>`), "")
	if err != nil {
		t.Fatal(err)
	}
	ns := map[string]string{"a": "a"}
	ctx := context.Background()
	for _, source := range []string{
		`//a:v`, `//a:v[1]/@n`, `//a:v[last()]`, `//a:v[@n="4"]`, `//a:missing`, `//(a:v|a:missing)`,
		`count(//a:v[@n]) = 4 and not(//a:missing)`, `every $i in (1,2) satisfies exists(//a:v[@n=$i])`,
	} {
		original := xpath3.NewCompiler().MustCompile(source)
		expr, err := xpath3.Parse(source)
		if err != nil {
			t.Fatal(err)
		}
		lookup := schLookup{}
		indexed, err := xpath3.NewCompiler().CompileExpr(lookup.rewrite(expr, ns))
		if err != nil || len(lookup) == 0 {
			t.Fatalf("%q: failed to compile indexed lookup: %v", source, err)
		}
		ev := xpath3.NewEvaluator(0).Namespaces(ns)
		want, err := ev.Evaluate(ctx, original, doc)
		if err != nil {
			t.Fatal(err)
		}
		got, err := ev.VariableResolver(lookup.values(newSchIndex(doc))).Evaluate(ctx, indexed, doc)
		if err == nil && source == "//a:missing" {
			nodes, err := got.Nodes()
			if err != nil || len(nodes) > 0 {
				t.Errorf("%q: expected empty sequence", source)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got.Sequence(), want.Sequence()) {
			t.Errorf("%q: got %v, want %v (error %v)", source, got.Sequence(), want.Sequence(), err)
		}
	}
}

// Run the original and compiled rules independently. The public validator's
// dynamic fallback could otherwise hide a failure in the compiled path.
func TestRepositorySchematronParity(t *testing.T) {
	v, inputs := repositoryInputs(t)
	ctx := context.Background()
	checked := 0
	for _, in := range inputs {
		doc, err := parse(in.Data, documentURI(in.Name))
		if err != nil {
			continue
		}
		s := v.selectScenario(ctx, doc)
		if s.schema == nil || len(s.schema.Validate(in.Data)) > 0 {
			continue
		}
		for i, style := range s.rules {
			name := s.definition.Schematron[i].Resource.Location
			if style.sch == nil {
				sheet, err := s.repo.read(name)
				if err == nil && supportedSchXslt(sheet) {
					t.Errorf("%s unexpectedly skipped supported stylesheet %s", in.Name, name)
				}
				continue
			}
			got, err := style.sch.run(ctx, doc, s.levels, newSchIndex(doc))
			if err != nil {
				t.Errorf("%s %s optimized evaluation: %v", in.Name, name, err)
				continue
			}
			want, err := s.evaluateRules(ctx, &compiledStyle{sheet: style.sheet}, doc, nil)
			if err != nil {
				t.Errorf("%s %s XSLT evaluation: %v", in.Name, name, err)
				continue
			}
			if !reflect.DeepEqual(got.group, want.group) {
				t.Errorf("%s %s: different rules or findings", in.Name, name)
			}
			normalized := func(svrl []byte) []byte {
				tree, err := parse(append(append([]byte(`<root xmlns:ns2="`+svrlNS+`">`), svrl...), "</root>"...), "")
				if err != nil {
					t.Fatal(err)
				}
				return serialize(tree)
			}
			if !bytes.Equal(normalized(got.xml), normalized(want.xml)) {
				t.Errorf("%s %s: different SVRL", in.Name, name)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Skip("no recognized invoice rules applicable")
	}
	t.Logf("%d Schematron comparisons", checked)
}

// A small module exercises the dispatcher without relying on a downloaded
// XRechnung bundle. Only compileSchProgram is invoked directly in this test.
// The public loader must never select this module by name or by structure.
func TestSchProgram(t *testing.T) {
	const module = `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform"
		xmlns:sch="https://doi.org/10.5281/zenodo.1495494" xmlns:svrl="http://purl.oclc.org/dsdl/svrl" xmlns:q="invoice">
		<svrl:schematron-output title="test"/>
		<sch:pattern id="a"><svrl:active-pattern id="check" name="check"/></sch:pattern>
		<xsl:template match="q:line" priority="1">
			<xsl:choose><xsl:otherwise><sch:rule pattern="a">
				<svrl:fired-rule><xsl:attribute name="context">line</xsl:attribute></svrl:fired-rule>
				<xsl:if test="not(not(q:amount))">
					<svrl:failed-assert id="bad" flag="fatal">
						<xsl:attribute name="test">not(q:amount)</xsl:attribute>
						<svrl:text>Check <xsl:value-of select="name()"/></svrl:text>
					</svrl:failed-assert>
				</xsl:if>
			</sch:rule></xsl:otherwise></xsl:choose>
		</xsl:template>
		<xsl:template match="q:line[@skip]" priority="2">
			<xsl:choose><xsl:otherwise><sch:rule pattern="a">
				<svrl:fired-rule><xsl:attribute name="context">skip</xsl:attribute></svrl:fired-rule>
			</sch:rule></xsl:otherwise></xsl:choose>
		</xsl:template>
	</xsl:stylesheet>`
	if supportedSchXslt([]byte(module)) {
		t.Fatal("unrecognized stylesheet was eligible for specialization")
	}
	style, err := parse([]byte(module), "")
	if err != nil {
		t.Fatal(err)
	}
	program, err := compileSchProgram(style.DocumentElement())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		child  string
		failed bool
	}{{"<i:amount/>", true}, {"<amount/>", false}, {"", false}} {
		data := `<doc xmlns:i="invoice"><i:line/><i:line skip="1"><i:amount/></i:line><i:line>` + tc.child + `</i:line></doc>`
		doc, err := parse([]byte(data), "same.xml")
		if err != nil {
			t.Fatal(err)
		}
		out, err := program.run(context.Background(), doc, map[string]string{"bad": "warning"}, newSchIndex(doc))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(out.group.FiredRules, []FiredRule{{Context: "line"}, {Context: "skip"}, {Context: "line"}}) {
			t.Errorf("fired rules out of order or priority: %v", out.group.FiredRules)
		}
		var want []Message
		if tc.failed {
			want = []Message{{Failed: true, ID: "bad", Flag: "fatal", CustomLevel: "warning", Text: "Check i:line", Test: "not(q:amount)", Location: "/Q{}doc[1]/Q{invoice}line[3]"}}
		}
		if !reflect.DeepEqual(out.group.Messages, want) {
			t.Errorf("%s: got %+v, want %+v", tc.child, out.group.Messages, want)
		}
	}

	// Force one rule to span many worker jobs. The fired rule must still
	// appear only once and message order must follow stylesheet order.
	line := &program.patterns[0].rules[1]
	template := line.assertions[0]
	template.path = nil
	template.condition = xpath3.NewCompiler().MustCompile("exists(q:amount)")
	line.assertions = make([]schAssertion, 801)
	for i := range line.assertions {
		template.message.ID = strconv.Itoa(i)
		line.assertions[i] = template
	}
	doc, err := parse([]byte(`<x:line xmlns:x="invoice"><x:amount/></x:line>`), "same.xml")
	if err != nil {
		t.Fatal(err)
	}
	idx := newSchIndex(doc)
	for range 3 {
		out, err := program.run(t.Context(), doc, nil, idx)
		if err != nil {
			t.Fatal(err)
		}
		if len(out.group.FiredRules) != 1 || len(out.group.Messages) != len(line.assertions) {
			t.Fatalf("got %d fired rules and %d findings", len(out.group.FiredRules), len(out.group.Messages))
		}
		for i, msg := range out.group.Messages {
			if msg.ID != strconv.Itoa(i) || msg.Text != "Check x:line" {
				t.Fatalf("assertion %d returned %+v", i, msg)
			}
		}
	}
}
