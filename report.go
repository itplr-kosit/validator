package validator

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"github.com/lestrrat-go/helium"
)

var (
	textEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\r", "&#xD;")
	attrEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", "\"", "&quot;", "\n", "&#xA;", "\r", "&#xD;", "\t", "&#x9;")
)

type identification struct{ timestamp, algorithm, digest string }

type xmlBuffer struct {
	bytes.Buffer
	// Only CheckReport can provide an invoice whose rows are emitted
	// directly at the corresponding table in the result.
	table, invoice *helium.Element
}

func (b *xmlBuffer) value(name, text string) {
	b.WriteString("<" + name + ">")
	textEscape.WriteString(b, text)
	b.WriteString("</" + name + ">")
}
func (b *xmlBuffer) attr(name, val string) {
	b.WriteString(" " + name + "=\"")
	attrEscape.WriteString(b, val)
	b.WriteByte('"')
}

func (b *xmlBuffer) resource(res Resource) {
	b.WriteString("<resource>")
	b.value("name", res.Name)
	b.value("location", res.Location)
	b.WriteString("</resource>")
}

func (b *xmlBuffer) violations(issues []XMLError) {
	for _, issue := range issues {
		b.WriteString("<ns3:xmlSyntaxError>")
		// JAXB preserves whitespace in diagnostics when marshalling, even
		// though the framework declares the field as xs:normalizedString.
		b.value("ns3:message", issue.Message)
		b.value("ns3:severityCode", issue.Severity)
		if issue.Row != 0 {
			fmt.Fprintf(b, "<ns3:rowNumber>%d</ns3:rowNumber>", issue.Row)
		}
		if issue.Column != 0 {
			fmt.Fprintf(b, "<ns3:columnNumber>%d</ns3:columnNumber>", issue.Column)
		}
		b.WriteString("</ns3:xmlSyntaxError>")
	}
}

// The in-memory JAXB source and the standalone reportInput file use
// different namespace prefixes. Report stylesheets may inspect name().
func (r *Result) createReportInput(id identification, s *compiledScenario, outputs []schOutput) []byte {
	var b xmlBuffer
	b.Grow(len(s.scenarioXML) + 1024)
	b.WriteString(`<ns3:createReportInput xmlns="` + scenarioNS + `" xmlns:ns2="` + svrlNS + `" xmlns:ns3="` + inputNS + `" frameworkVersion="` + FrameworkVersion + `">`)
	b.WriteString("<ns3:engine><ns3:name>" + EngineName + " " + Version + "</ns3:name></ns3:engine>")
	b.value("ns3:timestamp", id.timestamp)
	b.WriteString("<ns3:documentIdentification><ns3:documentHash>")
	b.value("ns3:hashAlgorithm", id.algorithm)
	b.value("ns3:hashValue", id.digest)
	b.WriteString("</ns3:documentHash>")
	b.value("ns3:documentReference", normalizeSpaces.Replace(r.Name))
	b.WriteString("</ns3:documentIdentification>")
	b.Write(s.scenarioXML)
	b.WriteString("<ns3:validationResultsWellformedness>")
	b.violations(r.WellformednessErrors)
	b.WriteString("</ns3:validationResultsWellformedness>")
	if r.schemaEvaluated {
		b.WriteString("<ns3:validationResultsXmlSchema>")
		for _, res := range s.definition.Schemas {
			b.resource(res)
		}
		b.violations(r.SchemaErrors)
		b.WriteString("</ns3:validationResultsXmlSchema>")
	}
	for i, output := range outputs {
		b.WriteString("<ns3:validationResultsSchematron>")
		b.resource(s.definition.Schematron[i].Resource)
		b.WriteString("<ns3:results>")
		if output.xml != nil {
			b.Write(output.xml)
		} else {
			b.WriteString("<ns2:schematron-output/>")
		}
		b.WriteString("</ns3:results></ns3:validationResultsSchematron>")
	}
	if len(r.ProcessingErrors) > 0 {
		b.WriteString("<ns3:processingError>")
		for _, e := range r.ProcessingErrors {
			b.value("ns3:error", strings.TrimSpace(e))
		}
		b.WriteString("</ns3:processingError>")
	}
	b.WriteString("</ns3:createReportInput>")
	return b.Bytes()
}

// The framework binds the KoSIT SVRL subset. Generator metadata, comments,
// and non-model attributes (notably the old singular "document") are dropped.
var svrlAttributes = map[string][]string{
	"schematron-output":             {"phase", "schemaVersion", "title"},
	"ns-prefix-in-attribute-values": {"prefix", "uri"},
	"active-pattern":                {"documents", "id", "name", "role"},
	"fired-rule":                    {"context", "flag", "id", "name", "role"},
	"failed-assert":                 {"flag", "id", "location", "role", "test"},
	"successful-report":             {"flag", "id", "location", "role", "test"},
	"diagnostic-reference":          {"diagnostic"},
	"property-reference":            {"property", "role", "scheme"},
	"text":                          {"xml:lang", "xml:space", "fpi", "icon", "see"},
	"dir":                           {"class", "dir"},
	"emph":                          {"class"},
	"span":                          {"class"},
}

func (b *xmlBuffer) svrl(e *helium.Element) {
	name := e.LocalName()
	attrs, ok := svrlAttributes[name]
	if !ok || e.URI() != svrlNS {
		return
	}
	b.WriteString("<ns2:" + name)
	for _, key := range attrs {
		if v, ok := e.GetAttribute(key); ok {
			b.attr(key, v)
		}
	}
	b.WriteByte('>')
	mixed := name == "text" || name == "dir" || name == "emph" || name == "span"
	for node := range helium.Children(e) {
		switch child := node.(type) {
		case *helium.Element:
			if mixed && child.URI() != svrlNS {
				b.element(child, map[string]string{"": scenarioNS}, false)
			} else {
				b.svrl(child)
			}
		case *helium.Text, *helium.CDATASection:
			if mixed {
				textEscape.WriteString(b, string(node.Content()))
			}
		}
	}
	b.WriteString("</ns2:" + name + ">")
}

func (r *SchematronResult) collectMessages(root *helium.Element, levels map[string]string) {
	for e := range helium.ChildElements(root) {
		if e.URI() != svrlNS {
			continue
		}
		switch e.LocalName() {
		case "active-pattern":
			var p Pattern
			p.ID, _ = e.GetAttribute("id")
			p.Name, _ = e.GetAttribute("name")
			p.Role, _ = e.GetAttribute("role")
			p.Documents, _ = e.GetAttribute("documents")
			r.Patterns = append(r.Patterns, p)
		case "fired-rule":
			var rule FiredRule
			rule.ID, _ = e.GetAttribute("id")
			rule.Name, _ = e.GetAttribute("name")
			rule.Role, _ = e.GetAttribute("role")
			rule.Context, _ = e.GetAttribute("context")
			rule.Flag, _ = e.GetAttribute("flag")
			r.FiredRules = append(r.FiredRules, rule)
		case "failed-assert", "successful-report":
			m := Message{Failed: e.LocalName() == "failed-assert"}
			m.ID, _ = e.GetAttribute("id")
			m.Flag, _ = e.GetAttribute("flag")
			m.Role, _ = e.GetAttribute("role")
			m.Test, _ = e.GetAttribute("test")
			m.Location, _ = e.GetAttribute("location")
			if m.Failed {
				m.CustomLevel = levels[m.ID]
			}
			for text := range helium.ChildElements(e) {
				if text.URI() == svrlNS && text.LocalName() == "text" {
					m.Text = string(text.Content())
				}
			}
			r.Messages = append(r.Messages, m)
		}
	}
}

const declaration = `<?xml version="1.0" encoding="UTF-8"?>`

func inScope(e *helium.Element) map[string]string {
	ns := map[string]string{"xml": "http://www.w3.org/XML/1998/namespace"}

	// Extracted HTML inherits the in-scope namespaces of its ancestors.
	var parents []*helium.Element
	for p := e.Parent(); p != nil; p = p.Parent() {
		if parent, ok := p.(*helium.Element); ok {
			parents = append(parents, parent)
		}
	}
	for _, p := range slices.Backward(parents) {
		for _, n := range p.Namespaces() {
			ns[n.Prefix()] = n.URI()
		}
	}
	return ns
}

func serialize(node helium.Node) []byte {
	var b xmlBuffer
	return b.serialize(node)
}

func (b *xmlBuffer) serialize(node helium.Node) []byte {
	b.WriteString(declaration)
	if e, ok := node.(*helium.Element); ok {
		b.element(e, inScope(e), true)
	} else {
		b.children(node, map[string]string{"xml": "http://www.w3.org/XML/1998/namespace"})
	}
	return b.Bytes()
}

func (b *xmlBuffer) children(parent helium.Node, ns map[string]string) {
	for node := range helium.Children(parent) {
		if e, ok := node.(*helium.Element); ok {
			b.element(e, ns, false)
		} else {
			b.content(node)
		}
	}
}

func (b *xmlBuffer) content(node helium.Node) {
	switch n := node.(type) {
	case *helium.Text, *helium.CDATASection, *helium.EntityRef:
		textEscape.WriteString(b, string(n.Content()))
	case *helium.Comment:
		b.WriteString("<!--")
		b.Write(n.Content())
		b.WriteString("-->")
	case *helium.ProcessingInstruction:
		b.WriteString("<?" + n.Name())
		if d := n.Content(); len(d) != 0 {
			b.WriteByte(' ')
			b.Write(d)
		}
		b.WriteString("?>")
	}
}

type binding struct{ key, old string }

// Emit the element name and just the required namespace declarations,
// sorted by prefix. Restore parent bindings after the subtree is complete.
func (b *xmlBuffer) startTag(e *helium.Element, ns map[string]string, standalone bool) []binding {
	b.WriteString("<" + e.Name())
	var changes []binding
	bind := func(key, uri string) {
		if ns[key] != uri {
			changes = append(changes, binding{key, ns[key]})
			ns[key] = uri
		}
	}
	if standalone {
		for k := range ns {
			if k != "xml" {
				changes = append(changes, binding{k, ""})
			}
		}
	}
	for _, n := range e.Namespaces() {
		bind(n.Prefix(), n.URI())
	}
	bind(e.Prefix(), e.URI())
	for _, a := range e.Attributes() {
		if a.Prefix() != "" {
			bind(a.Prefix(), a.URI())
		}
	}
	slices.SortStableFunc(changes, func(a, b binding) int { return strings.Compare(a.key, b.key) })
	for i, c := range changes {
		if i > 0 && c.key == changes[i-1].key {
			continue
		}
		if c.key == "" {
			b.attr("xmlns", ns[c.key])
		} else {
			b.attr("xmlns:"+c.key, ns[c.key])
		}
	}
	return changes
}

func restore(ns map[string]string, changes []binding) {
	for _, c := range slices.Backward(changes) {
		ns[c.key] = c.old
	}
}

// Serialize the result tree independently of xsl:output, as Saxon does for
// XdmDestination.
func (b *xmlBuffer) element(e *helium.Element, ns map[string]string, standalone bool) {
	changes := b.startTag(e, ns, standalone)
	for _, a := range e.Attributes() {
		b.attr(a.Name(), a.Value())
	}
	if e == b.table {
		b.WriteByte('>')
		rows := documentTable{stream: b}
		rows.row(b.invoice, 1)
		b.WriteString("</table>")
	} else if e.FirstChild() == nil {
		b.WriteString("/>")
	} else {
		b.WriteByte('>')
		b.children(e, ns)
		b.WriteString("</" + e.Name() + ">")
	}
	restore(ns, changes)
}

func serializeInput(doc *helium.Document) []byte {
	var b xmlBuffer
	b.inputElement(doc.DocumentElement())
	return b.Bytes()
}

func (b *xmlBuffer) inputElement(e *helium.Element) {
	var prefix string
	switch e.URI() {
	case inputNS:
		prefix = "ns4:"
	case svrlNS:
		prefix = "ns3:"
	case scenarioNS:
		prefix = "ns2:"
	default:
		b.element(e, map[string]string{}, true)
		return
	}
	name := prefix + e.LocalName()
	b.WriteString("<" + name)
	if e.Parent().Type() == helium.DocumentNode {
		b.attr("xmlns:ns4", inputNS)
		b.attr("xmlns:ns3", svrlNS)
		b.attr("xmlns:ns2", scenarioNS)
	}
	for _, a := range e.Attributes() {
		b.attr(a.Name(), a.Value())
	}
	b.WriteByte('>')
	for n := range helium.Children(e) {
		if c, ok := n.(*helium.Element); ok {
			b.inputElement(c)
		} else {
			textEscape.WriteString(b, string(n.Content()))
		}
	}
	b.WriteString("</" + name + ">")
}
