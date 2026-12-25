package schema

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"golang.org/x/text/encoding/unicode"
)

func TestSchemaErrors(t *testing.T) {
	dir := os.DirFS("../../src/test/resources/examples/simple")
	s, err := CompileFS(dir, "repository/simple.xsd")
	if err != nil {
		t.Fatal(err)
	}
	valid, err := fs.ReadFile(dir, "input/simple.xml")
	if err != nil {
		t.Fatal(err)
	}
	invalid, err := fs.ReadFile(dir, "input/simple-schema-invalid.xml")
	if err != nil {
		t.Fatal(err)
	}
	// Values captured from the Java validator's report input.
	want := []Error{{
		Message:  `cvc-complex-type.2.4.a: Invalid content was found starting with element '{"http://validator.kosit.de/test-sample":notAllowed}'. One of '{"http://validator.kosit.de/test-sample":inner, "http://validator.kosit.de/test-sample":content}' is expected.`,
		Severity: "SEVERITY_ERROR", Row: 21, Column: 19,
	}}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if got := s.Validate(valid); got != nil {
				t.Errorf("valid sample: %v", got)
			}
			if got := s.Validate(invalid); !slices.Equal(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
	wg.Wait()
}

const schemaStart = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`
const schemaEnd = `</xs:schema>`

func compile(t *testing.T, body string) *Schema {
	t.Helper()
	s, err := CompileFS(fstest.MapFS{"schema.xsd": {Data: []byte(schemaStart + body + schemaEnd)}}, "schema.xsd")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNonNillableContent(t *testing.T) {
	s := compile(t, `<xs:element name="root"><xs:complexType><xs:sequence>
		<xs:element name="num" nillable="true" type="xs:integer"/>
	</xs:sequence></xs:complexType></xs:element>`)
	const start = `<root xmlns:i="http://www.w3.org/2001/XMLSchema-instance" i:nil=`
	const invalidNil = "cvc-elt.3.1: Attribute 'http://www.w3.org/2001/XMLSchema-instance,nil' must not appear on element 'root', because the {nillable} property of 'root' is false."
	const incomplete = "cvc-complex-type.2.4.b: The content of element 'root' is not complete. One of '{num}' is expected."
	for _, v := range []string{`"true"`, `'1'`, `"&#49;"`, `"false"`} {
		doc := start + v + "/>"
		data := []byte(doc)
		want := []Error{
			{invalidNil, "SEVERITY_ERROR", 1, len(doc) + 1},
			{incomplete, "SEVERITY_ERROR", 1, len(doc) + 1},
		}
		if got := s.Validate(data); !slices.Equal(got, want) || string(data) != doc {
			t.Errorf("%s\ngot %v\nwant %v", data, got, want)
		}
	}
	// A legal nilled child must remain untouched. Replacing its value would
	// cause an empty integer error.
	doc := start + "'\ntrue'>\n<num i:nil=\"true\"/></root>"
	want := []Error{{invalidNil, "SEVERITY_ERROR", 2, 7}}
	if got := s.Validate([]byte(doc)); !slices.Equal(got, want) {
		t.Errorf("%s\ngot %v\nwant %v", doc, got, want)
	}
}

func TestSimpleAndComplexContent(t *testing.T) {
	s := compile(t, `<xs:element name="root"><xs:complexType><xs:sequence>
		<xs:element name="text" type="xs:string" minOccurs="0" maxOccurs="unbounded"/>
		<xs:element name="num" type="xs:integer"/>
	</xs:sequence><xs:attribute name="id" type="xs:int" use="required"/></xs:complexType></xs:element>
	<xs:element name="amount"><xs:complexType><xs:simpleContent><xs:extension base="xs:decimal"/></xs:simpleContent></xs:complexType></xs:element>`)
	tests := []struct {
		doc  string
		want []Error
	}{
		{`<root/>`, []Error{
			{"cvc-complex-type.4: Attribute 'id' must appear on element 'root'.", "SEVERITY_ERROR", 1, 8},
			{"cvc-complex-type.2.4.b: The content of element 'root' is not complete. One of '{text, num}' is expected.", "SEVERITY_ERROR", 1, 8},
		}},
		{`<root id="1">äöü😀<text/><u/></root>`, []Error{
			{"cvc-complex-type.2.4.a: Invalid content was found starting with element 'u'. One of '{text, num}' is expected.", "SEVERITY_ERROR", 1, 30},
			{"cvc-complex-type.2.3: Element 'root' cannot have character [children], because the type's content type is element-only.", "SEVERITY_ERROR", 1, 37},
		}},
		{`<root id="1"><num>bad</num></root>`, []Error{
			{"cvc-datatype-valid.1.2.1: 'bad' is not a valid value for 'integer'.", "SEVERITY_ERROR", 1, 28},
			{"cvc-type.3.1.3: The value 'bad' of element 'num' is not valid.", "SEVERITY_ERROR", 1, 28},
		}},
		{`<amount>abc</amount>`, []Error{
			{"cvc-datatype-valid.1.2.1: 'abc' is not a valid value for 'decimal'.", "SEVERITY_ERROR", 1, 21},
			{"cvc-complex-type.2.2: Element 'amount' must have no element [children], and the value must be valid.", "SEVERITY_ERROR", 1, 21},
		}},
		{`<missing/>`, []Error{{"cvc-elt.1.a: Cannot find the declaration of element 'missing'.", "SEVERITY_ERROR", 1, 11}}},
	}
	for _, tt := range tests {
		if got := s.Validate([]byte(tt.doc)); !slices.Equal(got, tt.want) {
			t.Errorf("%s\ngot %v\nwant %v", tt.doc, got, tt.want)
		}
	}
}

func TestMultipleSchemasAndIncludes(t *testing.T) {
	files := map[string]string{
		"https://example.test/dir/main.xsd":     schemaStart + `<xs:include schemaLocation="../types/number.xsd"/><xs:element name="main" type="Number"/>` + schemaEnd,
		"https://example.test/types/number.xsd": schemaStart + `<xs:simpleType name="Number"><xs:restriction base="xs:integer"/></xs:simpleType>` + schemaEnd,
		"https://example.test/dir/other.xsd":    schemaStart + `<xs:element name="other" type="xs:boolean"/>` + schemaEnd,
	}
	reads := 0
	s, err := CompileWithResolver([]string{"https://example.test/dir/main.xsd", "https://example.test/dir/other.xsd"}, func(uri string) ([]byte, error) {
		reads++
		if data, ok := files[uri]; ok {
			return []byte(data), nil
		}
		return nil, fmt.Errorf("unexpected URI %s", uri)
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{"<main>123</main>", "<other>true</other>"} {
		if got := s.Validate([]byte(data)); len(got) != 0 {
			t.Errorf("%s: %v", data, got)
		}
	}
	for _, data := range []string{"<main>abc</main>", "<other>yes</other>", `<other xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:noNamespaceSchemaLocation="file:///ignored.xsd">yes</other>`} {
		if len(s.Validate([]byte(data))) == 0 {
			t.Errorf("accepted %s", data)
		}
	}
	if reads != 3 {
		t.Errorf("unexpected number of resource loads: %d", reads)
	}
}

func TestEmbeddedSchemaBoundaries(t *testing.T) {
	for _, data := range []string{
		schemaStart + `<xs:include schemaLocation="file:///etc/another.xsd"/>` + schemaEnd,
		schemaStart + `<xs:include schemaLocation="https://example.test/another.xsd"/>` + schemaEnd,
		`<!DOCTYPE schema SYSTEM "file:///tmp/other.dtd">` + schemaStart + schemaEnd,
		`<!DOCTYPE schema [<!ENTITY x SYSTEM "file:///tmp/other.dtd">]>` + schemaStart + schemaEnd,
	} {
		if _, err := CompileFS(fstest.MapFS{"main.xsd": {Data: []byte(data)}}, "main.xsd"); err == nil {
			t.Errorf("accepted external resource in %s", data)
		}
	}
	// Some UBL distributions bundle an XML Signature schema with a redundant internal DTD.
	data := `<!DOCTYPE schema [<!ENTITY ns 'urn:dsig'>]>` + schemaStart + `<xs:element name="x"/>` + schemaEnd
	s, err := CompileFS(fstest.MapFS{"main.xsd": {Data: []byte(data)}}, "main.xsd")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Validate([]byte("<x/>")); len(got) != 0 {
		t.Error(got)
	}
	if got := s.Validate([]byte(`<!DOCTYPE x SYSTEM "file:///tmp/external.dtd"><x/>`)); len(got) == 0 {
		t.Error("accepted instance with DTD")
	}
}

func TestEncoding(t *testing.T) {
	s := compile(t, `<xs:element name="name" type="xs:string" fixed="café"/>`)
	utf16, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewEncoder().Bytes([]byte(`<?xml version="1.0" encoding="UTF-16"?><name>café</name>`))
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{
		utf16,
		[]byte("<?xml version='1.0' encoding='ISO-8859-1'?><name>caf\xe9</name>"),
		[]byte(`<?xml version="1.0" encoding="UTF-8"?><name>café</name>`),
	} {
		original := bytes.Clone(data)
		if got := s.Validate(data); len(got) != 0 {
			t.Error(got)
		}
		if !bytes.Equal(data, original) {
			t.Error("input changed during validation")
		}
	}
}

func TestLongExpectedList(t *testing.T) {
	var body strings.Builder
	body.WriteString(`<xs:element name="r"><xs:complexType><xs:sequence>`)
	for i := 10; i > 0; i-- {
		fmt.Fprintf(&body, `<xs:element name="a%d" minOccurs="0"/>`, i)
	}
	body.WriteString(`<xs:element name="z"/></xs:sequence></xs:complexType></xs:element>`)
	s := compile(t, body.String())
	got := s.Validate([]byte("<r><a10/><x/></r>"))
	if len(got) != 1 || !strings.Contains(got[0].Message, "{a9, a8, a7, a6, a5, a4, a3, a2, a1, z}") {
		t.Fatalf("incorrect expected-name order: %v", got)
	}
}

func TestRedefine(t *testing.T) {
	files := map[string]string{
		"file:///root.xsd": schemaStart + `<xs:redefine schemaLocation="base.xsd">
			<xs:simpleType name="IDNumber"><xs:restriction base="IDNumber"><xs:minInclusive value="5"/></xs:restriction></xs:simpleType>
			</xs:redefine><xs:element name="id" type="IDNumber"/>` + schemaEnd,
		"file:///base.xsd":  schemaStart + `<xs:simpleType name="IDNumber"><xs:restriction base="xs:integer"><xs:minInclusive value="1"/></xs:restriction></xs:simpleType>` + schemaEnd,
		"file:///entry.xsd": schemaStart + `<xs:element name="item" type="xs:string"/>` + schemaEnd,
	}
	for _, sources := range [][]string{{"file:///root.xsd"}, {"file:///root.xsd", "file:///entry.xsd"}} {
		s, err := CompileWithResolver(sources, func(uri string) ([]byte, error) {
			if data, ok := files[uri]; ok {
				return []byte(data), nil
			}
			t.Errorf("unexpected retrieval %q", uri)
			return nil, fs.ErrPermission
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := s.Validate([]byte("<id>5</id>")); len(got) != 0 {
			t.Errorf("%v: %v", sources, got)
		}
		if got := s.Validate([]byte(`<id xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:noNamespaceSchemaLocation="another.xsd">4</id>`)); len(got) == 0 {
			t.Errorf("%v: ignored the restriction in xs:redefine", sources)
		}
		if len(sources) > 1 {
			if got := s.Validate([]byte("<item>test</item>")); len(got) != 0 {
				t.Errorf("other entry point: %v", got)
			}
		}
	}
}

func TestFacetDiagnostics(t *testing.T) {
	s := compile(t, `<xs:element name="code"><xs:simpleType><xs:restriction base="xs:string">
		<xs:maxLength value="3"/></xs:restriction></xs:simpleType></xs:element>
	<xs:element name="price"><xs:simpleType><xs:restriction base="xs:decimal">
		<xs:fractionDigits value="2"/></xs:restriction></xs:simpleType></xs:element>
	<xs:element name="choice"><xs:simpleType><xs:restriction base="xs:string">
		<xs:enumeration value="a"/><xs:enumeration value="b"/></xs:restriction></xs:simpleType></xs:element>`)
	tests := map[string]string{
		"<code>abcd</code>":    "cvc-maxLength-valid: Value 'abcd' with length = '4' is not facet-valid with respect to maxLength '3' for type '#AnonType_code'.",
		"<price>1.234</price>": "cvc-fractionDigits-valid: Value '1.234' has 3 fraction digits, but the number of fraction digits has been limited to 2.",
		"<choice>c</choice>":   "cvc-enumeration-valid: Value 'c' is not facet-valid with respect to enumeration '[a, b]'. It must be a value from the enumeration.",
	}
	for doc, want := range tests {
		got := s.Validate([]byte(doc))
		if len(got) != 2 || got[0].Message != want || !strings.HasPrefix(got[1].Message, "cvc-type.3.1.3: ") {
			t.Errorf("%s: %v", doc, got)
		}
	}
}

func TestLongInvalidValue(t *testing.T) {
	s := compile(t, `<xs:element name="attachment" type="xs:base64Binary"/>`)
	value := "!" + strings.Repeat("X", 8192) + "&"
	data := []byte("<attachment><![CDATA[!]]>" + strings.Repeat("X", 8192) + "&amp;</attachment>")
	got := s.Validate(data)
	if len(got) != 2 || got[0].Message != "cvc-datatype-valid.1.2.1: '"+value+"' is not a valid value for 'base64Binary'." || !strings.Contains(got[1].Message, value) {
		t.Fatal("expected the complete decoded attachment in both Xerces diagnostics")
	}
}
