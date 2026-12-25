package validator

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/lestrrat-go/helium"
	"github.com/lestrrat-go/helium/xslt3"
)

// fastReport specializes the matched-scenario report and builds the document
// table in one preorder traversal. Only the exact templates from
// XRechnung 3.0.2 (2026-09-02) qualify. Any change to either module, including
// an override of a content mode template, selects the normal XSLT interpreter.
type fastReport struct {
	repo    *repository
	sheet   *xslt3.Stylesheet
	matched *matchedTemplates
	imports *repository
}

const (
	defaultReportSHA256   = "b40e53d6d170a1c482aedf09cb5d88ebc2e916db096237d6b3341457cd50e2d1"
	xrechnungReportSHA256 = "a2c9fa2272fb14667d70ed62f11c6ad6c7167f12f2abbe1b420915ccefd5af8c"
)

func compileFastReport(repo *repository, location string, entry []byte) *fastReport {
	if repo.custom != nil || repo.base.Scheme != "file" {
		return nil
	}
	uri, err := repo.base.Parse(strings.TrimSpace(location))
	if err != nil || uri.Scheme != "file" {
		return nil
	}
	data := map[string][]byte{uri.String(): entry}
	base := uri
	if fmt.Sprintf("%x", sha256.Sum256(entry)) == xrechnungReportSHA256 {
		base, err = uri.Parse("./default-report.xsl")
		if err != nil {
			return nil
		}
		data[base.String()], err = repo.read(base.String())
		if err != nil {
			return nil
		}
	}
	if fmt.Sprintf("%x", sha256.Sum256(data[base.String()])) != defaultReportSHA256 {
		return nil
	}
	rows := []byte(`<xsl:apply-templates select="$invoice/*" mode="html:contentdoc" />`)
	if bytes.Count(data[base.String()], rows) != 1 {
		return nil
	}
	// The specialized and fallback compilers must see the same imported
	// module even if files change during validator construction.
	special := map[string][]byte{uri.String(): entry}
	special[base.String()] = bytes.Replace(data[base.String()], rows, nil, 1)
	sheet, err := reportSource(repo, special).stylesheet(uri.String())
	if err != nil {
		return nil
	}
	f := &fastReport{repo: repo, sheet: sheet, imports: reportSource(repo, data)}
	if base != uri {
		f.matched = compileMatchedTemplates(data[base.String()], entry)
	}
	return f
}

func reportSource(repo *repository, data map[string][]byte) *repository {
	source := *repo
	source.custom = func(u string) ([]byte, error) {
		b, ok := data[u]
		if !ok {
			return nil, os.ErrNotExist
		}
		return b, nil
	}
	return &source
}

func (f *fastReport) source(repo *repository) *repository {
	if f == nil {
		return repo
	}
	return f.imports
}

// A custom acceptance XPath may inspect any part of the report, including
// the invoice table. Only this precise report path and namespace are known
// to ignore the table. The acceptance XPath is still evaluated as usual.
func (s *compiledScenario) canStreamRows() bool {
	if s.definition == nil || s.accept == nil || s.definition.AcceptMatch != "/rep:report/rep:assessment[1]/rep:accept[1]" {
		return false
	}
	for _, ns := range s.definition.Namespaces {
		if ns.Prefix == "rep" {
			return ns.URI == "http://www.xoev.de/de/validator/varl/1"
		}
	}
	return false
}

// A nil document requests full XSLT fallback. A non-nil table belongs to
// this private document and must be populated during serialization.
func (f *fastReport) render(ctx context.Context, input, original *helium.Document, stream bool) (*helium.Document, *helium.Element) {
	if f == nil || input == nil || original == nil || original.DocumentElement() == nil {
		return nil, nil
	}
	out := f.matched.render(input, original)
	if out == nil {
		var err error
		out, err = f.repo.transform(ctx, f.sheet, input, original)
		if err != nil {
			return nil, nil
		}
	}
	for node := range helium.Descendants(out) {
		table, ok := node.(*helium.Element)
		if !ok || table.URI() != xhtmlNS || table.LocalName() != "table" {
			continue
		}
		class, _ := table.GetAttribute("class")
		if class != "document" || table.FirstChild() != nil {
			continue
		}
		if stream && table.Prefix() == "" {
			return out, table
		}
		b := documentTable{doc: out, table: table}
		b.row(original.DocumentElement(), 1)
		if b.err != nil {
			return nil, nil
		}
		return out, nil
	}
	return nil, nil
}

// A report-only request owns these three fresh trees. Keep them through
// XPath evaluation, then return their slabs to Helium. The serialized
// bytes live in a separate bytes.Buffer. Full results and custom stylesheets
// never transfer ownership here.
type reportStream struct {
	invoice, input, result *helium.Document
}

func (s *reportStream) release() {
	if s.result != nil {
		s.invoice.Free()
		s.input.Free()
		s.result.Free()
	}
}

func serializeInvoiceReport(doc *helium.Document, table, invoice *helium.Element, inputSize int) []byte {
	b := xmlBuffer{table: table, invoice: invoice}
	// Allow space for XHTML markup without scaling the reservation with
	// unbounded input or large binary attachments.
	b.Grow(8<<10 + 4*min(inputSize, 64<<10))
	return b.serialize(doc)
}

type documentTable struct {
	doc    *helium.Document
	table  *helium.Element
	count  int
	err    error
	stream *xmlBuffer
	open   bool
}

// All attribute values in this template are class names, decimal numbers
// or XML local names. Only text nodes carry invoice content.
func (b *documentTable) child(parent *helium.Element, name, class, attr, value string, text []byte) *helium.Element {
	if b.err != nil {
		return nil
	}
	if w := b.stream; w != nil {
		if b.open {
			w.WriteByte('>')
		}
		w.WriteByte('<')
		w.WriteString(name)
		w.WriteString(` class="`)
		w.WriteString(class)
		w.WriteByte('"')
		if attr != "" {
			w.WriteByte(' ')
			w.WriteString(attr)
			w.WriteString(`="`)
			w.WriteString(value)
			w.WriteByte('"')
		}
		b.open = len(text) == 0
		if !b.open {
			w.WriteByte('>')
			if bytes.ContainsAny(text, "&<>\r") {
				textEscape.WriteString(w, string(text))
			} else {
				w.Write(text)
			}
		}
		return nil
	}
	var e *helium.Element
	e, b.err = b.doc.CreateElementNS(name, b.table.Namespace())
	if b.err == nil {
		b.err = e.SetParsedAttribute("class", class)
	}
	if b.err == nil && attr != "" {
		b.err = e.SetParsedAttribute(attr, value)
	}
	if b.err == nil && len(text) > 0 {
		b.err = e.AddChild(b.doc.CreateText(text))
	}
	if b.err == nil {
		b.err = parent.AddChild(e)
	}
	return e
}

// Leave start tags open until the first child so empty cells use the
// same self-closing syntax as the DOM serializer.
func (b *documentTable) end(name string) {
	if w := b.stream; w != nil {
		if b.open {
			w.WriteString("/>")
			b.open = false
		} else {
			w.WriteString("</")
			w.WriteString(name)
			w.WriteByte('>')
		}
	}
}

func (b *documentTable) row(e *helium.Element, depth int) {
	if b.err != nil {
		return
	}
	b.count++
	number := strconv.Itoa(b.count)
	if len(number) < 4 {
		number = "0000"[len(number):] + number
	}
	row := b.child(b.table, "tr", "row", "id", number, nil)
	b.child(row, "td", "pos", "", "", []byte(number))
	b.end("td")
	content := b.child(row, "td", "element level"+strconv.Itoa(depth), "title", e.LocalName(), nil)
	// The input document is untyped. Schema validation runs separately,
	// so element(*, xs:base64Binary) never matches, even with xsi:type.
	for node := range helium.Children(e) {
		switch node.(type) {
		case *helium.Text, *helium.CDATASection:
			b.child(content, "div", "val", "", "", node.Content())
			b.end("div")
		}
	}
	for _, a := range e.Attributes() {
		if a.URI() == "http://www.w3.org/2001/XMLSchema-instance" && a.LocalName() == "schemaLocation" {
			continue
		}
		b.child(content, "div", "attribute", "title", a.LocalName(), a.Content())
		b.end("div")
	}
	b.end("td")
	b.end("tr")
	for child := range helium.ChildElements(e) {
		b.row(child, depth+1)
	}
}
