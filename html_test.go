package validator

import (
	"bytes"
	"strings"
	"testing"
)

func TestHTMLExtraction(t *testing.T) {
	doc, err := parse([]byte(`<report xmlns:h="http://www.w3.org/1999/xhtml">
		<html>Not XHTML</html>
		<h:html data-report-type="summary"><h:head><h:meta charset="ASCII"/><h:title>Test</h:title></h:head><h:body><h:p><h:b>See</h:b> <h:a href="ä?a=1&amp;b=2">this</h:a><h:br/></h:p><h:div/></h:body></h:html>
		<html xmlns="http://www.w3.org/1999/xhtml"><body><pre>Hello
   World</pre></body></html>
	</report>`), "")
	if err != nil {
		t.Fatal(err)
	}
	r := Result{Document: doc}
	before := serialize(doc)
	items := r.HTML()
	if len(items) != 2 || items[0].Type != "summary" || items[1].Type != "null" {
		t.Fatalf("unexpected HTML types: %+v", items)
	}
	want := declaration + `<h:html xmlns:h="http://www.w3.org/1999/xhtml" data-report-type="summary">
   <h:head>
      <h:meta http-equiv="Content-Type" content="text/html; charset=UTF-8" />
      <h:title>Test</h:title>
   </h:head>
   <h:body>
      <h:p><h:b>See</h:b> <h:a href="%C3%A4?a=1&amp;b=2">this</h:a><h:br /></h:p>
      <h:div></h:div>
   </h:body>
</h:html>`
	if string(items[0].Content) != want {
		t.Errorf("unexpected standalone XHTML:\n%s\nwant:\n%s", items[0].Content, want)
	}
	if !strings.Contains(string(items[1].Content), "<pre>Hello\n   World</pre>") {
		t.Errorf("modified preformatted text: %s", items[1].Content)
	}
	if !bytes.Equal(before, serialize(doc)) {
		t.Fatal("extracting HTML mutated the XML report")
	}
}
