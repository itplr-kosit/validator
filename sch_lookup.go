package validator

import (
	"strconv"

	"github.com/lestrrat-go/helium/xpath3"
)

// Several tax-category assertions retrieve the same //prefix:name paths
// dozens of times. Replace their descendant search with the document-order
// sequence from the rule matcher. Keep every XPath predicate on its original
// child axis, including its position and size, by indexing the parents when
// the first step has predicates.
type schLookup map[xpath3.QualifiedName]string

func schDescendants(path *xpath3.LocationPath) bool {
	return path.Absolute && len(path.Steps) > 0 && path.Steps[0].Axis == xpath3.AxisDescendantOrSelf &&
		path.Steps[0].NodeTest == (xpath3.TypeTest{Kind: xpath3.NodeKindNode}) && len(path.Steps[0].Predicates) == 0
}

func (l schLookup) rewrite(expr xpath3.Expr, ns map[string]string) xpath3.Expr {
	switch x := expr.(type) {
	case xpath3.BinaryExpr:
		x.Left = l.rewrite(x.Left, ns)
		x.Right = l.rewrite(x.Right, ns)
		return x
	case xpath3.FunctionCall:
		for i, arg := range x.Args {
			x.Args[i] = l.rewrite(arg, ns)
		}
		return x
	case xpath3.QuantifiedExpr:
		x.Satisfies = l.rewrite(x.Satisfies, ns)
		return x
	case xpath3.PathStepExpr:
		// In the UBL line-total check, //(InvoiceLine|CreditNoteLine)
		// is the union of two absolute child searches.
		root, ok := x.Left.(*xpath3.LocationPath)
		union, both := x.Right.(xpath3.UnionExpr)
		if ok && both && schDescendants(root) && len(root.Steps) == 1 {
			left, lok := union.Left.(*xpath3.LocationPath)
			right, rok := union.Right.(*xpath3.LocationPath)
			if lok && rok && !left.Absolute && !right.Absolute && len(left.Steps) == 1 && len(right.Steps) == 1 &&
				left.Steps[0].Axis == xpath3.AxisChild && right.Steps[0].Axis == xpath3.AxisChild {
				index := func(step xpath3.Step) xpath3.Expr {
					return l.rewrite(&xpath3.LocationPath{Absolute: true, Steps: []xpath3.Step{root.Steps[0], step}}, ns)
				}
				return xpath3.UnionExpr{Left: index(left.Steps[0]), Right: index(right.Steps[0])}
			}
		}
		x.Left = l.rewrite(x.Left, ns)
		return x
	case *xpath3.LocationPath:
		if !schDescendants(x) || len(x.Steps) < 2 || x.Steps[1].Axis != xpath3.AxisChild {
			return x
		}
		test, ok := x.Steps[1].NodeTest.(xpath3.NameTest)
		if !ok || test.Local == "*" || ns[test.Prefix] == "" {
			return x
		}
		q := xpath3.QualifiedName{URI: ns[test.Prefix], Name: test.Local}
		name := l[q]
		if name == "" {
			name = "__sch_index_" + strconv.Itoa(len(l))
			l[q] = name
		}
		var sel xpath3.Expr = xpath3.VariableExpr{Name: name}
		tail := x.Steps[2:]
		if len(x.Steps[1].Predicates) > 0 {
			sel = xpath3.PathExpr{Filter: sel, Path: &xpath3.LocationPath{Steps: []xpath3.Step{{Axis: xpath3.AxisParent, NodeTest: xpath3.TypeTest{Kind: xpath3.NodeKindNode}}}}}
			tail = x.Steps[1:]
		}
		if len(tail) == 0 {
			return sel
		}
		return xpath3.PathExpr{Filter: sel, Path: &xpath3.LocationPath{Steps: tail}}
	}
	return expr
}

func (l schLookup) values(idx *schIndex) schValues {
	if len(l) == 0 {
		return nil
	}
	values := make(schValues, len(l))
	for q, name := range l {
		var nodes xpath3.ItemSlice
		for _, e := range idx.named[q.Name] {
			if e.URI() == q.URI {
				nodes = append(nodes, xpath3.NodeItem{Node: e})
			}
		}
		values[name] = nodes
	}
	return values
}
