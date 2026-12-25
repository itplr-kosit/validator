package validator

import (
	"strings"

	"github.com/lestrrat-go/helium"
)

const xhtmlNS = "http://www.w3.org/1999/xhtml"

// HTML extracts standalone XHTML reports in document order. The untyped
// report name "null" is the suffix used by the Java command line.
func (r *Result) HTML() []HTML {
	var matches []HTML
	if r.Document == nil {
		return nil
	}
	for node := range helium.Descendants(r.Document) {
		e, ok := node.(*helium.Element)
		if !ok || e.URI() != xhtmlNS || e.LocalName() != "html" {
			continue
		}
		name, ok := e.GetAttribute("data-report-type")
		if !ok {
			name = "null"
		}
		matches = append(matches, HTML{Type: name, Content: serializeHTML(e)})
	}
	return matches
}

var htmlAttrEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", "\"", "&#34;", "\n", "&#xA;", "\r", "&#xD;", "\t", "&#x9;")

type htmlWriter struct {
	xmlBuffer
	ns map[string]string
}

func serializeHTML(e *helium.Element) []byte {
	w := htmlWriter{ns: inScope(e)}
	w.WriteString(declaration)
	w.element(e, 0, false)
	return w.Bytes()
}

func inline(name string) bool {
	switch name {
	case "a", "abbr", "acronym", "applet", "area", "audio", "b", "basefont",
		"bdi", "bdo", "big", "br", "button", "canvas", "cite", "code", "data",
		"datalist", "del", "dfn", "em", "embed", "font", "i", "iframe", "img",
		"input", "ins", "kbd", "label", "map", "mark", "math", "meter", "noscript",
		"object", "output", "picture", "progress", "q", "ruby", "s", "samp",
		"script", "select", "small", "span", "strike", "strong", "sub", "sup", "svg",
		"template", "textarea", "time", "tt", "u", "var", "video", "wbr":
		return true
	}
	return false
}

func void(name string) bool {
	switch name {
	case "area", "base", "basefont", "br", "col", "embed", "frame", "hr", "img", "input", "isindex", "link", "meta", "param":
		return true
	}
	return false
}

// The XHTML serializer escapes non-ASCII characters in URI attributes
// without re-escaping existing percent escapes.
func uriValue(element, name, value string) string {
	switch element + "." + name {
	case "a.href", "a.name", "applet.codebase", "area.href", "base.href",
		"blockquote.cite", "body.background", "button.datasrc", "del.cite",
		"div.datasrc", "form.action", "frame.longdesc", "frame.src", "head.profile",
		"iframe.longdesc", "iframe.src", "img.longdesc", "img.src", "img.usemap",
		"input.datasrc", "input.src", "input.usemap", "ins.cite", "link.href",
		"object.archive", "object.classid", "object.codebase", "object.data",
		"object.datasrc", "object.usemap", "q.cite", "script.for", "script.src",
		"select.datasrc", "span.datasrc", "table.datasrc", "textarea.datasrc":
	default:
		return value
	}
	const hex = "0123456789ABCDEF"
	var out strings.Builder
	start := 0
	for i := range len(value) {
		c := value[i]
		if c >= 0x20 && c <= 0x7e {
			continue
		}
		out.WriteString(value[start:i])
		out.WriteByte('%')
		out.WriteByte(hex[c>>4])
		out.WriteByte(hex[c&15])
		start = i + 1
	}
	if start == 0 {
		return value
	}
	out.WriteString(value[start:])
	return out.String()
}

func (w *htmlWriter) indent(depth int) {
	w.WriteByte('\n')
	w.WriteString(strings.Repeat("   ", depth))
}

func (w *htmlWriter) text(text string, depth int) {
	// Preserve hard breaks and wrap long text nodes at the next space.
	start, column := 0, 0
	for i, ch := range text {
		if i < start {
			continue
		}
		if ch == '\n' || ch == ' ' && column > 80 {
			textEscape.WriteString(w, text[start:i])
			w.indent(depth)
			column = 0
			start = i + 1
			for start < len(text) && text[start] == ' ' {
				start++
			}
		} else {
			column++
		}
	}
	textEscape.WriteString(w, text[start:])
}

func (w *htmlWriter) element(e *helium.Element, depth int, preserve bool) {
	changes := w.startTag(e, w.ns, depth == 0)
	defer restore(w.ns, changes)
	name := e.LocalName()
	for _, a := range e.Attributes() {
		w.WriteString(" " + a.Name() + "=\"")
		htmlAttrEscape.WriteString(w, uriValue(name, a.Name(), a.Value()))
		w.WriteByte('"')
	}
	if e.FirstChild() == nil && e.URI() == xhtmlNS && void(name) {
		w.WriteString(" />")
		return
	}
	w.WriteByte('>')
	preserve = preserve || name == "pre" || name == "style" || name == "script" || name == "textarea"
	head := name == "head" && e.URI() == xhtmlNS
	afterTag, lastInline := false, false
	if head {
		w.indent(depth + 1)
		w.WriteByte('<')
		if e.Prefix() != "" {
			w.WriteString(e.Prefix() + ":")
		}
		w.WriteString(`meta http-equiv="Content-Type" content="text/html; charset=UTF-8" />`)
		afterTag = true
	}
	for node := range helium.Children(e) {
		switch child := node.(type) {
		case *helium.Element:
			if head && child.LocalName() == "meta" {
				equiv, _ := child.GetAttribute("http-equiv")
				_, charset := child.GetAttribute("charset")
				if charset || strings.EqualFold(equiv, "content-type") {
					continue
				}
			}
			isInline := inline(child.LocalName())
			if !preserve && !isInline && !lastInline {
				w.indent(depth + 1)
			}
			w.element(child, depth+1, preserve)
			afterTag, lastInline = true, isInline
		case *helium.Text, *helium.CDATASection, *helium.EntityRef:
			if preserve {
				w.content(child)
			} else {
				w.text(string(child.Content()), depth+1)
			}
			afterTag, lastInline = false, false
		default:
			if !preserve && afterTag && child.Type() == helium.CommentNode {
				w.indent(depth + 1)
			}
			w.content(child)
			afterTag = false
		}
	}
	if !preserve && afterTag && !lastInline && !inline(name) {
		w.indent(depth)
	}
	w.WriteString("</" + e.Name() + ">")
}
