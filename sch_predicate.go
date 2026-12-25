package validator

import (
	"math/big"
	"strings"
	"unicode/utf8"

	"github.com/lestrrat-go/helium"
	"github.com/lestrrat-go/helium/xpath3"
)

// schPredicate is a boolean XPath fragment used by the recognized invoice
// modules. The second return value is false if evaluation needs full XPath
// semantics (e.g. a function expecting a singleton received multiple nodes).
// Unsupported expressions are left to the original evaluator at compile time.
type schPredicate func(*schIndex, *helium.Element) (value, ok bool)

func compileSchPredicate(expr xpath3.Expr, ns map[string]string) schPredicate {
	switch x := expr.(type) {
	case *xpath3.LocationPath:
		if schDescendants(x) && len(x.Steps) == 2 && x.Steps[1].Axis == xpath3.AxisAttribute && len(x.Steps[1].Predicates) == 0 {
			name, ok := x.Steps[1].NodeTest.(xpath3.NameTest)
			if !ok || name.Local == "*" || name.Prefix != "" {
				return nil
			}
			key := xpath3.QualifiedName{URI: name.URI, Name: name.Local}
			return func(idx *schIndex, _ *helium.Element) (bool, bool) {
				if idx == nil {
					return false, false
				}
				return idx.attributes[key], true
			}
		}
		if attr := schAttribute(x, ns); attr != nil {
			return func(_ *schIndex, n *helium.Element) (bool, bool) { _, ok := attr(n); return ok, true }
		}
		if path := schSelect(x, ns); path != nil {
			return path.exists
		}
	case xpath3.FunctionCall:
		if x.Prefix == "" && x.Name == "contains" && len(x.Args) == 2 {
			return schContains(x, ns)
		}
		if x.Prefix != "" || len(x.Args) != 1 {
			return nil
		}
		switch x.Name {
		case "not":
			if inner := compileSchPredicate(x.Args[0], ns); inner != nil {
				return func(idx *schIndex, n *helium.Element) (bool, bool) { v, ok := inner(idx, n); return !v, ok }
			}
		case "exists", "empty":
			if path := schSelect(x.Args[0], ns); path != nil {
				return func(idx *schIndex, n *helium.Element) (bool, bool) {
					v, ok := path.exists(idx, n)
					return v == (x.Name == "exists"), ok
				}
			}
		}
	case xpath3.BinaryExpr:
		switch x.Op {
		case xpath3.TokenAnd, xpath3.TokenOr:
			left, right := compileSchPredicate(x.Left, ns), compileSchPredicate(x.Right, ns)
			if left == nil || right == nil {
				return nil
			}
			return func(idx *schIndex, n *helium.Element) (bool, bool) {
				v, ok := left(idx, n)
				if !ok || v == (x.Op == xpath3.TokenOr) {
					return v, ok
				}
				return right(idx, n)
			}
		case xpath3.TokenEquals, xpath3.TokenNotEquals:
			if p := schComparison(x, ns); p != nil {
				return p
			}
			fallthrough
		case xpath3.TokenGreater, xpath3.TokenGreaterEq, xpath3.TokenLess, xpath3.TokenLessEq:
			lit, _ := x.Right.(xpath3.LiteralExpr)
			rhs, ok := lit.Value.(*big.Int)
			if !ok || !rhs.IsInt64() {
				return nil
			}
			if count := compileSchCount(x.Left, ns); count != nil {
				target := rhs.Int64()
				return func(idx *schIndex, n *helium.Element) (bool, bool) {
					v, ok := count(idx, n)
					switch x.Op {
					case xpath3.TokenGreater:
						return v > target, ok
					case xpath3.TokenGreaterEq:
						return v >= target, ok
					case xpath3.TokenLess:
						return v < target, ok
					case xpath3.TokenLessEq:
						return v <= target, ok
					case xpath3.TokenEquals:
						return v == target, ok
					default:
						return v != target, ok
					}
				}
			}
		}
	case xpath3.PathStepExpr:
		// In a predicate, E1/(boolean expression) must yield zero or
		// one boolean for its effective boolean value to be defined.
		if _, ok := x.Right.(xpath3.BinaryExpr); !ok || x.DescOrSelf {
			return nil
		}
		path, test := schSelect(x.Left, ns), compileSchPredicate(x.Right, ns)
		if path != nil && test != nil {
			return func(idx *schIndex, n *helium.Element) (bool, bool) {
				first, ok := path.single(idx, n)
				if !ok || first == nil {
					return false, ok
				}
				return test(idx, first)
			}
		}
	}
	return nil
}

type schCount func(*schIndex, *helium.Element) (int64, bool)

func compileSchCount(expr xpath3.Expr, ns map[string]string) schCount {
	switch x := expr.(type) {
	case xpath3.FunctionCall:
		if x.Prefix == "" && x.Name == "string-length" && len(x.Args) == 1 {
			if value := compileSchScalar(x.Args[0], ns); value != nil {
				return func(idx *schIndex, n *helium.Element) (int64, bool) {
					v, ok := value(idx, n)
					return int64(utf8.RuneCountInString(v)), ok
				}
			}
		}
		if x.Prefix != "" || x.Name != "count" || len(x.Args) != 1 {
			return nil
		}
		if path := schSelect(x.Args[0], ns); path != nil {
			return func(idx *schIndex, n *helium.Element) (int64, bool) {
				var count int64
				ok := path.walk(idx, n, func(*helium.Element) bool { count++; return true })
				return count, ok
			}
		}
	case xpath3.BinaryExpr:
		if x.Op != xpath3.TokenPlus {
			return nil
		}
		a, b := compileSchCount(x.Left, ns), compileSchCount(x.Right, ns)
		if a != nil && b != nil {
			return func(idx *schIndex, n *helium.Element) (int64, bool) {
				first, ok := a(idx, n)
				if !ok {
					return 0, false
				}
				second, ok := b(idx, n)
				return first + second, ok
			}
		}
	}
	return nil
}

type schQuery struct {
	absolute, descendants bool
	steps                 []schChild
}

type schChild struct {
	local, uri string
	filters    []schPredicate
}

func schSelect(expr xpath3.Expr, ns map[string]string) *schQuery {
	path, ok := expr.(*xpath3.LocationPath)
	if !ok {
		return nil
	}
	q := &schQuery{absolute: path.Absolute, descendants: schDescendants(path)}
	steps := path.Steps
	if q.descendants {
		steps = steps[1:]
	}
	if len(steps) == 0 {
		return nil
	}
	for _, s := range steps {
		name, ok := s.NodeTest.(xpath3.NameTest)
		if !ok || s.Axis != xpath3.AxisChild || name.Prefix == "" || ns[name.Prefix] == "" || name.Local == "*" {
			return nil
		}
		child := schChild{local: name.Local, uri: ns[name.Prefix]}
		for _, filter := range s.Predicates {
			pred := compileSchPredicate(filter, ns)
			if pred == nil {
				return nil
			}
			child.filters = append(child.filters, pred)
		}
		q.steps = append(q.steps, child)
	}
	return q
}

// The only axes here are a possible initial // followed by named child
// steps. Each result therefore has a unique route through the query.
// A visitor returns false to stop at the first match or ambiguous value.
func (q *schQuery) walk(idx *schIndex, n *helium.Element, visit func(*helium.Element) bool) bool {
	if !q.absolute {
		return walkChildren(idx, n, q.steps, visit)
	}
	if idx == nil {
		return false
	}
	if q.descendants {
		for _, e := range idx.named[q.steps[0].local] {
			if !visitSchNode(idx, e, q.steps, visit) {
				return false
			}
		}
		return true
	}
	return len(idx.elements) == 0 || visitSchNode(idx, idx.elements[0], q.steps, visit)
}

func walkChildren(idx *schIndex, n *helium.Element, steps []schChild, visit func(*helium.Element) bool) bool {
	for child := range helium.ChildElements(n) {
		if !visitSchNode(idx, child, steps, visit) {
			return false
		}
	}
	return true
}

func visitSchNode(idx *schIndex, e *helium.Element, steps []schChild, visit func(*helium.Element) bool) bool {
	test := &steps[0]
	if e.LocalName() != test.local || e.URI() != test.uri {
		return true
	}
	for _, filter := range test.filters {
		v, ok := filter(idx, e)
		if !ok || !v {
			return ok
		}
	}
	if len(steps) == 1 {
		return visit(e)
	}
	return walkChildren(idx, e, steps[1:], visit)
}

// single distinguishes an empty sequence (nil, true) from a cardinality
// error or an unsupported filter (ok == false).
func (q *schQuery) single(idx *schIndex, n *helium.Element) (*helium.Element, bool) {
	var first *helium.Element
	ok := q.walk(idx, n, func(e *helium.Element) bool {
		if first != nil {
			return false
		}
		first = e
		return true
	})
	return first, ok
}

func (q *schQuery) exists(idx *schIndex, n *helium.Element) (bool, bool) {
	found := false
	ok := q.walk(idx, n, func(*helium.Element) bool { found = true; return false })
	return found, ok || found
}

func schAttribute(expr xpath3.Expr, ns map[string]string) func(*helium.Element) (string, bool) {
	p, ok := expr.(*xpath3.LocationPath)
	if !ok || p.Absolute || len(p.Steps) != 1 || p.Steps[0].Axis != xpath3.AxisAttribute || len(p.Steps[0].Predicates) != 0 {
		return nil
	}
	name, ok := p.Steps[0].NodeTest.(xpath3.NameTest)
	if !ok || name.Local == "*" {
		return nil
	}
	uri := name.URI
	if name.Prefix != "" {
		if uri, ok = ns[name.Prefix]; !ok {
			return nil
		}
	}
	return func(n *helium.Element) (string, bool) { return n.GetAttributeNS(name.Local, uri) }
}

// Scalar arguments of normalize-space and upper-case. An absent argument
// node yields an empty string. Multiple argument nodes require the VM.
type schScalar func(*schIndex, *helium.Element) (string, bool)

func compileSchScalar(expr xpath3.Expr, ns map[string]string) schScalar {
	switch x := expr.(type) {
	case xpath3.ContextItemExpr:
		return func(_ *schIndex, n *helium.Element) (string, bool) { return string(n.Content()), true }
	case *xpath3.LocationPath:
		if attr := schAttribute(x, ns); attr != nil {
			return func(_ *schIndex, n *helium.Element) (string, bool) { v, _ := attr(n); return v, true }
		}
		if path := schSelect(x, ns); path != nil {
			return func(idx *schIndex, n *helium.Element) (string, bool) {
				first, ok := path.single(idx, n)
				if !ok || first == nil {
					return "", ok
				}
				return string(first.Content()), true
			}
		}
	case xpath3.FunctionCall:
		if x.Prefix == "" && x.Name == "substring-after" && len(x.Args) == 2 {
			sep, ok := schLiteral(x.Args[1])
			value := compileSchScalar(x.Args[0], ns)
			if !ok || value == nil {
				return nil
			}
			return func(idx *schIndex, n *helium.Element) (string, bool) {
				v, ok := value(idx, n)
				_, tail, _ := strings.Cut(v, sep)
				return tail, ok
			}
		}
		if x.Prefix != "" || len(x.Args) != 1 || (x.Name != "normalize-space" && x.Name != "upper-case") {
			return nil
		}
		value := compileSchScalar(x.Args[0], ns)
		if value == nil {
			return nil
		}
		return func(idx *schIndex, n *helium.Element) (string, bool) {
			v, ok := value(idx, n)
			if !ok {
				return "", false
			}
			if x.Name == "upper-case" {
				// Full Unicode casing can change string length.
				for i := 0; i < len(v); i++ {
					if v[i] >= 128 {
						return "", false
					}
				}
				return strings.ToUpper(v), true
			}
			if strings.ContainsAny(v, " \t\r\n") {
				v = normalizeReportSpace(v)
			}
			return v, true
		}
	}
	return nil
}

func schComparison(expr xpath3.BinaryExpr, ns map[string]string) schPredicate {
	// General comparisons atomize untyped invoice elements and convert
	// them to the type of the other operand.
	if b, ok := expr.Right.(xpath3.FunctionCall); ok && b.Prefix == "" && len(b.Args) == 0 && (b.Name == "true" || b.Name == "false") {
		path := schSelect(expr.Left, ns)
		if path == nil {
			return nil
		}
		want := (b.Name == "true") == (expr.Op == xpath3.TokenEquals)
		return func(idx *schIndex, n *helium.Element) (bool, bool) {
			found := false
			ok := path.walk(idx, n, func(e *helium.Element) bool {
				switch strings.Trim(string(e.Content()), " \t\n\r") {
				case "true", "1":
					found = want
				case "false", "0":
					found = !want
				default:
					return false
				}
				return !found
			})
			return found, ok || found
		}
	}
	items := []xpath3.Expr{expr.Right}
	if seq, ok := expr.Right.(xpath3.SequenceExpr); ok {
		items = seq.Items
	}
	var terms []string
	for _, item := range items {
		s, ok := schLiteral(item)
		if !ok {
			return nil
		}
		terms = append(terms, s)
	}
	matches := func(v string) bool {
		for _, s := range terms {
			if (v == s) == (expr.Op == xpath3.TokenEquals) {
				return true
			}
		}
		return false
	}
	if attr := schAttribute(expr.Left, ns); attr != nil {
		return func(_ *schIndex, n *helium.Element) (bool, bool) {
			v, present := attr(n)
			return present && matches(v), true
		}
	}
	var path *schQuery
	var value schScalar
	switch left := expr.Left.(type) {
	case xpath3.PathStepExpr:
		if _, ok := left.Right.(xpath3.FunctionCall); !ok || left.DescOrSelf {
			return nil
		}
		path = schSelect(left.Left, ns)
		if path == nil {
			return nil
		}
		value = compileSchScalar(left.Right, ns)
	case *xpath3.LocationPath:
		path = schSelect(left, ns)
		if path == nil {
			return nil
		}
		value = compileSchScalar(xpath3.ContextItemExpr{}, ns)
	default:
		value = compileSchScalar(left, ns)
	}
	if value == nil {
		return nil
	}
	if path == nil {
		return func(idx *schIndex, n *helium.Element) (bool, bool) {
			v, ok := value(idx, n)
			return matches(v), ok
		}
	}
	return func(idx *schIndex, n *helium.Element) (bool, bool) {
		found := false
		ok := path.walk(idx, n, func(e *helium.Element) bool {
			v, ok := value(idx, e)
			found = ok && matches(v)
			return ok && !found
		})
		return found, ok || found
	}
}

func schLiteral(e xpath3.Expr) (string, bool) {
	lit, _ := e.(xpath3.LiteralExpr)
	s, ok := lit.Value.(string)
	return s, ok
}

// The generated code-list checks look up space-delimited tokens in one
// literal using contains($list, concat(' ', $code, ' ')). Use a set for
// single codes and keep substring semantics for empty or multi-word values.
func schContains(x xpath3.FunctionCall, ns map[string]string) schPredicate {
	if needle, ok := schLiteral(x.Args[1]); ok {
		if value := compileSchScalar(x.Args[0], ns); value != nil {
			return func(idx *schIndex, n *helium.Element) (bool, bool) {
				s, ok := value(idx, n)
				return strings.Contains(s, needle), ok
			}
		}
	}
	list, ok := schLiteral(x.Args[0])
	if !ok || !strings.HasPrefix(list, " ") || !strings.HasSuffix(list, " ") {
		return nil
	}
	concat, ok := x.Args[1].(xpath3.FunctionCall)
	if !ok || concat.Prefix != "" || concat.Name != "concat" || len(concat.Args) != 3 {
		return nil
	}
	left, _ := schLiteral(concat.Args[0])
	right, _ := schLiteral(concat.Args[2])
	value := compileSchScalar(concat.Args[1], ns)
	if left != " " || right != " " || value == nil {
		return nil
	}
	set := make(map[string]bool)
	for term := range strings.SplitSeq(list, " ") {
		set[term] = true
	}
	return func(idx *schIndex, n *helium.Element) (bool, bool) {
		s, ok := value(idx, n)
		if s == "" || strings.Contains(s, " ") {
			return strings.Contains(list, " "+s+" "), ok
		}
		return set[s], ok
	}
}
