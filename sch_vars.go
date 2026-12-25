package validator

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/lestrrat-go/helium"
	"github.com/lestrrat-go/helium/xpath3"
)

// schVars is the immutable environment of a recognized SchXslt stylesheet.
// Code lists and regular expressions can be shared. Currency, profile and
// other document-dependent bindings must be resolved separately per call.
type schVars struct {
	constants schValues
	globals   map[string]*xpath3.Expression
	functions map[xpath3.QualifiedName]xpath3.Function
}

type schValues map[string]xpath3.Sequence

func (m schValues) ResolveVariable(_ context.Context, name string) (xpath3.Sequence, bool, error) {
	value, ok := m[name]
	return value, ok, nil
}

// Fold only expressions formed from literals and earlier constants.
func (m schValues) constant(expr xpath3.Expr) bool {
	var items []xpath3.Expr
	switch e := expr.(type) {
	case xpath3.LiteralExpr:
		return true
	case xpath3.VariableExpr:
		_, ok := m[e.Name]
		return ok
	case xpath3.SequenceExpr:
		items = e.Items
	case xpath3.FunctionCall:
		if e.Prefix != "" || e.Name != "concat" {
			return false
		}
		items = e.Args
	default:
		return false
	}
	for _, item := range items {
		if !m.constant(item) {
			return false
		}
	}
	return true
}

func compileSchVars(root *helium.Element, ns map[string]string) (*schVars, error) {
	v := &schVars{
		constants: make(schValues),
		globals:   make(map[string]*xpath3.Expression),
		functions: make(map[xpath3.QualifiedName]xpath3.Function),
	}
	static := xpath3.NewEvaluator(xpath3.EvalBorrowing).Namespaces(ns).StrictPrefixes().VariableResolver(v.constants)
	for e := range helium.ChildElements(root) {
		if e.URI() != xsltNS {
			continue
		}
		name := schAttr(e, "name")
		switch e.LocalName() {
		case "param", "variable":
			selection, ok := e.GetAttribute("select")
			if !ok && name == "schxslt.validate.initial-document-uri" {
				continue
			}
			expr, err := compileXPath(selection, ns)
			if err != nil {
				return nil, err
			}
			if !v.constants.constant(expr.AST()) {
				v.globals[name] = expr
				continue
			}
			value, err := static.Evaluate(context.Background(), expr, nil)
			if err != nil {
				return nil, err
			}
			v.constants[name] = value.Sequence()
		case "function":
			// These are the only user functions called by the recognized
			// assertion tests. Other functions are unused library definitions.
			switch name {
			case "u:slack", "u:decimalOrZero", "xr:checkIBAN":
				fn, err := compileSchFunction(e, static, ns)
				if err != nil {
					return nil, err
				}
				prefix, local, _ := strings.Cut(name, ":")
				v.functions[xpath3.QualifiedName{URI: ns[prefix], Name: local}] = fn
			}
		}
	}
	return v, nil
}

// Global variables are evaluated lazily in the context of the document, never
// the matching element. A missing or malformed value in an unused parameter
// must not fail the validation.
type schGlobals struct {
	indexed   schValues
	constants schValues
	lazy      map[string]func() (xpath3.Sequence, error)
}

func (g *schGlobals) ResolveVariable(_ context.Context, name string) (xpath3.Sequence, bool, error) {
	if value, ok := g.indexed[name]; ok {
		return value, true, nil
	}
	if value, ok := g.constants[name]; ok {
		return value, true, nil
	}
	get, ok := g.lazy[name]
	if !ok {
		return nil, false, nil
	}
	value, err := get()
	return value, true, err
}

func (v *schVars) bind(ctx context.Context, doc *helium.Document, base xpath3.Evaluator, indexed schValues) xpath3.Evaluator {
	if len(indexed)+len(v.constants)+len(v.globals)+len(v.functions) == 0 {
		return base
	}
	g := &schGlobals{indexed, v.constants, make(map[string]func() (xpath3.Sequence, error), len(v.globals))}
	eval := base.VariableResolver(g).Functions(nil, v.functions)
	for name, expr := range v.globals {
		g.lazy[name] = sync.OnceValues(func() (xpath3.Sequence, error) {
			r, err := eval.Evaluate(ctx, expr, doc)
			if err != nil {
				return nil, err
			}
			return r.Sequence(), nil
		})
	}
	return eval
}

type schLocals []schLocal

type schLocal struct {
	name    string
	expr    *xpath3.Expression
	depends bool
}

func compileSchLocals(template *helium.Element) (schLocals, error) {
	var locals schLocals
	for e := range helium.ChildElements(template) {
		if e.URI() != xsltNS || e.LocalName() != "variable" {
			continue
		}
		selection := schAttr(e, "select")
		expr, err := xpath3.NewCompiler().Compile(selection)
		if err != nil {
			return nil, err
		}
		locals = append(locals, schLocal{schAttr(e, "name"), expr, len(locals) > 0 && strings.Contains(selection, "$")})
	}
	return locals, nil
}

func (l schLocals) bind(ctx context.Context, node helium.Node, base xpath3.Evaluator) (xpath3.Evaluator, error) {
	if len(l) == 0 {
		return base, nil
	}
	values := make(schValues, len(l))
	for _, decl := range l {
		eval := base
		if decl.depends {
			eval = base.Variables(values)
		}
		result, err := eval.Evaluate(ctx, decl.expr, node)
		if err != nil {
			return base, err
		}
		values[decl.name] = result.Sequence()
	}
	return base.Variables(values), nil
}

// The supported XSLT functions consist of typed parameters, optional
// variable bindings and a single sequence expression. Compile their actual
// XPath bodies so decimal arithmetic and regex semantics stay in the engine.
type schFunction struct {
	eval   xpath3.Evaluator
	params []string
	types  []xpath3.SequenceType
	result xpath3.SequenceType
	expr   *xpath3.Expression
}

func compileSchFunction(fn *helium.Element, eval xpath3.Evaluator, ns map[string]string) (*schFunction, error) {
	result, err := xpath3.ParseSequenceType(schAttr(fn, "as"))
	if err != nil {
		return nil, err
	}
	f := &schFunction{eval: eval, result: result}
	var body strings.Builder
	for e := range helium.ChildElements(fn) {
		name := schAttr(e, "name")
		switch e.LocalName() {
		case "param":
			as, ok := e.GetAttribute("as")
			if !ok {
				as = "item()*"
			}
			t, err := xpath3.ParseSequenceType(as)
			if err != nil {
				return nil, err
			}
			f.params = append(f.params, name)
			f.types = append(f.types, t)
		case "variable":
			fmt.Fprintf(&body, "let $%s := (%s) return ", name, schAttr(e, "select"))
		case "sequence":
			body.WriteString(schAttr(e, "select"))
		default:
			return nil, fmt.Errorf("unsupported XSLT function instruction %q", e.Name())
		}
	}
	f.expr, err = compileXPath(body.String(), ns)
	return f, err
}

func (f *schFunction) MinArity() int                         { return len(f.params) }
func (f *schFunction) MaxArity() int                         { return len(f.params) }
func (f *schFunction) FuncParamTypes() []xpath3.SequenceType { return f.types }
func (f *schFunction) FuncReturnType() *xpath3.SequenceType  { return &f.result }

func (f *schFunction) Call(ctx context.Context, args []xpath3.Sequence) (xpath3.Sequence, error) {
	if len(args) != len(f.params) {
		return nil, fmt.Errorf("expected %d XSLT function arguments, got %d", len(f.params), len(args))
	}
	values := make(schValues, len(args))
	for i, arg := range args {
		values[f.params[i]] = arg
	}
	r, err := f.eval.Variables(values).Evaluate(ctx, f.expr, nil)
	if err != nil {
		return nil, err
	}
	result, ok := xpath3.CoerceToSequenceTypeContext(ctx, r.Sequence(), f.result)
	if !ok {
		return nil, fmt.Errorf("XSLT function result does not match its declared type")
	}
	return result, nil
}
