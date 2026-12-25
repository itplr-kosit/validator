package validator

import (
	"cmp"
	"context"
	"crypto/sha256"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/lestrrat-go/helium"
	"github.com/lestrrat-go/helium/xpath3"
)

// These standalone SchXslt modules have the same dispatch and SVRL layout.
// Compile the template structure once and run the XPath tests directly on
// each input. A module with any other instructions, overrides or version
// must stay on the general XSLT path. No invoice or decision is cached.
func supportedSchXslt(source []byte) bool {
	switch fmt.Sprintf("%x", sha256.Sum256(source)) {
	case "759f2d2e830c7fd1d5a6e8b4f61e5dbafc7a7805862c4ae1c749eeac6adde698", // EN16931 UBL
		"0911e927f13f9ae2cdc7f973643f27bf0ad3c5da02483c04a5b8a47eb4822199", // EN16931 CII
		"e32d831668facbbd5136cc0119bf1dd6f92ac20738aa3b3f021586f5a305c738", // XRechnung UBL
		"ec54f662803a87f527ec606d1320bc404f1657a848af6a76f37f32905e4aac40": // XRechnung CII
		return true
	}
	return false
}

const schXsltNS = "https://doi.org/10.5281/zenodo.1495494"

type schProgram struct {
	evaluator xpath3.Evaluator
	vars      *schVars
	lookup    schLookup
	header    string
	patterns  []schPattern
}

type schPattern struct {
	pattern Pattern
	rules   []schRule
}

type schRule struct {
	priority   int
	match      *schMatch
	locals     schLocals
	fired      FiredRule
	firedXML   string
	assertions []schAssertion
}

type schAssertion struct {
	predicate schPredicate
	condition *xpath3.Expression
	path      []schStep
	message   Message
	text      []schText
}

type schText struct {
	literal string
	expr    *xpath3.Expression
}

// schStep is one child-axis step with either a name or two alternative names.
type schStep struct{ uri, local, otherURI, otherLocal string }

func compileSchPath(path string, ns map[string]string) []schStep {
	var steps []schStep
	for step := range strings.SplitSeq(path, "/") {
		first, second, _ := strings.Cut(strings.Trim(step, "()"), "|")
		p, local, _ := strings.Cut(first, ":")
		q, other, _ := strings.Cut(second, ":")
		if ns[p] == "" || (other != "" && ns[q] == "") {
			return nil
		}
		steps = append(steps, schStep{ns[p], local, ns[q], other})
	}
	return steps
}

func schPathExists(node helium.Node, path []schStep) bool {
	step := path[0]
	for child := range helium.ChildElements(node) {
		name := child.LocalName()
		if (name == step.local && child.URI() == step.uri) || (name == step.otherLocal && child.URI() == step.otherURI) {
			if len(path) == 1 || schPathExists(child, path[1:]) {
				return true
			}
		}
	}
	return false
}

func schAttr(e *helium.Element, name string) string {
	s, _ := e.GetAttribute(name)
	return s
}

func compileSchProgram(root *helium.Element) (*schProgram, error) {
	ns := map[string]string{}
	for _, n := range root.Namespaces() {
		ns[n.Prefix()] = n.URI()
	}
	vars, err := compileSchVars(root, ns)
	if err != nil {
		return nil, err
	}
	program := &schProgram{evaluator: xpath3.NewEvaluator(xpath3.EvalBorrowing).Namespaces(ns).StrictPrefixes(), vars: vars, lookup: schLookup{}}
	patternIDs := map[string]int{}
	for node := range helium.Descendants(root) {
		e, ok := node.(*helium.Element)
		if !ok {
			continue
		}
		switch {
		case e.URI() == svrlNS && e.LocalName() == "schematron-output":
			var b xmlBuffer
			b.WriteString("<ns2:schematron-output")
			b.attr("title", schAttr(e, "title"))
			b.WriteByte('>')
			for prefix := range helium.ChildElements(e) {
				if prefix.URI() == svrlNS && prefix.LocalName() == "ns-prefix-in-attribute-values" {
					b.svrl(prefix)
				}
			}
			program.header = b.String()
		case e.URI() == schXsltNS && e.LocalName() == "pattern":
			for desc := range helium.Descendants(e) {
				if pat, ok := desc.(*helium.Element); ok && pat.URI() == svrlNS && pat.LocalName() == "active-pattern" {
					patternIDs[schAttr(e, "id")] = len(program.patterns)
					program.patterns = append(program.patterns, schPattern{pattern: Pattern{ID: schAttr(pat, "id"), Name: schAttr(pat, "name")}})
				}
			}
		}
	}
	for t := range helium.ChildElements(root) {
		if t.URI() != xsltNS || t.LocalName() != "template" || !t.HasAttribute("priority") || schAttr(t, "mode") == "#all" {
			continue
		}
		assignment, rule, err := compileSchRule(t, ns, program.lookup)
		if err != nil {
			return nil, err
		}
		id, ok := patternIDs[assignment]
		if !ok {
			return nil, fmt.Errorf("unknown Schematron pattern %q", assignment)
		}
		p := &program.patterns[id]
		p.rules = append(p.rules, rule)
	}
	for i := range program.patterns {
		slices.SortFunc(program.patterns[i].rules, func(a, b schRule) int { return cmp.Compare(b.priority, a.priority) })
	}
	return program, nil
}

func compileSchRule(t *helium.Element, ns map[string]string, lookup schLookup) (string, schRule, error) {
	var r schRule
	var err error
	r.priority, err = strconv.Atoi(schAttr(t, "priority"))
	if err != nil {
		return "", r, err
	}
	r.match, err = compileSchMatch(schAttr(t, "match"), ns)
	if err != nil {
		return "", r, fmt.Errorf("pattern %q: %w", schAttr(t, "match"), err)
	}
	r.locals, err = compileSchLocals(t)
	if err != nil {
		return "", r, err
	}
	// The first branch suppresses a rule when another template matched
	// the same node in the same pattern. Only the otherwise branch fires.
	for node := range helium.Descendants(t) {
		body, ok := node.(*helium.Element)
		if !ok || body.URI() != schXsltNS || body.LocalName() != "rule" || body.Parent().(*helium.Element).LocalName() != "otherwise" {
			continue
		}
		for child := range helium.ChildElements(body) {
			switch child.LocalName() {
			case "fired-rule":
				r.fired.Flag = schAttr(child, "flag")
				for attr := range helium.ChildElements(child) {
					if attr.LocalName() == "attribute" && schAttr(attr, "name") == "context" {
						r.fired.Context = string(attr.Content())
					}
				}
				var b xmlBuffer
				b.WriteString("<ns2:fired-rule")
				b.attr("context", r.fired.Context)
				if r.fired.Flag != "" {
					b.attr("flag", r.fired.Flag)
				}
				b.WriteString("/>")
				r.firedXML = b.String()
			case "if":
				a, err := compileSchAssertion(child, ns, lookup)
				if err != nil {
					return "", r, err
				}
				r.assertions = append(r.assertions, a)
			}
		}
		return schAttr(body, "pattern"), r, nil
	}
	return "", r, fmt.Errorf("missing rule for %s", schAttr(t, "match"))
}

func compileSchAssertion(test *helium.Element, ns map[string]string, lookup schLookup) (schAssertion, error) {
	var a schAssertion
	cond := schAttr(test, "test")
	// The most common generated condition is not(not(a/b)). Its effective
	// boolean value is the existence of a matching descendant path.
	if match := pathTest.FindStringSubmatch(cond); match != nil {
		a.path = compileSchPath(match[1], ns)
	}
	if a.path == nil {
		ast, err := xpath3.Parse(cond)
		if err != nil {
			return a, err
		}
		a.predicate = compileSchPredicate(ast, ns)
		if a.predicate == nil {
			ast = lookup.rewrite(ast, ns)
		}
		a.condition, err = xpath3.NewCompiler().CompileExpr(ast)
		if err != nil {
			return a, err
		}
	}
	for fail := range helium.ChildElements(test) {
		a.message = Message{Failed: true, ID: schAttr(fail, "id"), Flag: schAttr(fail, "flag")}
		for child := range helium.ChildElements(fail) {
			switch child.LocalName() {
			case "attribute":
				a.message.Test = string(child.Content())
			case "text":
				for part := range helium.Children(child) {
					switch p := part.(type) {
					case *helium.Text:
						if v := string(p.Content()); strings.TrimSpace(v) != "" {
							a.text = append(a.text, schText{literal: v})
						}
					case *helium.Element:
						expr, err := xpath3.NewCompiler().Compile(schAttr(p, "select"))
						if err != nil {
							return a, err
						}
						a.text = append(a.text, schText{expr: expr})
					}
				}
			}
		}
	}
	return a, nil
}

// Each event is a fired rule. For large rule sets, split long lists of
// assertions into independent spans. Retain the original order of the spans
// so scheduling cannot change the order of findings or the first error.
type schEvent struct {
	node helium.Node
	rule *schRule
	pos  int
}

type schSpan struct {
	node     helium.Node
	rule     *schRule
	tests    []schAssertion
	first    bool
	messages []Message
	err      error
}

func (span *schSpan) check(ctx context.Context, eval xpath3.Evaluator, state *xpath3.EvalState, idx *schIndex) error {
	if len(span.rule.locals) > 0 {
		scope, err := span.rule.locals.bind(ctx, span.node, eval)
		if err != nil {
			return err
		}
		state = scope.NewEvalState(span.node)
	}
	for i := range span.tests {
		a := &span.tests[i]
		failed, err := a.fails(ctx, state, span.node, idx)
		if err != nil {
			return fmt.Errorf("%s: %w", a.message.ID, err)
		}
		if !failed {
			continue
		}
		msg, err := a.finding(ctx, state, span.node)
		if err != nil {
			return err
		}
		span.messages = append(span.messages, msg)
	}
	return nil
}

// The generated stylesheets group fired rules by pattern, then by document
// order. Higher-priority contexts suppress lower ones only within a pattern.
func (p *schProgram) run(ctx context.Context, doc *helium.Document, levels map[string]string, idx *schIndex) (schOutput, error) {
	base := p.evaluator.DocOrderCache(xpath3.NewDocOrderCache()).CurrentTime(time.Now())
	eval := p.vars.bind(ctx, doc, base, p.lookup.values(idx))
	var events []schEvent
	var spans []schSpan
	ends := make([]int, len(p.patterns))
	seen := map[helium.Node]bool{}
	for i := range p.patterns {
		pat := &p.patterns[i]
		events = events[:0]
		clear(seen)
		for j := range pat.rules {
			rule := &pat.rules[j]
			nodes, err := rule.match.selectNodes(ctx, doc, eval, idx)
			if err != nil {
				return schOutput{}, err
			}
			for _, node := range nodes {
				if !seen[node] {
					seen[node] = true
					events = append(events, schEvent{node, rule, idx.position(node)})
				}
			}
		}
		slices.SortFunc(events, func(a, b schEvent) int { return cmp.Compare(a.pos, b.pos) })
		for _, event := range events {
			r := event.rule
			tests := r.assertions
			// Group short tests to amortize scheduling. Rules with local
			// bindings stay together so their values are computed only once.
			const width = 12
			first := true
			for len(tests) > width && len(r.locals) == 0 {
				spans = append(spans, schSpan{node: event.node, rule: r, tests: tests[:width], first: first})
				tests = tests[width:]
				first = false
			}
			spans = append(spans, schSpan{node: event.node, rule: r, tests: tests, first: first})
		}
		ends[i] = len(spans)
	}
	// The large EN modules have hundreds of independent assertions. Each
	// worker owns an evaluation state. All workers see the same read-only
	// document, global bindings, XPath clock and shared document-order cache.
	workers := 1
	if len(spans) > 64 {
		workers = min(4, runtime.GOMAXPROCS(0))
	}
	var cursor atomic.Uint64
	parallel(workers, func(_ int) {
		state := eval.NewEvalState(doc)
		for {
			i := int(cursor.Add(1) - 1)
			if i >= len(spans) {
				break
			}
			spans[i].err = spans[i].check(ctx, eval, state, idx)
		}
	})

	var out schOutput
	var b xmlBuffer
	b.Grow(8192)
	b.WriteString(p.header)
	uri := helium.NodeGetBase(doc, doc)
	start := 0
	for i, end := range ends {
		active := p.patterns[i].pattern
		active.Documents = uri
		out.group.Patterns = append(out.group.Patterns, active)
		b.WriteString("<ns2:active-pattern")
		b.attr("documents", uri)
		b.attr("id", active.ID)
		b.attr("name", active.Name)
		b.WriteString("/>")
		for _, span := range spans[start:end] {
			if span.err != nil {
				return schOutput{}, span.err
			}
			if span.first {
				b.WriteString(span.rule.firedXML)
				out.group.FiredRules = append(out.group.FiredRules, span.rule.fired)
			}
			for _, msg := range span.messages {
				msg.CustomLevel = levels[msg.ID]
				out.group.Messages = append(out.group.Messages, msg)
				b.WriteString("<ns2:failed-assert")
				b.attr("flag", msg.Flag)
				b.attr("id", msg.ID)
				b.attr("location", msg.Location)
				b.attr("test", msg.Test)
				b.WriteByte('>')
				b.value("ns2:text", msg.Text)
				b.WriteString("</ns2:failed-assert>")
			}
		}
		start = end
	}
	b.WriteString("</ns2:schematron-output>")
	out.xml = b.Bytes()
	return out, nil
}

func (a *schAssertion) fails(ctx context.Context, state *xpath3.EvalState, node helium.Node, idx *schIndex) (bool, error) {
	if a.path != nil {
		first := a.path[0]
		if len(idx.named[first.local]) == 0 && (first.otherLocal == "" || len(idx.named[first.otherLocal]) == 0) {
			return false, nil
		}
		return schPathExists(node, a.path), nil
	}
	if a.predicate != nil {
		if failed, ok := a.predicate(idx, node.(*helium.Element)); ok {
			return failed, nil
		}
	}
	res, err := a.condition.EvaluateReuse(ctx, state, node)
	if err != nil {
		return false, err
	}
	return res.EBV()
}

func (a *schAssertion) finding(ctx context.Context, state *xpath3.EvalState, node helium.Node) (Message, error) {
	msg := a.message
	var b strings.Builder
	for _, part := range a.text {
		if part.expr == nil {
			b.WriteString(part.literal)
			continue
		}
		result, err := part.expr.EvaluateReuse(ctx, state, node)
		if err != nil {
			return Message{}, err
		}
		b.WriteString(result.StringValue())
	}
	msg.Text = b.String()
	msg.Location = schLocation(node)
	return msg, nil
}

// Implement schxslt:location for the element contexts used by these modules.
// The index is one-based among siblings sharing the same expanded name.
func schLocation(n helium.Node) string {
	var parts []string
	for e, ok := n.(*helium.Element); ok; e, ok = e.Parent().(*helium.Element) {
		pos := 1
		for s := e.PrevSibling(); s != nil; s = s.PrevSibling() {
			if prev, ok := s.(*helium.Element); ok && prev.LocalName() == e.LocalName() && prev.URI() == e.URI() {
				pos++
			}
		}
		parts = append(parts, "Q{"+e.URI()+"}"+e.LocalName()+"["+strconv.Itoa(pos)+"]")
	}
	slices.Reverse(parts)
	return "/" + strings.Join(parts, "/")
}
