package validator

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/lestrrat-go/helium"
	"github.com/lestrrat-go/helium/xpath3"
)

// Build one element index per document. The local name narrows the candidate
// set, but the path check always compares the expanded name, including the URI.
type schIndex struct {
	elements   []*helium.Element
	named      map[string][]*helium.Element
	order      map[*helium.Element]int
	attributes map[xpath3.QualifiedName]bool
}

func newSchIndex(doc *helium.Document) *schIndex {
	idx := &schIndex{attributes: make(map[xpath3.QualifiedName]bool)}
	idx.collect(doc)
	idx.order = make(map[*helium.Element]int, len(idx.elements))
	idx.named = make(map[string][]*helium.Element, min(len(idx.elements), 96))
	for i, e := range idx.elements {
		idx.order[e] = i
		name := e.LocalName()
		if prev := idx.named[name]; prev != nil {
			idx.named[name] = append(prev, e)
		} else {
			// A singleton can share the immutable document-order array.
			// Limit capacity so append for a repeated name allocates a new one.
			idx.named[name] = idx.elements[i : i+1 : i+1]
		}
	}
	return idx
}

func (idx *schIndex) collect(parent helium.Node) {
	for e := range helium.ChildElements(parent) {
		// Prime Helium's lazy qualified-name cache before parallel XPath reads.
		if e.Prefix() != "" {
			_ = e.Name()
		}
		for attr := range helium.Attributes(e) {
			idx.attributes[xpath3.QualifiedName{URI: attr.URI(), Name: attr.LocalName()}] = true
		}
		idx.elements = append(idx.elements, e)
		idx.collect(e)
	}
}

func (idx *schIndex) position(n helium.Node) int {
	return idx.order[n.(*helium.Element)]
}

type schMatch struct {
	paths []schMatchPath
	guard *xpath3.Expression
}

type schMatchPath struct {
	rooted bool
	steps  []schMatchStep
}

type schMatchStep struct {
	local, uri string
	predicates []schMatchPredicate
}

type schMatchPredicate struct {
	test func(*helium.Element) bool
	fast schPredicate
	expr *xpath3.Expression
}

// All predicates in these SchXslt modules are non-positional. Keep their
// order and short-circuit conjunctions before invoking the XPath engine.
func (s *schMatchStep) addPredicate(expr xpath3.Expr, ns map[string]string) error {
	if x, ok := expr.(xpath3.BinaryExpr); ok && x.Op == xpath3.TokenAnd {
		if err := s.addPredicate(x.Left, ns); err != nil {
			return err
		}
		return s.addPredicate(x.Right, ns)
	}
	p := schMatchPredicate{test: schNodeTest(expr, ns)}
	if p.test == nil {
		// A numeric predicate is a position, not an effective boolean value.
		// Defer other forms to the general XSLT interpreter.
		switch x := expr.(type) {
		case *xpath3.LocationPath, xpath3.VariableExpr, xpath3.QuantifiedExpr:
		case xpath3.BinaryExpr:
			if x.Op != xpath3.TokenEquals && x.Op != xpath3.TokenOr {
				return fmt.Errorf("unsupported rule predicate operator %v", x.Op)
			}
		case xpath3.FunctionCall:
			if x.Name != "not" && x.Name != "ends-with" {
				return fmt.Errorf("unsupported rule predicate function %s", x.Name)
			}
		default:
			return fmt.Errorf("unsupported rule predicate %T", expr)
		}
		// Share the compiled assertion predicates and retain the original
		// expression for values requiring full XPath evaluation.
		p.fast = compileSchPredicate(expr, ns)
		var err error
		p.expr, err = xpath3.NewCompiler().CompileExpr(expr)
		if err != nil {
			return err
		}
		if err := p.expr.Validate(ns); err != nil {
			return err
		}
		for fn := range p.expr.StreamInfo().UsedFunctions {
			if fn == "position" || fn == "last" {
				return fmt.Errorf("positional rule predicate %s", fn)
			}
		}
	}
	s.predicates = append(s.predicates, p)
	return nil
}

// Recognize the frequent wildcard and attribute tests. name() compares the
// input's lexical QName, whereas a node test compares expanded names.
func schNodeTest(expr xpath3.Expr, ns map[string]string) func(*helium.Element) bool {
	switch x := expr.(type) {
	case xpath3.FunctionCall:
		if x.Prefix != "" {
			return nil
		}
		switch {
		case x.Name == "not" && len(x.Args) == 1:
			if inner := schNodeTest(x.Args[0], ns); inner != nil {
				return func(e *helium.Element) bool { return !inner(e) }
			}
		case x.Name == "normalize-space" && len(x.Args) == 0:
			return func(e *helium.Element) bool { return len(bytes.Trim(e.Content(), " \n\t\r")) != 0 }
		case x.Name == "ends-with" && len(x.Args) == 2 && schNameCall(x.Args[0]):
			literal, _ := x.Args[1].(xpath3.LiteralExpr)
			if suffix, ok := literal.Value.(string); ok {
				return func(e *helium.Element) bool { return strings.HasSuffix(e.Name(), suffix) }
			}
		}
	case *xpath3.LocationPath:
		if x.Absolute || len(x.Steps) == 0 || len(x.Steps[0].Predicates) != 0 {
			return nil
		}
		step := x.Steps[0]
		if len(x.Steps) > 1 && step.Axis != xpath3.AxisAncestor {
			return nil
		}
		name, ok := step.NodeTest.(xpath3.NameTest)
		if !ok {
			return nil
		}
		if step.Axis == xpath3.AxisChild && name == (xpath3.NameTest{Local: "*"}) {
			return func(e *helium.Element) bool {
				for range helium.ChildElements(e) {
					return true
				}
				return false
			}
		}
		uri := name.URI
		if name.Prefix != "" {
			if uri, ok = ns[name.Prefix]; !ok {
				return nil
			}
		}
		if name.Local == "*" {
			return nil
		}
		switch step.Axis {
		case xpath3.AxisAncestor:
			// ancestor::Price/AllowanceCharge looks for a child of a
			// matching ancestor, even when that child is a sibling.
			var tail func(*helium.Element) bool
			if len(x.Steps) > 1 {
				tail = schNodeTest(&xpath3.LocationPath{Steps: x.Steps[1:]}, ns)
				if tail == nil {
					return nil
				}
			}
			return func(e *helium.Element) bool {
				for n := e.Parent(); n != nil; n = n.Parent() {
					a, ok := n.(*helium.Element)
					if ok && a.LocalName() == name.Local && a.URI() == uri && (tail == nil || tail(a)) {
						return true
					}
				}
				return false
			}
		case xpath3.AxisAttribute:
			return func(e *helium.Element) bool { return e.GetAttributeNodeNS(name.Local, uri) != nil }
		case xpath3.AxisSelf:
			return func(e *helium.Element) bool { return e.LocalName() == name.Local && e.URI() == uri }
		case xpath3.AxisChild:
			return func(e *helium.Element) bool {
				for c := range helium.ChildElements(e) {
					if c.LocalName() == name.Local && c.URI() == uri {
						return true
					}
				}
				return false
			}
		}
	case xpath3.BinaryExpr:
		if x.Op == xpath3.TokenEquals && schNameCall(x.Left) {
			literal, _ := x.Right.(xpath3.LiteralExpr)
			if name, ok := literal.Value.(string); ok {
				return func(e *helium.Element) bool { return e.Name() == name }
			}
		}
	}
	return nil
}

func schNameCall(expr xpath3.Expr) bool {
	f, ok := expr.(xpath3.FunctionCall)
	return ok && f.Prefix == "" && f.Name == "name" && len(f.Args) == 0
}

// SchXslt's invoice patterns consist of unions of child paths. A leading //
// and an unanchored path both match anywhere in the input document.
func compileSchMatch(pattern string, ns map[string]string) (*schMatch, error) {
	ast, err := xpath3.Parse(pattern)
	if err != nil {
		return nil, err
	}
	m := new(schMatch)
	// The grouped path filter in the invoice rules is a global boolean,
	// independent of the context node and its position in the union.
	if f, ok := ast.(xpath3.FilterExpr); ok && len(f.Predicates) == 1 {
		if _, ok := f.Predicates[0].(xpath3.VariableExpr); !ok {
			return nil, fmt.Errorf("unsupported group filter %q", pattern)
		}
		m.guard, err = xpath3.NewCompiler().CompileExpr(f.Predicates[0])
		if err != nil {
			return nil, err
		}
		ast = f.Expr
	}
	if err = m.add(ast, nil, ns); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *schMatch) add(expr xpath3.Expr, tail []xpath3.Step, ns map[string]string) error {
	switch x := expr.(type) {
	case xpath3.UnionExpr:
		if err := m.add(x.Left, tail, ns); err != nil {
			return err
		}
		return m.add(x.Right, tail, ns)
	case xpath3.PathExpr:
		return m.add(x.Filter, slices.Concat(x.Path.Steps, tail), ns)
	case *xpath3.LocationPath:
		steps := slices.Concat(x.Steps, tail)
		path := schMatchPath{rooted: x.Absolute}
		if len(steps) > 0 && steps[0].Axis == xpath3.AxisDescendantOrSelf &&
			steps[0].NodeTest == (xpath3.TypeTest{Kind: xpath3.NodeKindNode}) && len(steps[0].Predicates) == 0 {
			path.rooted = false
			steps = steps[1:]
		}
		if len(steps) == 0 {
			return fmt.Errorf("empty rule path")
		}
		for _, raw := range steps {
			name, ok := raw.NodeTest.(xpath3.NameTest)
			if !ok || raw.Axis != xpath3.AxisChild {
				return fmt.Errorf("unsupported rule step %v", raw)
			}
			step := schMatchStep{local: name.Local, uri: name.URI}
			if name.Prefix != "" {
				step.uri, ok = ns[name.Prefix]
				if !ok {
					return fmt.Errorf("unknown rule prefix %q", name.Prefix)
				}
			}
			for _, pred := range raw.Predicates {
				if err := step.addPredicate(pred, ns); err != nil {
					return err
				}
			}
			path.steps = append(path.steps, step)
		}
		m.paths = append(m.paths, path)
		return nil
	default:
		return fmt.Errorf("unsupported rule context %T", expr)
	}
}

// Match names and the document anchor backwards first. Then apply the
// non-positional predicates from the outside inward, in source order.
func (p *schMatchPath) matches(ctx context.Context, ev xpath3.Evaluator, idx *schIndex, e *helium.Element, i int) (bool, error) {
	if e == nil {
		return false, nil
	}
	step := &p.steps[i]
	if step.local != "*" && step.local != e.LocalName() {
		return false, nil
	}
	if (step.local != "*" || step.uri != "") && step.uri != e.URI() {
		return false, nil
	}
	if i > 0 {
		parent, _ := e.Parent().(*helium.Element)
		if ok, err := p.matches(ctx, ev, idx, parent, i-1); !ok || err != nil {
			return false, err
		}
	} else if p.rooted && e.Parent().Type() != helium.DocumentNode {
		return false, nil
	}
	for _, pred := range step.predicates {
		if pred.test != nil {
			if !pred.test(e) {
				return false, nil
			}
			continue
		}
		if pred.fast != nil {
			if match, ok := pred.fast(idx, e); ok {
				if !match {
					return false, nil
				}
				continue
			}
		}
		if ok, err := ev.EvaluateEBV(ctx, pred.expr, e); !ok || err != nil {
			return false, err
		}
	}
	return true, nil
}

func (m *schMatch) selectNodes(ctx context.Context, doc *helium.Document, ev xpath3.Evaluator, idx *schIndex) ([]helium.Node, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if m.guard != nil {
		if ok, err := ev.EvaluateEBV(ctx, m.guard, doc); !ok || err != nil {
			return nil, err
		}
	}
	var out []helium.Node
	for _, p := range m.paths {
		last := len(p.steps) - 1
		name := p.steps[last].local
		candidates := idx.named[name]
		if name == "*" {
			candidates = idx.elements
		}
		for _, e := range candidates {
			match, err := p.matches(ctx, ev, idx, e, last)
			if err != nil {
				return nil, err
			}
			if match {
				out = append(out, e)
			}
		}
	}
	if len(m.paths) > 1 && len(out) > 1 {
		slices.SortFunc(out, func(a, b helium.Node) int { return idx.position(a) - idx.position(b) })
		out = slices.Compact(out)
	}
	return out, nil
}
