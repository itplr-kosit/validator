package validator

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/lestrrat-go/helium"
)

// matchedTemplates is the constant portion of the two hash-checked stylesheets.
// The renderer takes only the framework-constructed, schema-valid input format.
// Unexpected shapes, processing failures, fallback scenarios, schema errors,
// and unsupported overrides leave the assessment to the XSLT interpreter.
type matchedTemplates struct {
	root, extra, head string
	ns                map[string]string
}

func compileMatchedTemplates(base, entry []byte) *matchedTemplates {
	t := &matchedTemplates{ns: map[string]string{}}
	for i, raw := range [][]byte{base, entry} {
		d, err := parse(raw, "")
		if err != nil {
			return nil
		}
		var ns xmlBuffer
		for _, n := range d.DocumentElement().Namespaces() {
			p := n.Prefix()
			if p == "xs" || p == "xsl" || t.ns[p] != "" {
				continue
			}
			t.ns[p] = n.URI()
			ns.attr("xmlns:"+p, n.URI())
		}
		if i == 0 {
			t.root = ns.String()
			for n := range helium.Descendants(d) {
				if e, ok := n.(*helium.Element); ok && e.URI() == xhtmlNS && e.LocalName() == "style" {
					var head xmlBuffer
					head.WriteString(`<head><title>Prüfbericht</title><meta charset="utf-8"/>`)
					head.value("style", string(e.Content()))
					head.WriteString("</head>")
					t.head = head.String()
				}
			}
		} else {
			t.extra = ns.String()
		}
	}
	if t.head == "" || t.extra == "" {
		return nil
	}
	return t
}

func reportElements(e *helium.Element, ns, name string) []*helium.Element {
	var list []*helium.Element
	if e != nil {
		for child := range helium.ChildElements(e) {
			if child.URI() == ns && child.LocalName() == name {
				list = append(list, child)
			}
		}
	}
	return list
}

func reportChild(e *helium.Element, ns, name string) *helium.Element {
	if items := reportElements(e, ns, name); len(items) == 1 {
		return items[0]
	}
	return nil
}

func reportText(e *helium.Element, ns, name string) string {
	if child := reportChild(e, ns, name); child != nil {
		return string(child.Content())
	}
	return ""
}

func copyReportNode(b *xmlBuffer, e *helium.Element, prefix string) bool {
	if e == nil {
		return false
	}
	name := prefix + e.LocalName()
	b.WriteString("<" + name)
	for _, a := range e.Attributes() {
		if a.URI() != "" {
			return false
		}
		b.attr(a.LocalName(), a.Value())
	}
	b.WriteByte('>')
	for node := range helium.Children(e) {
		switch c := node.(type) {
		case *helium.Element:
			if c.URI() != e.URI() || !copyReportNode(b, c, prefix) {
				return false
			}
		case *helium.Text:
			textEscape.WriteString(b, string(c.Content()))
		default:
			return false
		}
	}
	b.WriteString("</" + name + ">")
	return true
}

func (t *matchedTemplates) documentData(b, html *xmlBuffer, original *helium.Element) {
	b.WriteString("<rep:documentData" + t.extra + ">")
	html.WriteString("<dl" + t.extra + ">")
	// Each path is a separate sequence, in stylesheet order. UBL selects
	// any document element, while the CII paths have a named root.
	for _, q := range []struct{ name, label, path string }{
		{"seller", "Erkannter Rechnungssteller:", "*/cac:AccountingSupplierParty/cac:Party/cac:PartyLegalEntity/cbc:RegistrationName"},
		{"seller", "Erkannter Rechnungssteller:", "rsm:CrossIndustryInvoice/rsm:SupplyChainTradeTransaction/ram:ApplicableHeaderTradeAgreement/ram:SellerTradeParty/ram:Name"},
		{"id", "Erkannte Rechnungsnummer:", "*/cbc:ID"},
		{"id", "Erkannte Rechnungsnummer:", "rsm:CrossIndustryInvoice/rsm:ExchangedDocument/ram:ID"},
		{"issueDate", "Erkanntes Rechnungsdatum:", "*/cbc:IssueDate"},
		{"issueDate", "Erkanntes Rechnungsdatum:", "rsm:CrossIndustryInvoice/rsm:ExchangedDocument/ram:IssueDateTime/udt:DateTimeString"},
	} {
		nodes := []*helium.Element{original}
		for i, part := range strings.Split(q.path, "/") {
			p, local, _ := strings.Cut(part, ":")
			if i == 0 {
				if part != "*" && (original.LocalName() != local || original.URI() != t.ns[p]) {
					nodes = nil
					break
				}
				continue
			}
			var next []*helium.Element
			for _, n := range nodes {
				next = append(next, reportElements(n, t.ns[p], local)...)
			}
			nodes = next
		}
		for _, n := range nodes {
			value := string(n.Content())
			b.value(q.name, value)
			html.value("dt", q.label)
			html.value("dd", value)
		}
	}
	b.WriteString("</rep:documentData>")
	html.WriteString("</dl>")
}

type reportStep struct {
	name, id                      string
	errors, warnings, information int
}

type reportMessages struct {
	steps                      []reportStep
	errors, warnings, adjusted int
	detail                     xmlBuffer
}

// XPath normalize-space() collapses just the four XML whitespace
// characters. In particular, UBL diagnostics can end in nonbreaking spaces.
func normalizeReportSpace(text string) string {
	return strings.Join(strings.FieldsFunc(text, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\r' || r == '\n'
	}), " ")
}

// Keep the raw counts used for conformance separate from custom levels,
// which affect the recommendation and the per-message HTML annotations.
func (m *reportMessages) step(b *xmlBuffer, e *helium.Element, id string, levels map[string]string) bool {
	if e == nil || len(reportElements(e, inputNS, "xmlSyntaxError")) > 0 {
		return false
	}
	resources := reportElements(e, scenarioNS, "resource")
	step := reportStep{id: id}
	var body xmlBuffer
	var names []string
	for _, res := range resources {
		if !copyReportNode(&body, res, "s:") {
			return false
		}
		names = append(names, reportText(res, scenarioNS, "name"))
	}
	step.name = strings.Join(names, " ")
	if e.LocalName() == "validationResultsSchematron" {
		output := reportChild(reportChild(e, inputNS, "results"), svrlNS, "schematron-output")
		if output == nil {
			return false
		}
		// The stylesheet's //s:customLevel includes arbitrary foreign markup
		// embedded in mixed SVRL text. Let XSLT handle such overrides.
		for node := range helium.Descendants(output) {
			if el, ok := node.(*helium.Element); ok && el.URI() == scenarioNS && el.LocalName() == "customLevel" {
				return false
			}
		}
		seq := 0
		for n := range helium.ChildElements(output) {
			if n.URI() != svrlNS || (n.LocalName() != "failed-assert" && n.LocalName() != "successful-report") {
				continue
			}
			seq++
			mid := id + "." + strconv.Itoa(seq)
			flag, _ := n.GetAttribute("flag")
			role, _ := n.GetAttribute("role")
			code, hasCode := n.GetAttribute("id")
			if !hasCode {
				code = "UNSPECIFIC"
			}
			loc, hasLoc := n.GetAttribute("location")
			level := "error"
			switch {
			case flag == "fatal" || flag == "error" || role == "fatal" || role == "error":
			case flag == "warn" || flag == "warning" || role == "warn" || role == "warning":
				level = "warning"
			case flag == "info" || flag == "information" || role == "info" || role == "information":
				level = "information"
			}
			switch level {
			case "error":
				step.errors++
			case "warning":
				step.warnings++
			default:
				step.information++
			}
			adjusted := level
			if override, ok := levels[code]; ok && code != "PROCESSING_ERROR" {
				adjusted = override
			}
			if adjusted == "error" {
				m.adjusted++
			}
			textNode := reportChild(n, svrlNS, "text")
			if textNode == nil || len(reportElements(n, inputNS, "location")) != 0 {
				return false
			}
			text := string(textNode.Content())
			body.WriteString(`<rep:message id="` + mid + `" level="` + level + `"`)
			if hasLoc {
				body.attr("xpathLocation", loc)
			}
			body.attr("code", code)
			body.WriteByte('>')
			textEscape.WriteString(&body, text)
			body.WriteString("</rep:message>")
			// adjusted is a validated level, never arbitrary SVRL text.
			row := `<tr class="` + adjusted + `">`
			m.detail.WriteString(row)
			for _, v := range []string{mid, code, adjusted} {
				m.detail.WriteString(`<td rowspan="2">`)
				textEscape.WriteString(&m.detail, v)
				m.detail.WriteString("</td>")
			}
			m.detail.value("td", normalizeReportSpace(text))
			m.detail.WriteString("</tr>" + row)
			if hasLoc {
				loc = "Pfad: " + loc
			}
			m.detail.value("td", loc)
			m.detail.WriteString("</tr>")
		}
	}
	m.steps = append(m.steps, step)
	m.errors += step.errors
	m.warnings += step.warnings
	b.WriteString(`<rep:validationStepResult id="` + id + `" valid="` + strconv.FormatBool(step.errors+step.warnings == 0) + `">`)
	b.Write(body.Bytes())
	b.WriteString("</rep:validationStepResult>")
	return true
}

func (m *reportMessages) assessment(b *xmlBuffer) {
	b.WriteString(`<p class="important"><b>Konformitätsprüfung: </b>Das geprüfte Dokument enthält `)
	if m.errors+m.warnings == 0 {
		b.WriteString("weder Fehler noch Warnungen. Es ist konform zu den formalen Vorgaben.")
	} else {
		fmt.Fprintf(b, "%d Fehler / %d Warnungen. Es ist <b>nicht konform</b> zu den formalen Vorgaben.", m.errors, m.warnings)
	}
	b.WriteString("</p>")
	if m.detail.Len() > 0 {
		b.WriteString(`<p>Übersicht der Validierungsergebnisse:</p><table class="tbl-errors"><thead><tr><th>Prüfschritt</th><th>Fehler</th><th>Warnungen</th><th>Informationen</th></tr></thead><tbody>`)
		for _, s := range m.steps {
			b.WriteString("<tr>")
			b.value("td", s.name+" ("+s.id+")")
			for _, n := range []int{s.errors, s.warnings, s.information} {
				fmt.Fprintf(b, `<td style="width: 30mm;">%d</td>`, n)
			}
			b.WriteString("</tr>")
		}
		b.WriteString(`</tbody></table><p>Validierungsergebnisse im Detail:</p><table class="tbl-errors"><thead><tr><th style="width: 30mm;">Pos</th><th style="width: 25mm;">Code</th><th style="width: 25mm;">Adj. Grad</th><th>Text</th></tr></thead><tbody>`)
		b.Write(m.detail.Bytes())
		b.WriteString("</tbody></table>")
	}
	switch {
	case m.adjusted > 0:
		b.WriteString(`<p class="important error">Bewertung: Es wird empfohlen das Dokument zurückzuweisen.</p>`)
	case m.errors > 0:
		b.WriteString(`<p class="important">Bewertung: Es wird empfohlen das Dokument anzunehmen und zu verarbeiten, da die vorhandenen Fehler derzeit toleriert werden.</p>`)
	default:
		b.WriteString(`<p class="important">Bewertung: Es wird empfohlen das Dokument anzunehmen und weiter zu verarbeiten.</p>`)
	}
}

// render is called only with the validator's own createReportInput tree.
// Build a fresh DOM so XPath consumers and the serializers observe identical
// names, namespaces, attributes and text in the two execution paths.
func (t *matchedTemplates) render(input, original *helium.Document) *helium.Document {
	if t == nil {
		return nil
	}
	root := input.DocumentElement()
	scenario := reportChild(root, scenarioNS, "scenario")
	name := reportText(scenario, scenarioNS, "name")
	if name == "" || strings.Contains(strings.ToLower(name), "fallback") || len(reportElements(root, inputNS, "processingError")) > 0 {
		return nil
	}
	stamp, err := time.Parse(time.RFC3339Nano, reportText(root, inputNS, "timestamp"))
	if err != nil {
		return nil
	}
	levels := map[string]string{}
	for _, e := range reportElements(reportChild(scenario, scenarioNS, "createReport"), scenarioNS, "customLevel") {
		level, _ := e.GetAttribute("level")
		if level != "error" && level != "information" && level != "warning" {
			return nil
		}
		for _, code := range strings.Fields(string(e.Content())) {
			if levels[code] != "" {
				return nil
			}
			levels[code] = level
		}
	}
	var m reportMessages
	var steps xmlBuffer
	if !m.step(&steps, reportChild(root, inputNS, "validationResultsXmlSchema"), "val-xsd", levels) {
		return nil
	}
	for i, e := range reportElements(root, inputNS, "validationResultsSchematron") {
		if !m.step(&steps, e, "val-sch."+strconv.Itoa(i+1), levels) {
			return nil
		}
	}
	if !m.step(&steps, reportChild(root, inputNS, "validationResultsWellformedness"), "val-xml", levels) {
		return nil
	}
	var b, details xmlBuffer
	b.WriteString(`<rep:report` + t.root + ` varlVersion="1.0.0" valid="` + strconv.FormatBool(m.errors+m.warnings == 0) + `">`)
	for _, k := range []string{"engine", "timestamp", "documentIdentification"} {
		if !copyReportNode(&b, reportChild(root, inputNS, k), "rep:") {
			return nil
		}
	}
	b.WriteString("<rep:scenarioMatched>")
	if !copyReportNode(&b, scenario, "s:") {
		return nil
	}
	t.documentData(&b, &details, original.DocumentElement())
	b.Write(steps.Bytes())
	result := "rep:accept"
	if m.adjusted > 0 {
		result = "rep:reject"
	}
	b.WriteString(`</rep:scenarioMatched><rep:assessment><` + result + `><rep:explanation><html xmlns="` + xhtmlNS + `" data-report-type="report">`)
	b.WriteString(t.head)
	b.WriteString(`<body><h1>Prüfbericht</h1><div class="metadata"><p class="important">Angaben zum geprüften Dokument</p><dl><dt>Referenz:</dt>`)
	b.value("dd", reportText(reportChild(root, inputNS, "documentIdentification"), inputNS, "documentReference"))
	b.value("dt", "Zeitpunkt der Prüfung:")
	b.value("dd", fmt.Sprintf("%d.%d.%d %d:%02d:%02d", stamp.Day(), stamp.Month(), stamp.Year(), stamp.Hour(), stamp.Minute(), stamp.Second()))
	b.value("dt", "Erkannter Dokumenttyp:")
	b.value("dd", name)
	b.WriteString("</dl>")
	b.Write(details.Bytes())
	b.WriteString("</div>")
	m.assessment(&b)
	b.WriteString(`<p class="important">Inhalt des Rechnungsdokuments:</p><table class="document"/><p class="info">Dieser Prüfbericht wurde erstellt mit `)
	textEscape.WriteString(&b, reportText(reportChild(root, inputNS, "engine"), inputNS, "name"))
	b.WriteString(".</p></body></html></rep:explanation></" + result + "></rep:assessment></rep:report>")
	doc, err := parse(b.Bytes(), "")
	if err != nil {
		return nil
	}
	return doc
}
