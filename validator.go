package validator

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/itplr-kosit/validator/internal/schema"
	"github.com/lestrrat-go/helium"
	"github.com/lestrrat-go/helium/xpath3"
)

// Recommendation is deliberately independent of schema and Schematron validity.
type Recommendation string

const (
	Acceptable Recommendation = "ACCEPTABLE"
	Reject     Recommendation = "REJECT"
	Undefined  Recommendation = "UNDEFINED"
)

type XMLError = schema.Error

// Input supplies the original document bytes. Digest and Algorithm can be
// provided together for a previously hashed input. The default is SHA-256.
type Input struct {
	Name      string
	Data      []byte
	Algorithm string
	Digest    []byte
	// SinglePass reproduces the schema error positions of a streamed input.
	SinglePass bool
	// OmitReportInput skips the standalone copy of the intermediate XML.
	// The full validated input is still passed to the report stylesheet.
	OmitReportInput bool
}

func (in Input) WithDigest(algorithm string, h hash.Hash) Input {
	h.Reset()
	h.Write(in.Data)
	in.Algorithm, in.Digest = algorithm, h.Sum(nil)
	return in
}

func ReadFile(path string) (Input, error) {
	u, err := absoluteURL(path)
	if err != nil {
		return Input{}, err
	}
	data, err := (Config{}).readURL(u)
	return Input{Name: u.EscapedPath(), Data: data}, err
}

// ReadURL reads an explicitly supplied local file or HTTP(S) URL. Only use
// trusted URLs. This does not enable network access for scenario resources.
func ReadURL(u *url.URL) (Input, error) {
	if u == nil || !u.IsAbs() || u.RequestURI() == "" {
		return Input{}, errors.New("expected an absolute URL")
	}
	data, err := (Config{Mode: AllowRemote}).readURL(u)
	return Input{Name: u.RequestURI(), Data: data}, err
}

// ReadDocument snapshots a parsed tree. Like the XdmNode input in Java,
// it uses the supplied name as its identifier in the absence of source bytes.
func ReadDocument(name string, doc *helium.Document) (Input, error) {
	if doc == nil || doc.DocumentElement() == nil || strings.TrimSpace(name) == "" {
		return Input{}, errors.New("expected a document with a root element and a name")
	}
	if doc.IntSubset() != nil || doc.ExtSubset() != nil {
		return Input{}, errors.New("DOCTYPE is disallowed")
	}
	return Input{Name: name, Data: serialize(doc), Algorithm: "NAME", Digest: []byte(name)}, nil
}

// SchematronResult groups the rules and messages for one validation stylesheet.
type SchematronResult struct {
	Resource   Resource
	Patterns   []Pattern
	FiredRules []FiredRule
	Messages   []Message
}

type Pattern struct{ ID, Name, Role, Documents string }
type FiredRule struct{ Context, ID, Name, Role, Flag string }

type Message struct {
	ID, Flag, Role, Location, Test, Text string
	Failed                               bool
	CustomLevel                          string
}

type HTML struct {
	Type    string
	Content []byte
}

type Result struct {
	Name, Scenario                     string
	Recommendation                     Recommendation
	ProcessingErrors                   []string
	SchemaErrors, WellformednessErrors []XMLError
	Schematron                         []Message
	SchematronResults                  []SchematronResult
	Report, ReportInput                []byte
	// Document is the transformed report tree. Treat it as read-only.
	Document                     *helium.Document
	schemaEvaluated, emptyOutput bool
}

func (r *Result) IsAcceptable() bool {
	return r.IsProcessingSuccessful() && r.Recommendation == Acceptable
}
func (r *Result) IsProcessingSuccessful() bool {
	return len(r.ProcessingErrors) == 0 && r.Document != nil
}
func (r *Result) IsWellformed() bool      { return len(r.WellformednessErrors) == 0 }
func (r *Result) IsSchemaValid() bool     { return r.schemaEvaluated && len(r.SchemaErrors) == 0 }
func (r *Result) IsSchematronValid() bool { return !r.emptyOutput && !r.hasFailedAssertions() }
func (r *Result) IsValid() bool {
	return r.IsWellformed() && r.IsSchemaValid() && r.IsSchematronValid()
}
func (r *Result) hasFailedAssertions() bool {
	for _, m := range r.Schematron {
		if m.Failed {
			return true
		}
	}
	return false
}

func (r *Result) FailedAsserts() []Message {
	var failed []Message
	for _, m := range r.Schematron {
		if m.Failed {
			failed = append(failed, m)
		}
	}
	return failed
}

func (r *Result) CustomFailedAsserts() []Message {
	var result []Message
	for _, m := range r.Schematron {
		if m.Failed && m.CustomLevel != "" {
			result = append(result, m)
		}
	}
	return result
}

// Matches evaluates the effective boolean value of an XPath on the report.
func (r *Result) Matches(expr string, ns map[string]string) (bool, error) {
	if r.Document == nil {
		return false, errors.New("no report document")
	}
	e, err := compileXPath(expr, ns)
	if err != nil {
		return false, err
	}
	return xpath3.NewEvaluator(0).Namespaces(ns).StrictPrefixes().EvaluateEBV(context.Background(), e, r.Document)
}

func (v *Validator) Check(name string, data []byte) *Result {
	return v.CheckInput(Input{Name: name, Data: data})
}

func (v *Validator) CheckReader(name string, src io.Reader) (*Result, error) {
	b, err := io.ReadAll(src)
	if err != nil {
		return nil, err
	}
	return v.CheckInput(Input{Name: name, Data: b, SinglePass: true}), nil
}

func (v *Validator) CheckFile(path string) (*Result, error) {
	in, err := ReadFile(path)
	if err != nil {
		return nil, err
	}
	return v.CheckInput(in), nil
}

// CheckBatch retains input order even when names repeat.
func (v *Validator) CheckBatch(inputs []Input) []*Result {
	out := make([]*Result, len(inputs))
	parallel(len(inputs), func(i int) { out[i] = v.CheckInput(inputs[i]) })
	return out
}

func parse(data []byte, base string) (*helium.Document, error) {
	d, err := helium.NewParser().BlockXXE(true).MergeCDATA(true).
		MaxNodeContentSize(max(helium.DefaultMaxNodeContentSize, len(data))).
		BaseURI(base).Parse(context.Background(), data)
	if err != nil {
		return nil, err
	}
	if d.IntSubset() != nil || d.ExtSubset() != nil {
		return nil, errors.New(`DOCTYPE is disallowed when the feature "http://apache.org/xml/features/disallow-doctype-decl" set to true.`)
	}
	d.SetURL(base)
	return d, nil
}

func parseMessage(name string, err error) string {
	msg := err.Error()
	var pe helium.ErrParseError
	if errors.As(err, &pe) {
		msg = pe.Err.Error()
	}
	switch {
	case strings.HasPrefix(msg, "expected end tag '"):
		tag := strings.TrimSuffix(strings.TrimPrefix(msg, "expected end tag '"), "'")
		msg = fmt.Sprintf(`The element type "%s" must be terminated by the matching end-tag "</%s>".`, tag, tag)
	case msg == "'</' is required":
		msg = "XML document structures must start and end within the same entity."
	case msg == "start tag expected, '<' not found":
		msg = "Content is not allowed in prolog."
	case msg == "empty document":
		msg = "Premature end of file."
	case msg == "extra content at document end":
		msg = "The markup in the document following the root element must be well-formed."
	}
	return "IOException while reading resource " + name + ": SXXP0003   Error reported by XML parser: " + msg
}

func transformMessage(err error) string {
	if err.Error() == "FOER0000: error() called" {
		return "Error signalled by application call on error()"
	}
	return err.Error()
}

func documentURI(name string) string {
	if filepath.IsAbs(name) || strings.HasPrefix(name, "/") {
		if path, err := url.PathUnescape(name); err == nil {
			name = path
		}
		return fileURL(name).String()
	}
	return name
}

// CheckInput runs all stages, including a fallback report for malformed,
// unrecognized or ambiguous input. A processing failure is part of the result.
func (v *Validator) CheckInput(in Input) *Result {
	return v.checkInput(in, time.Now(), nil)
}

// CheckReport runs the same validation as CheckInput and returns just the
// serialized report and recommendation. Processing failures return Undefined,
// along with the error report when one could be generated.
func (v *Validator) CheckReport(in Input) ([]byte, Recommendation) {
	var stream reportStream
	defer stream.release()
	r := v.checkInput(in, time.Now(), &stream)
	if !r.IsProcessingSuccessful() {
		return r.Report, Undefined
	}
	return r.Report, r.Recommendation
}

func (v *Validator) checkInput(in Input, now time.Time, stream *reportStream) *Result {
	if stream != nil {
		in.OmitReportInput = true
	}
	ctx := context.Background()
	r := &Result{Name: in.Name, Recommendation: Undefined}
	if in.Digest == nil {
		h := sha256.Sum256(in.Data)
		in.Algorithm, in.Digest = "SHA-256", h[:]
	}
	doc, err := parse(in.Data, documentURI(in.Name))
	s := v.fallback
	if err != nil {
		msg := parseMessage(in.Name, err)
		r.WellformednessErrors = []XMLError{{Severity: "SEVERITY_FATAL_ERROR", Message: msg}}
		r.ProcessingErrors = append(r.ProcessingErrors, msg)
		doc, _ = parse([]byte("<error-message>"+textEscape.Replace(msg)+"</error-message>"), inputNS)
	} else {
		s = v.selectScenario(ctx, doc)
	}
	if s.definition != nil {
		r.Scenario = s.definition.Name
		r.schemaEvaluated = true
		r.SchemaErrors = s.schema.Validate(in.Data)
		if in.SinglePass && len(r.SchemaErrors) > 0 {
			// The Java stream adapter validates the serialized tree. Avoid
			// that extra round trip unless diagnostics need its coordinates.
			r.SchemaErrors = s.schema.Validate(serialize(doc))
		}
	}
	outputs := r.runSchematron(ctx, s, doc)
	r.generateReport(ctx, v.reportSchema, s, doc, outputs, in, now, stream)
	return r
}

type schOutput struct {
	group SchematronResult
	xml   []byte
}

func (s *compiledScenario) evaluateRules(ctx context.Context, style *compiledStyle, doc *helium.Document, idx *schIndex) (schOutput, error) {
	if style.sch != nil {
		if out, err := style.sch.run(ctx, doc, s.levels, idx); err == nil {
			return out, nil
		}
	}
	result, err := s.repo.transform(ctx, style.sheet, doc, nil)
	if err != nil {
		return schOutput{}, err
	}
	e := result.DocumentElement()
	if e == nil || e.URI() != svrlNS || e.LocalName() != "schematron-output" {
		return schOutput{}, errors.New("expected svrl:schematron-output")
	}
	var out schOutput
	out.group.collectMessages(e, s.levels)
	var b xmlBuffer
	b.svrl(e)
	out.xml = b.Bytes()
	return out, nil
}

func (r *Result) runSchematron(ctx context.Context, s *compiledScenario, doc *helium.Document) []schOutput {
	if !r.IsSchemaValid() {
		return nil
	}
	// Both invoice rule sets use the same immutable name and order index.
	var idx *schIndex
	for _, style := range s.rules {
		if style.sch != nil {
			idx = newSchIndex(doc)
			break
		}
	}
	// Helium initializes qualified names lazily. Populate them before
	// evaluating independent rules over the same read-only document.
	if idx == nil && len(s.rules) > 1 {
		for node := range helium.Descendants(doc) {
			if e, ok := node.(*helium.Element); ok && e.Prefix() != "" {
				_ = e.Name()
			}
		}
	}
	outputs := make([]schOutput, len(s.rules))
	failures := make([]error, len(s.rules))
	parallel(len(s.rules), func(i int) {
		outputs[i], failures[i] = s.evaluateRules(ctx, s.rules[i], doc, idx)
	})
	for i, err := range failures {
		group := outputs[i].group
		group.Resource = s.definition.Schematron[i].Resource
		if err != nil {
			name := s.definition.Schematron[i].Resource.Name
			r.ProcessingErrors = append(r.ProcessingErrors, fmt.Sprintf("Error processing schematron validation %s. Error is %s", name, transformMessage(err)))
			r.emptyOutput = true
		} else {
			if len(group.Patterns)+len(group.FiredRules)+len(group.Messages) == 0 {
				r.emptyOutput = true
			}
			r.Schematron = append(r.Schematron, group.Messages...)
		}
		r.SchematronResults = append(r.SchematronResults, group)
	}
	return outputs
}

// Custom Schematron modules can emit different SVRL structures even when
// a scenario imports the stock XRechnung report. Keep those on full XSLT.
func (s *compiledScenario) invoiceReport() *fastReport {
	if s.report.fastReport == nil {
		return nil
	}
	for _, rule := range s.rules {
		if rule.sch == nil {
			return nil
		}
	}
	return s.report.fastReport
}

func (r *Result) generateReport(ctx context.Context, reportSchema *schema.Schema, s *compiledScenario, doc *helium.Document, outputs []schOutput, in Input, now time.Time, stream *reportStream) {
	identification := identification{now.Format("2006-01-02T15:04:05.000Z07:00"), in.Algorithm, base64.StdEncoding.EncodeToString(in.Digest)}
	raw := r.createReportInput(identification, s, outputs)
	if violations := reportSchema.Validate(raw); len(violations) > 0 {
		r.ProcessingErrors = append(r.ProcessingErrors, "Report input has errors ["+violations[0].Message+"]")
		raw = r.createReportInput(identification, s, outputs)
	}
	input, err := parse(raw, "")
	previous := len(r.ProcessingErrors)
	var table *helium.Element
	if err == nil {
		if s.report == nil {
			r.Document = input
		} else {
			r.Document, table = s.invoiceReport().render(ctx, input, doc, stream != nil && s.canStreamRows())
			if r.Document == nil {
				r.Document, err = s.repo.transform(ctx, s.report.sheet, input, doc)
			}
		}
	}
	if err != nil {
		r.ProcessingErrors = append(r.ProcessingErrors, "Can not create final report: "+transformMessage(err))
	} else if table != nil {
		stream.invoice, stream.input, stream.result = doc, input, r.Document
		r.Report = serializeInvoiceReport(r.Document, table, doc.DocumentElement(), len(in.Data))
	} else {
		r.Report = serialize(r.Document)
	}
	r.computeAcceptance(ctx, s)
	if in.OmitReportInput {
		return
	}
	if len(r.ProcessingErrors) != previous {
		input, _ = parse(r.createReportInput(identification, s, outputs), "")
	}
	if input != nil {
		r.ReportInput = serializeInput(input)
	} else {
		r.ReportInput = raw
	}
}

func (r *Result) computeAcceptance(ctx context.Context, s *compiledScenario) {
	if !r.IsProcessingSuccessful() && r.IsWellformed() {
		return
	}
	accept := false
	if r.IsSchemaValid() && r.Document != nil {
		if s.accept != nil {
			var err error
			accept, err = s.evaluator.EvaluateEBV(ctx, s.accept, r.Document)
			if err != nil {
				r.ProcessingErrors = append(r.ProcessingErrors, "Error evaluating accept recommendation: "+err.Error())
				return
			}
		} else {
			accept = !r.hasFailedAssertions()
		}
	}
	if accept {
		r.Recommendation = Acceptable
	} else {
		r.Recommendation = Reject
	}
}
