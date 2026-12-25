package validator

import (
	"context"
	"fmt"
	"testing"

	"github.com/lestrrat-go/helium"
	"github.com/lestrrat-go/helium/xpath3"
)

func TestSchVariableScopes(t *testing.T) {
	doc, err := parse([]byte(`<xsl:stylesheet xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:u="utils">
		<xsl:param name="currency" select="/invoice/@currency"/>
		<xsl:param name="slackValue" select="if ($currency='HUF') then 0.5 else 0.02"/>
		<xsl:param name="unused" select="error()"/>
		<xsl:variable name="prefix" select="'TEST'"/>
		<xsl:variable name="id" select="concat($prefix, '-42')"/>
		<xsl:variable name="codes" select="('A', 'B', 'C')"/>
		<xsl:function name="u:slack" as="xs:boolean">
			<xsl:param name="price" as="xs:decimal"/>
			<xsl:param name="limit" as="xs:decimal"/>
			<xsl:variable name="threshold" select="$limit + 10"/>
			<xsl:sequence select="$price &lt;= $threshold and $prefix='TEST'"/>
		</xsl:function>
		<xsl:template match="line">
			<xsl:variable name="price" select="xs:decimal(@price)"/>
			<xsl:variable name="currency" select="@currency"/>
			<xsl:variable name="prefix" select="'local'"/>
			<xsl:variable name="calculated" select="$price - $slackValue"/>
		</xsl:template>
	</xsl:stylesheet>`), "")
	if err != nil {
		t.Fatal(err)
	}
	root := doc.DocumentElement()
	ns := map[string]string{"xs": xpath3.NSXS, "u": "utils"}
	globals, err := compileSchVars(root, ns)
	if err != nil {
		t.Fatal(err)
	}
	if len(globals.constants) != 3 || len(globals.globals) != 3 {
		t.Fatalf("unexpected globals: %v", globals)
	}
	var locals schLocals
	for e := range helium.ChildElements(root) {
		if e.LocalName() == "template" {
			locals, err = compileSchLocals(e)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	base := xpath3.NewEvaluator(xpath3.EvalBorrowing).Namespaces(ns).StrictPrefixes()
	ctx := context.Background()
	test := xpath3.NewCompiler().MustCompile(`$currency='local' and $prefix='local' and $id='TEST-42'
		and 'B'=$codes and u:slack(@price,$slackValue) and $calculated <= 10`)
	badArgument := xpath3.NewCompiler().MustCompile(`u:slack(@currency, 1)`)
	for _, currency := range []string{"HUF", "EUR"} {
		t.Run(currency, func(t *testing.T) {
			t.Parallel()
			invoice, err := parse([]byte(fmt.Sprintf(`<invoice currency="%s"><line currency="local" price="10.4"/></invoice>`, currency)), "")
			if err != nil {
				t.Fatal(err)
			}
			eval := globals.bind(ctx, invoice, base, nil)
			line := invoice.DocumentElement().FirstChild()
			eval, err = locals.bind(ctx, line, eval)
			if err != nil {
				t.Fatal(err)
			}
			accepted, err := eval.EvaluateEBV(ctx, test, line)
			if err != nil || accepted != (currency == "HUF") {
				t.Fatalf("unexpected result for %q: %v, %v", currency, accepted, err)
			}
			if _, err := eval.EvaluateEBV(ctx, badArgument, line); err == nil {
				t.Fatal("expected a decimal conversion error for a currency code")
			}
		})
	}
}
