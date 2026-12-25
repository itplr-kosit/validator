package validator

import (
	"slices"
	"testing"

	"github.com/lestrrat-go/helium"
	"github.com/lestrrat-go/helium/xpath3"
)

func TestSchMatchSelection(t *testing.T) {
	doc, err := helium.NewParser().Parse(t.Context(), []byte(`<x:Invoice xmlns:x="urn:invoice" xmlns:y="urn:other">
		<x:Line>
			<x:ID schemeID=""/>
			<x:Amount>10</x:Amount>
			<y:ID schemeID="foo">&#160;</y:ID>
		</x:Line>
		<x:Line>
			<x:ID y:schemeID="foo"> 5 </x:ID>
			<x:PriceAmount>20</x:PriceAmount>
			<x:TotalAmount><![CDATA[  ]]><!--ignored--></x:TotalAmount>
		</x:Line>
		<x:Invoice><x:Line><x:ID>7</x:ID></x:Line></x:Invoice>
	</x:Invoice>`))
	if err != nil {
		t.Fatal(err)
	}
	ns := map[string]string{"a": "urn:invoice", "b": "urn:other"}
	idx := newSchIndex(doc)
	if len(idx.attributes) != 2 || !idx.attributes[xpath3.QualifiedName{Name: "schemeID"}] ||
		!idx.attributes[xpath3.QualifiedName{URI: "urn:other", Name: "schemeID"}] {
		t.Fatalf("unexpected attribute names %v", idx.attributes)
	}
	ev := xpath3.NewEvaluator(xpath3.EvalBorrowing).Namespaces(ns).StrictPrefixes()
	for _, tc := range []struct {
		pattern string
		want    []int
	}{
		{"/a:Invoice/a:Line", []int{1, 5}},
		{"//a:Invoice/a:Line", []int{1, 5, 10}},
		{"a:Line/a:ID", []int{2, 6, 11}},
		{"(//a:Line | //a:Invoice)/a:ID", []int{2, 6, 11}},
		{"b:ID | a:ID | //a:Line/a:ID", []int{2, 4, 6, 11}},
		{"//a:ID[@schemeID]", []int{2}},
		{"//a:ID[not(ancestor::a:Line/a:Amount)]", []int{6, 11}},
		{"//a:ID[not(ancestor::a:Line)]", nil},
		{"//a:Line[a:Amount and not(a:PriceAmount)]/a:ID", []int{2}},
		{"//a:Line[normalize-space(a:ID) = '5']/a:ID", []int{6}},
		{"//a:Line[normalize-space(a:ID) = ('5', '7')]", []int{5, 10}},
		{"//a:*[ends-with(name(), 'ID')]", []int{2, 6, 11}},
		{"//*[ends-with(name(), 'Amount') and not(ends-with(name(), 'PriceAmount')) and not(self::a:TotalAmount)]", []int{3}},
		{"//*[not(*) and not(normalize-space())]", []int{2, 8}},
		{"//*[not(name() = 'x:ID') and not(*) and not(normalize-space())]", []int{8}},
	} {
		t.Run(tc.pattern, func(t *testing.T) {
			m, err := compileSchMatch(tc.pattern, ns)
			if err != nil {
				t.Fatal(err)
			}
			nodes, err := m.selectNodes(t.Context(), doc, ev, idx)
			if err != nil {
				t.Fatal(err)
			}
			var got []int
			for _, n := range nodes {
				got = append(got, idx.position(n))
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("matched positions %v, want %v", got, tc.want)
			}
		})
	}
	// A scalar comparison with multiple source nodes must preserve the
	// XPath cardinality error instead of choosing one of the nodes.
	ambiguous, err := compileSchMatch("//a:Invoice[normalize-space(a:Line) = '5']", ns)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ambiguous.selectNodes(t.Context(), doc, ev, idx); err == nil {
		t.Fatal("expected XPath cardinality error for multiple Line elements")
	}
	m, err := compileSchMatch("(//a:ID | //b:ID)[$isCVD]", ns)
	if err != nil {
		t.Fatal(err)
	}
	for enabled, want := range map[bool]int{true: 4, false: 0} {
		scope := ev.Variables(map[string]xpath3.Sequence{"isCVD": xpath3.SingleBoolean(enabled)})
		nodes, err := m.selectNodes(t.Context(), doc, scope, idx)
		if err != nil || len(nodes) != want {
			t.Errorf("isCVD=%t matched %d nodes, want %d, error %v", enabled, len(nodes), want, err)
		}
	}
}

func TestSchMatchUnsupported(t *testing.T) {
	for _, pattern := range []string{"//missing:ID", "//text()", "//@id", "//item[1]", "//item[position()=1]", "(//a|//b)[last()]", "a//b"} {
		if _, err := compileSchMatch(pattern, nil); err == nil {
			t.Errorf("accepted unsupported pattern %q", pattern)
		}
	}
}
