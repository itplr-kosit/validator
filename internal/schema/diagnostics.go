package schema

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/jacoelho/xsd/pkg/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

type location struct{ line, col int64 }

var quotedAttribute = regexp.MustCompile(`"[^"]*"|'[^']*'`)

// Xerces still checks content after rejecting xsi:nil on a non-nillable
// element. On those tags alone, retry with xsi:nil="0" to keep the attribute
// error while enabling content validation. Preserve the document's offsets.
func nonNillableContent(data []byte, err error) []byte {
	tags := make(map[location]bool)
	for _, issue := range xsderrors.Flatten(err) {
		if d, ok := issue.(*xsderrors.Error); ok && d.Code() == xsderrors.CodeValidationNil && strings.Contains(d.Message(), "is not nillable") {
			tags[location{d.Line(), d.Column()}] = true
		}
	}
	var reader xmlstream.Reader
	if len(tags) == 0 || reader.Reset(bytes.NewReader(data), xmlstream.Config{}) != nil {
		return nil
	}
	defer reader.Detach()
	var retry []byte
	for len(tags) > 0 {
		t, readErr := reader.Next()
		if readErr != nil {
			return nil
		}
		key := location{t.Line, t.Column}
		if t.Kind != xmlstream.KindStart || !tags[key] {
			continue
		}
		delete(tags, key)
		for i, a := range t.Start.Attr {
			if a.Name.Space != "http://www.w3.org/2001/XMLSchema-instance" || a.Name.Local != "nil" {
				continue
			}
			value, _ := reader.AttrValue(&t.Start.Attr[i])
			if v := strings.TrimSpace(value); v != "true" && v != "1" {
				break
			}
			if retry == nil {
				retry = bytes.Clone(data)
			}
			// Start.Attr includes namespace declarations in source order.
			tag := retry[t.StartOffset:t.EndOffset]
			span := quotedAttribute.FindAllIndex(tag, i+1)[i]
			raw := tag[span[0]+1 : span[1]-1]
			next := byte('0')
			for j, b := range raw {
				if b != '\r' && b != '\n' {
					raw[j], next = next, ' '
				}
			}
			break
		}
	}
	return retry
}

// SAX columns count UTF-16 code units, even for UTF-8 input.
func (p *location) advance(data []byte, start, end int64) {
	for i, r := range string(data[start:end]) {
		switch r {
		case '\n':
			p.line++
			p.col = 1
		case '\r':
			next := int(start) + i + 1
			if next == len(data) || data[next] != '\n' {
				p.line++
				p.col = 1
			}
		case '\uFEFF':
			if i != 0 || start != 0 {
				p.col++
			}
		default:
			p.col += int64(utf16.RuneLen(r))
		}
	}
}

type scope struct {
	name, previous  xml.Name
	qname, typeName string
	model           *content
	contentError    bool
	atEnd           []string
	text            []byte
}

// Xerces reports the position immediately following a start or end tag.
// The validator's diagnostics instead point to the first byte of a token.
// Revisit only rejected instances to locate these tags, recover the original
// prefixes, and avoid cascading content errors for the same parent.
func diagnostics(data []byte, err error, index func() *declarations) []Error {
	var result []Error
	pending := make(map[location][]*xsderrors.Error)
	// The XSD engine shortens long values in diagnostics. Xerces reports
	// the full value, including invalid attachments. Collect decoded text
	// only when a facet diagnostic has the truncation marker.
	recoverText := false
	all := xsderrors.Flatten(err)
	for _, e := range all {
		if d, ok := e.(*xsderrors.Error); ok {
			if d.Code() == xsderrors.CodeValidationFacet && strings.Contains(d.Message(), `"...`) {
				recoverText = true
			}
			key := location{d.Line(), d.Column()}
			pending[key] = append(pending[key], d)
		} else {
			result = append(result, Error{Message: e.Error(), Severity: "SEVERITY_ERROR"})
		}
	}
	var reader xmlstream.Reader
	if xsderrors.IsConclusiveValidation(err) && reader.Reset(bytes.NewReader(data), xmlstream.Config{}) == nil {
		defer reader.Detach()
		stack := []scope{{}}
		pos := location{1, 1}
		offset := int64(0)
		for {
			t, readErr := reader.Next()
			if readErr != nil {
				break
			}
			pos.advance(data, offset, t.EndOffset)
			offset = t.EndOffset
			add := func(msg string) { result = append(result, Error{msg, "SEVERITY_ERROR", int(pos.line), int(pos.col)}) }
			if t.Kind == xmlstream.KindStart {
				name := t.Start.Name
				raw := data[t.StartOffset+1 : t.EndOffset]
				qname := string(raw[:bytes.IndexAny(raw, " \t\r\n/>")])
				model, typeName := index().lookup(stack[len(stack)-1].model, name)
				stack = append(stack, scope{name: name, qname: qname, model: model, typeName: typeName})
			}
			el := &stack[len(stack)-1]
			if recoverText && t.Kind == xmlstream.KindCharData {
				el.text = append(el.text, t.Data...)
			}
			parent := el
			if t.Kind == xmlstream.KindStart {
				parent = &stack[len(stack)-2]
			}
			if t.Kind == xmlstream.KindEnd {
				for _, msg := range el.atEnd {
					add(msg)
				}
			}
			key := location{t.Line, t.Column}
			for _, d := range pending[key] {
				for _, msg := range translate(d, el, parent) {
					add(msg)
				}
			}
			delete(pending, key)
			if t.Kind == xmlstream.KindStart {
				parent.previous = el.name
			}
			if t.Kind == xmlstream.KindEnd {
				stack = stack[:len(stack)-1]
			}
			if len(pending) == 0 && len(stack) == 1 {
				break
			}
		}
	}
	// Preserve diagnostics with no matching token, e.g. parser/limit errors.
	for _, e := range all {
		if d, ok := e.(*xsderrors.Error); ok && pending[location{d.Line(), d.Column()}] != nil {
			result = append(result, Error{d.Message(), "SEVERITY_ERROR", int(d.Line()), int(d.Column())})
		}
	}
	if len(result) == 0 {
		return []Error{{Message: err.Error(), Severity: "SEVERITY_ERROR"}}
	}
	return result
}

func translate(d *xsderrors.Error, el, parent *scope) []string {
	msg := d.Message()
	switch d.Code() {
	case xsderrors.CodeValidationRoot:
		msg = fmt.Sprintf("cvc-elt.1.a: Cannot find the declaration of element '%s'.", el.qname)
	case xsderrors.CodeValidationElement:
		if !strings.HasPrefix(msg, "unexpected child element ") {
			if v := quotedValues(msg); len(v) == 2 && strings.Contains(msg, "does not match fixed value") {
				msg = fmt.Sprintf("cvc-elt.5.2.2.2.2: The value '%s' of element '%s' does not match the {value constraint} value '%s'.", v[0], el.qname, v[1])
			}
			break
		}
		if parent.contentError {
			return nil
		}
		parent.contentError = true
		if expected := parent.expected(msg); expected != "" {
			msg = fmt.Sprintf("cvc-complex-type.2.4.a: Invalid content was found starting with element '%s'. One of '%s' is expected.", formatName(el.name), expected)
		} else if parent.model != nil && len(parent.model.children) == 0 {
			parent.atEnd = append(parent.atEnd, emptyContent(parent.qname))
			return nil
		} else {
			// Xerces uses the original QName when no more children are allowed.
			msg = fmt.Sprintf("cvc-complex-type.2.4.d: Invalid content was found starting with element '%s'. No child element is expected at this point.", el.qname)
		}
	case xsderrors.CodeValidationContent:
		if strings.Contains(msg, "has simple content") {
			parent.atEnd = append(parent.atEnd, invalidSimpleContent(parent.qname))
			return nil
		}
		if strings.Contains(msg, "has a simple type") {
			parent.atEnd = append(parent.atEnd, fmt.Sprintf("cvc-type.3.1.2: Element '%s' is a simple type, so it must have no element information item [children].", parent.qname))
			return nil
		}
		if el.contentError {
			return nil
		}
		if expected := el.expected(msg); expected != "" {
			msg = fmt.Sprintf("cvc-complex-type.2.4.b: The content of element '%s' is not complete. One of '%s' is expected.", el.qname, expected)
		}
	case xsderrors.CodeValidationAttribute:
		if values := quotedValues(msg); len(values) > 0 {
			switch {
			case strings.HasPrefix(msg, "missing required attribute"):
				msg = fmt.Sprintf("cvc-complex-type.4: Attribute '%s' must appear on element '%s'.", values[0], el.qname)
			case len(values) == 3 && strings.Contains(msg, "expected fixed value"):
				msg = fmt.Sprintf("cvc-complex-type.3.1: Value '%[1]s' of attribute '%[2]s' of element '%[3]s' is not valid with respect to the corresponding attribute use. Attribute '%[2]s' has a fixed value of '%[4]s'.", values[1], values[0], el.qname, values[2])
			case strings.Contains(msg, "has a simple type"):
				msg = fmt.Sprintf("cvc-type.3.1.1: Element '%s' is a simple type, so it cannot have attributes, excepting those whose namespace name is identical to 'http://www.w3.org/2001/XMLSchema-instance' and whose [local name] is one of 'type', 'nil', 'schemaLocation' or 'noNamespaceSchemaLocation'. However, the attribute, '%s' was found.", el.qname, values[0])
			case strings.Contains(msg, "is not allowed"):
				msg = fmt.Sprintf("cvc-complex-type.3.2.2: Attribute '%s' is not allowed to appear in element '%s'.", values[0], el.qname)
			}
		}
	case xsderrors.CodeValidationText:
		if len(el.atEnd) == 0 {
			if strings.Contains(msg, "content type is empty") {
				el.atEnd = append(el.atEnd, emptyContent(el.qname))
			} else {
				el.atEnd = append(el.atEnd, fmt.Sprintf("cvc-complex-type.2.3: Element '%s' cannot have character [children], because the type's content type is element-only.", el.qname))
			}
		}
		return nil
	case xsderrors.CodeValidationFacet:
		return el.facet(msg)
	case xsderrors.CodeValidationType:
		if v := quotedValues(msg); len(v) > 0 && strings.Contains(msg, "no global type declaration") {
			msg = fmt.Sprintf("cvc-elt.4.2: Cannot resolve '%s' to a type definition for element '%s'.", v[0], el.qname)
		}
	case xsderrors.CodeValidationNil:
		switch {
		case strings.Contains(msg, "is not nillable"):
			msg = fmt.Sprintf("cvc-elt.3.1: Attribute 'http://www.w3.org/2001/XMLSchema-instance,nil' must not appear on element '%[1]s', because the {nillable} property of '%[1]s' is false.", el.qname)
		case strings.HasPrefix(msg, "an element with xsi:nil="):
			parent.atEnd = append(parent.atEnd, fmt.Sprintf("cvc-elt.3.2.1: Element '%s' cannot have character or element information [children], because 'http://www.w3.org/2001/XMLSchema-instance,nil' is specified.", parent.qname))
			return nil
		case strings.HasPrefix(msg, "xsi:nil has value "):
			if names := quotedValues(msg); len(names) > 0 {
				return []string{fmt.Sprintf("cvc-datatype-valid.1.2.1: '%s' is not a valid value for 'boolean'.", names[0]), invalidAttribute(el.qname, "xsi:nil", names[0], "boolean")}
			}
		}
	}
	return []string{msg}
}

func invalidSimpleContent(name string) string {
	return fmt.Sprintf("cvc-complex-type.2.2: Element '%s' must have no element [children], and the value must be valid.", name)
}

func invalidAttribute(element, attr, value, typeName string) string {
	return fmt.Sprintf("cvc-attribute.3: The value '%s' of attribute '%s' on element '%s' is not valid with respect to its type, '%s'.", value, attr, element, typeName)
}

func emptyContent(name string) string {
	return fmt.Sprintf("cvc-complex-type.2.1: Element '%s' must have no character or element information item [children], because the type's content type is empty.", name)
}

func formatName(name xml.Name) string {
	if name.Space == "" {
		return name.Local
	}
	return "{\"" + name.Space + "\":" + name.Local + "}"
}

func (el *scope) expected(msg string) string {
	_, rest, ok := strings.Cut(msg, "; expected next child [")
	if !ok {
		return ""
	}
	var names []xml.Name
	for _, s := range quotedValues(rest) {
		if uri, local, ok := strings.Cut(strings.TrimPrefix(s, "{"), "}"); ok {
			names = append(names, xml.Name{Space: uri, Local: local})
		} else {
			names = append(names, xml.Name{Local: s})
		}
	}
	if len(names) == 0 {
		return ""
	}
	var parts []string
	for _, name := range el.model.expected(names, strings.HasSuffix(rest, ", ...]"), el.previous) {
		parts = append(parts, strings.Trim(formatName(name), "{}"))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

var quoted = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)
var lengthFacet = regexp.MustCompile(` has length (\d+) \w+; expected (at least|at most|exactly) (\d+)$`)
var digitFacet = regexp.MustCompile(` has (\d+) (total|fraction)\w* digits?; \w+ permits at most (\d+)$`)

func quotedValues(msg string) []string {
	var values []string
	for _, s := range quoted.FindAllString(msg, -1) {
		if value, err := strconv.Unquote(s); err == nil {
			values = append(values, value)
		}
	}
	return values
}

func (el *scope) facet(msg string) []string {
	values := quotedValues(msg)
	attr := ""
	if strings.HasPrefix(msg, "invalid attribute ") && len(values) > 0 {
		attr, values = values[0], values[1:]
	}
	if len(values) == 0 {
		return []string{msg}
	}
	value := values[0]
	if attr == "" && strings.Contains(msg, `"...`) && len(el.text) > len(value) && bytes.HasPrefix(el.text, []byte(value)) {
		value = string(el.text)
	}
	typeName := el.typeName
	var reason string
	if _, rest, ok := strings.Cut(msg, " is not valid for xs:"); ok {
		typeName, _, _ = strings.Cut(rest, ":")
		base := typeName
		if strings.HasSuffix(msg, ": invalid integer") {
			base = "integer"
		}
		reason = fmt.Sprintf("cvc-datatype-valid.1.2.1: '%s' is not a valid value for '%s'.", strings.TrimSpace(value), base)
	} else if check := lengthFacet.FindStringSubmatch(msg); check != nil {
		facet := map[string]string{"at least": "minLength", "at most": "maxLength", "exactly": "length"}[check[2]]
		reason = fmt.Sprintf("cvc-%[1]s-valid: Value '%[2]s' with length = '%[3]s' is not facet-valid with respect to %[1]s '%[4]s' for type '%[5]s'.", facet, value, check[1], check[3], typeName)
	} else if check := digitFacet.FindStringSubmatch(msg); check != nil {
		reason = fmt.Sprintf("cvc-%[1]sDigits-valid: Value '%[2]s' has %[3]s %[1]s digits, but the number of %[1]s digits has been limited to %[4]s.", check[2], value, check[1], check[3])
	} else if len(values) > 1 {
		switch {
		case strings.Contains(msg, " is not one of "):
			reason = fmt.Sprintf("cvc-enumeration-valid: Value '%s' is not facet-valid with respect to enumeration '[%s]'. It must be a value from the enumeration.", value, strings.Join(values[1:], ", "))
		case strings.Contains(msg, " does not satisfy "):
			_, rest, _ := strings.Cut(msg, " does not satisfy ")
			facet, _, _ := strings.Cut(rest, " ")
			reason = fmt.Sprintf("cvc-%[1]s-valid: Value '%[2]s' is not facet-valid with respect to %[1]s '%[3]s' for type '%[4]s'.", facet, value, values[1], typeName)
		}
	}
	if reason == "" {
		return []string{msg}
	}
	if attr != "" {
		return []string{reason, invalidAttribute(el.qname, attr, value, typeName)}
	}
	if el.model != nil && el.model.complex {
		return []string{reason, invalidSimpleContent(el.qname)}
	}
	return []string{reason, fmt.Sprintf("cvc-type.3.1.3: The value '%s' of element '%s' is not valid.", value, el.qname)}
}
