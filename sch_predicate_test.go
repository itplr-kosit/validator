package validator

import (
	"testing"

	"github.com/lestrrat-go/helium/xpath3"
)

func TestSchPredicate(t *testing.T) {
	doc, err := parse([]byte(`<x:Invoice xmlns:x="urn:invoice" xmlns:y="urn:other" code="DE" y:schemeURI="foo">
		<x:TaxCategory><x:TaxScheme><x:ID> vat </x:ID></x:TaxScheme><x:ID> S </x:ID></x:TaxCategory>
		<x:Line schemeID=""><x:ID>1</x:ID></x:Line>
		<x:Line><x:ID>2</x:ID></x:Line>
		<y:Line/><x:Zero>0</x:Zero><x:True> true </x:True>
		<x:Text>SKU.ü€</x:Text><x:Codes>BE DE</x:Codes>
	</x:Invoice>`), "")
	if err != nil {
		t.Fatal(err)
	}
	ns := map[string]string{"q": "urn:invoice", "b": "urn:other"}
	idx, n := newSchIndex(doc), doc.DocumentElement()
	ev := xpath3.NewEvaluator(0).Namespaces(ns).StrictPrefixes()
	for _, tc := range []struct {
		source string
		want   bool
	}{
		{"not(exists(q:Missing)) and empty(q:Missing)", true},
		{"q:Missing or /q:Invoice/q:Line[@schemeID]", true},
		{"//@schemeID and not(//@schemeURI)", true},
		{"@b:schemeURI and @code = ('BE','DE')", true},
		{"@code != ('BE','DE')", true},
		{"@absent != 'DE'", false},
		{"q:Missing != 'DE'", false},
		{"q:Line/q:ID != '1' and q:Line/q:ID = '1'", true},
		{"q:Zero = false() and q:True != false()", true},
		{"count(//q:Line) + count(b:Line) = 3", true},
		{"count(q:Line[q:ID = '1']) < 1", false},
		{"//q:TaxCategory[q:TaxScheme/normalize-space(upper-case(q:ID))='VAT']/q:ID[normalize-space(.)='S']", true},
		{"q:TaxCategory/(normalize-space(q:ID)='X')", false},
		{"q:Missing/(normalize-space(.)='X')", false},
		{"string-length(substring-after(q:Text,'.')) <= 2", true},
		{"contains(q:Text,'€')", true},
		{"contains(' BE DE FR ',concat(' ',@code,' '))", true},
		{"contains(' BE DE FR ',concat(' ',q:Codes,' '))", true},
		{"contains(' BE DE FR ',concat(' ',@absent,' '))", false},
		{"contains(' BE  DE FR ',concat(' ',@absent,' '))", true},
	} {
		t.Run(tc.source, func(t *testing.T) {
			expr := xpath3.NewCompiler().MustCompile(tc.source)
			pred := compileSchPredicate(expr.AST(), ns)
			if pred == nil {
				t.Fatal("predicate was not compiled")
			}
			got, ok := pred(idx, n)
			ref, err := ev.EvaluateEBV(t.Context(), expr, n)
			if !ok || err != nil || got != tc.want || got != ref {
				t.Fatalf("compiled %v (ok %v), XPath %v (error %v), want %v", got, ok, ref, err, tc.want)
			}
		})
	}
}

func TestSchPredicateFallback(t *testing.T) {
	doc, err := parse([]byte(`<r xmlns:q="urn:q"><q:a>1</q:a><q:a>2</q:a><q:b>ß</q:b><q:c>no</q:c><q:d>&#160; DE &#160;</q:d></r>`), "")
	if err != nil {
		t.Fatal(err)
	}
	idx, n := newSchIndex(doc), doc.DocumentElement()
	compile := func(s string) schPredicate {
		return compileSchPredicate(xpath3.NewCompiler().MustCompile(s).AST(), map[string]string{"q": "urn:q"})
	}
	for _, s := range []string{"q:a[1]", "q:a = 1", "q:a[$flag]", "q:*", "//q:a/../q:b", "q:a[unknown:b]"} {
		if compile(s) != nil {
			t.Errorf("%s must use the XPath evaluator", s)
		}
	}
	for _, s := range []string{"normalize-space(q:a)='1'", "q:a/(normalize-space(.)='1')", "q:c=true()", "upper-case(q:b)='SS'"} {
		pred := compile(s)
		if pred == nil {
			t.Fatalf("%s was not compiled", s)
		}
		if _, ok := pred(idx, n); ok {
			t.Errorf("%s must defer to XPath at runtime", s)
		}
	}
	// XPath normalize-space treats only the four XML whitespace characters as spaces.
	if v, ok := compile("normalize-space(q:d)='DE'")(idx, n); !ok || v {
		t.Error("lost non-breaking spaces")
	}
}
