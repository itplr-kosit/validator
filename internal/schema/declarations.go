package schema

import (
	"bytes"
	"encoding/xml"
	"slices"
	"strings"

	"github.com/jacoelho/xsd/pkg/xmlstream"
)

// The XSD validator sorts and truncates its expected-name lists. Keep a
// separate, lazy index of declaration order for Xerces-style error messages.
// This index is never consulted to decide whether a document is valid.
type declarations struct {
	elements map[xml.Name]*element
	types    map[xml.Name]*content
}

type element struct {
	name, typeName   xml.Name
	inline           *content
	optional, repeat bool
}

type content struct {
	complex, sequence bool
	children          []*element
}

func readDeclarations(documents [][]byte) *declarations {
	d := &declarations{map[xml.Name]*element{}, map[xml.Name]*content{}}
	for _, data := range documents {
		d.index(data)
	}
	return d
}

func (d *declarations) index(data []byte) {
	var r xmlstream.Reader
	if r.Reset(bytes.NewReader(data), xmlstream.Config{}) != nil {
		return
	}
	defer r.Detach()
	var namespace string
	var qualified bool
	type frame struct {
		element *element
		content *content
	}
	stack := []frame{{}}
	for {
		t, err := r.Next()
		if err != nil {
			return
		}
		switch t.Kind {
		case xmlstream.KindEnd:
			stack = stack[:len(stack)-1]
		case xmlstream.KindStart:
			parent := stack[len(stack)-1]
			stack = append(stack, parent)
			f := &stack[len(stack)-1]
			if t.Start.Name.Space != "http://www.w3.org/2001/XMLSchema" {
				continue
			}
			attr := func(name string) string {
				for i, a := range t.Start.Attr {
					if a.Name.Space == "" && a.Name.Local == name {
						v, _ := r.AttrValue(&t.Start.Attr[i])
						return strings.TrimSpace(v)
					}
				}
				return ""
			}
			resolve := func(name string) xml.Name {
				prefix, local, ok := strings.Cut(name, ":")
				if !ok {
					prefix, local = "", name
				}
				uri, _ := r.Lookup(prefix)
				return xml.Name{Space: uri, Local: local}
			}
			switch t.Start.Name.Local {
			case "schema":
				namespace = attr("targetNamespace")
				qualified = attr("elementFormDefault") == "qualified"
			case "element":
				name := xml.Name{Local: attr("name")}
				form := attr("form")
				if ref := attr("ref"); ref != "" {
					name = resolve(ref)
				} else if len(stack) == 3 || form == "qualified" || (form == "" && qualified) {
					name.Space = namespace
				}
				maxOccurs := attr("maxOccurs")
				e := &element{name: name, typeName: resolve(attr("type")), optional: attr("minOccurs") == "0", repeat: maxOccurs != "" && maxOccurs != "1"}
				if len(stack) == 3 {
					d.elements[name] = e
				} else if c := parent.content; c != nil {
					c.children = append(c.children, e)
				}
				*f = frame{element: e}
			case "complexType", "simpleType":
				c := &content{complex: t.Start.Name.Local == "complexType"}
				if name := attr("name"); name != "" {
					d.types[xml.Name{Space: namespace, Local: name}] = c
				} else if parent.element != nil {
					parent.element.inline = c
				}
				*f = frame{content: c}
			case "sequence":
				if parent.content != nil {
					parent.content.sequence = true
				}
			case "attribute", "annotation":
				*f = frame{}
			}
		}
	}
}

// lookup gets the element type in the current parent scope, falling back to
// a global declaration for references.
func (d *declarations) lookup(parent *content, name xml.Name) (*content, string) {
	e := d.elements[name]
	if parent != nil {
		for _, c := range parent.children {
			if c.name == name && (c.inline != nil || c.typeName.Local != "") {
				e = c
				break
			}
		}
	}
	if e == nil {
		return nil, ""
	}
	if e.inline != nil {
		return e.inline, "#AnonType_" + name.Local
	}
	return d.types[e.typeName], e.typeName.Local
}

func (c *content) expected(names []xml.Name, truncated bool, previous xml.Name) []xml.Name {
	if c == nil || len(names) < 2 {
		return names
	}
	var ordered []xml.Name
	if truncated && c.sequence {
		start := 0
		for i, child := range c.children {
			if child.name == previous {
				start = i
				if !child.repeat {
					start++
				}
				break
			}
		}
		for _, child := range c.children[start:] {
			ordered = append(ordered, child.name)
			if !child.optional && child.name != previous {
				break
			}
		}
		for _, name := range names {
			if !slices.Contains(ordered, name) {
				return names
			}
		}
		return ordered
	}
	for _, child := range c.children {
		if slices.Contains(names, child.name) && !slices.Contains(ordered, child.name) {
			ordered = append(ordered, child.name)
		}
	}
	if len(ordered) == len(names) {
		return ordered
	}
	return names
}
