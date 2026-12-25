// Package validator validates XML documents using KoSIT scenario definitions.
// A compiled Validator is safe to reuse across goroutines.
package validator

import (
	"bytes"
	"context"
	"embed"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/itplr-kosit/validator/internal/schema"
	"github.com/lestrrat-go/helium"
	"github.com/lestrrat-go/helium/xpath3"
)

const (
	EngineName       = "KoSIT Validator"
	Version          = "1.6.3"
	Build            = "${build.number}"
	FrameworkVersion = "1.0.2"
	scenarioNS       = "http://www.xoev.de/de/validator/framework/1/scenarios"
	inputNS          = "http://www.xoev.de/de/validator/framework/1/createreportinput"
	svrlNS           = "http://purl.oclc.org/dsdl/svrl"
)

//go:embed src/main/model/xsd/*.xsd
var framework embed.FS

func frameworkSchema(name string) func() (*schema.Schema, error) {
	return sync.OnceValues(func() (*schema.Schema, error) {
		return schema.CompileFS(framework, "src/main/model/xsd/"+name+".xsd")
	})
}

var (
	scenarioSchema  = frameworkSchema("scenarios")
	reportSchema    = frameworkSchema("createReportInput")
	assertionSchema = frameworkSchema("assertions")
)

// ValidateAssertions checks the assertion document against the framework schema.
func ValidateAssertions(data []byte) error {
	if _, err := parse(data, ""); err != nil {
		return err
	}
	s, err := assertionSchema()
	if err != nil {
		return err
	}
	if violations := s.Validate(data); len(violations) > 0 {
		return errors.New(violations[0].Message)
	}
	return nil
}

// Config supplies either a scenarios.xml location or an in-memory definition.
// Repository defaults to the directory containing Scenarios.
type Config struct {
	Scenarios  string
	Definition *Configuration
	Repository string
	Mode       ResolvingMode
	// Resolve, when supplied, takes responsibility for resource access policy.
	// It receives absolute URLs and must be safe to call concurrently.
	Resolve func(uri string) ([]byte, error)
}

// FromFS loads a packaged configuration, including its resources, without
// extracting it. Pass an embed.FS, zip.Reader or another trusted fs.FS.
// Restrict fsys to the files the rule set is permitted to access.
func FromFS(fsys fs.FS, scenarios string) Config {
	u := url.URL{Scheme: "embedded", Path: "/" + scenarios}
	return Config{Scenarios: u.String(), Resolve: func(uri string) ([]byte, error) {
		parsed, err := url.Parse(uri)
		if err != nil || parsed.Scheme != "embedded" || parsed.Host != "" {
			return nil, fmt.Errorf("external resource %q", uri)
		}
		return fs.ReadFile(fsys, strings.TrimPrefix(parsed.Path, "/"))
	}}
}

// Configuration describes the XML scenarios model. For programmatic
// definitions, omitted metadata gets the defaults of the builder API.
type Configuration struct {
	XMLName          xml.Name    `xml:"http://www.xoev.de/de/validator/framework/1/scenarios scenarios"`
	FrameworkVersion string      `xml:"frameworkVersion,attr"`
	Name             string      `xml:"name"`
	Author           string      `xml:"author,omitempty"`
	Date             string      `xml:"date"`
	Description      Description `xml:"description"`
	Scenarios        []Scenario  `xml:"scenario"`
	Fallback         Resource    `xml:"noScenarioReport>resource"`
}

type Block struct {
	XMLName xml.Name
	Text    string   `xml:",chardata"`
	Items   []string `xml:"li"`
}

type Scenario struct {
	XMLName     xml.Name     `xml:"scenario"`
	Name        string       `xml:"name"`
	Description *Description `xml:"description,omitempty"`
	Namespaces  []Namespace  `xml:"namespace"`
	Match       string       `xml:"match"`
	Schemas     []Resource   `xml:"validateWithXmlSchema>resource"`
	Schematron  []Schematron `xml:"validateWithSchematron"`
	Report      *Report      `xml:"createReport,omitempty"`
	AcceptMatch string       `xml:"acceptMatch,omitempty"`
}

type Description struct {
	Blocks []Block `xml:",any"`
}

type Namespace struct {
	Prefix string `xml:"prefix,attr"`
	URI    string `xml:",chardata"`
}

type Resource struct {
	Name     string `xml:"name"`
	Location string `xml:"location"`
}

type Schematron struct {
	PSVI     *bool    `xml:"psvi,attr,omitempty"`
	Resource Resource `xml:"resource"`
}

type Report struct {
	Resource     Resource      `xml:"resource"`
	CustomLevels []CustomLevel `xml:"customLevel"`
}

type CustomLevel struct {
	Level string `xml:"level,attr"`
	IDs   string `xml:",chardata"`
}

type Validator struct {
	configs      []Configuration
	source       func() []byte
	scenarios    []*compiledScenario
	fallback     *compiledScenario
	reportSchema *schema.Schema
}

type compiledScenario struct {
	definition    *Scenario
	repo          *repository
	schema        *schema.Schema
	match, accept *xpath3.Expression
	evaluator     xpath3.Evaluator
	rules         []*compiledStyle
	report        *compiledStyle
	levels        map[string]string
	scenarioXML   []byte
}

func (v *Validator) ScenarioCount() int       { return len(v.scenarios) }
func (v *Validator) ConfigurationXML() []byte { return v.source() }

// Configurations returns snapshots of the loaded definitions.
func (v *Validator) Configurations() []Configuration {
	out := make([]Configuration, len(v.configs))
	for i, c := range v.configs {
		b, _ := xml.Marshal(c)
		_ = xml.Unmarshal(b, &out[i])
	}
	return out
}

// Load reads and compiles all configurations. Each must be valid in its own
// right. The first fallback applies across all configurations.
func Load(configs ...Config) (*Validator, error) {
	if len(configs) == 0 {
		return nil, errors.New("must provide at least one configuration")
	}
	v := &Validator{}
	for _, cfg := range configs {
		def, src, repo, err := cfg.read()
		if err != nil {
			return nil, fmt.Errorf("loading scenarios %q: %w", cfg.Scenarios, err)
		}
		if v.source == nil {
			if cfg.Definition != nil {
				v.source = func() []byte { return bytes.Clone(src) }
			} else {
				location, _ := absoluteURL(cfg.Scenarios)
				v.source = func() []byte { b, _ := cfg.readURL(location); return b }
			}
		}
		v.configs = append(v.configs, def)
		if err = v.compile(&def, repo); err != nil {
			return nil, fmt.Errorf("loading %q: %w", def.Name, err)
		}
	}
	var err error
	v.reportSchema, err = reportSchema()
	if err != nil {
		return nil, fmt.Errorf("loading report schema: %w", err)
	}
	return v, nil
}

func (cfg Config) read() (Configuration, []byte, *repository, error) {
	var def Configuration
	var src []byte
	var location *url.URL
	var err error
	if cfg.Definition != nil {
		if cfg.Scenarios != "" {
			return def, nil, nil, errors.New("supply only one scenario definition")
		}
		c := *cfg.Definition
		if c.FrameworkVersion == "" {
			c.FrameworkVersion = FrameworkVersion
		}
		if c.Name == "" {
			c.Name = "Custom"
		}
		if c.Date == "" {
			c.Date = time.Now().Format(time.DateOnly)
		}
		if c.Author == "" {
			c.Author = "API"
		}
		if len(c.Description.Blocks) == 0 {
			c.Description.Blocks = []Block{{XMLName: xml.Name{Local: "p"}}}
		}
		src, err = xml.Marshal(c)
	} else {
		location, err = absoluteURL(cfg.Scenarios)
		if err == nil {
			src, err = cfg.readURL(location)
		}
	}
	if err != nil {
		return def, nil, nil, err
	}
	repo, err := newRepository(cfg, location)
	if err != nil {
		return def, nil, nil, err
	}
	doc, err := parse(src, "")
	if err != nil {
		return def, nil, nil, err
	}
	root := doc.DocumentElement()
	version, _ := root.GetAttribute("frameworkVersion")
	if root.URI() != scenarioNS || !strings.HasPrefix(version, "1") {
		return def, nil, nil, fmt.Errorf("unsupported scenario configuration, expected %q version 1.x", scenarioNS)
	}
	s, err := scenarioSchema()
	if err != nil {
		return def, nil, nil, err
	}
	if violations := s.Validate(src); len(violations) > 0 {
		return def, nil, nil, errors.New(violations[0].Message)
	}
	for node := range helium.Descendants(root) {
		if e, ok := node.(*helium.Element); ok && e.LocalName() == "acceptMatch" && strings.TrimSpace(string(e.Content())) == "" {
			return def, nil, nil, fmt.Errorf("%w: empty acceptMatch", ErrInvalidXPath)
		}
	}
	// Decode the parsed tree so supported non-UTF-8 encodings work here too.
	var utf8 bytes.Buffer
	if err = helium.NewWriter().XMLDeclaration(false).OutputEncoding("UTF-8").WriteTo(&utf8, root); err != nil {
		return def, nil, nil, err
	}
	if err = xml.Unmarshal(utf8.Bytes(), &def); err != nil {
		return def, nil, nil, err
	}
	def.Name, def.Author = token(def.Name), token(def.Author)
	return def, src, repo, nil
}

func token(s string) string { return strings.Join(strings.Fields(s), " ") }

var normalizeSpaces = strings.NewReplacer("\t", " ", "\r", " ", "\n", " ")

func (s *Scenario) normalize() {
	s.Name = token(s.Name)
	s.Match = strings.TrimSpace(s.Match)
	s.AcceptMatch = strings.TrimSpace(s.AcceptMatch)
	if s.Description != nil {
		for i := range s.Description.Blocks {
			b := &s.Description.Blocks[i]
			b.XMLName.Space = ""
			b.Text = normalizeSpaces.Replace(b.Text)
			if len(b.Items) > 0 {
				b.Text = ""
			}
			for j := range b.Items {
				b.Items[j] = normalizeSpaces.Replace(b.Items[j])
			}
		}
	}
	for i := range s.Schemas {
		s.Schemas[i].Name = token(s.Schemas[i].Name)
	}
	for i := range s.Schematron {
		s.Schematron[i].Resource.Name = token(s.Schematron[i].Resource.Name)
	}
	if s.Report != nil {
		s.Report.Resource.Name = token(s.Report.Resource.Name)
		for i := range s.Report.CustomLevels {
			l := &s.Report.CustomLevels[i]
			l.IDs = token(l.IDs)
		}
	}
}

// ErrInvalidXPath distinguishes a static configuration error from a failure
// evaluating a valid XPath against one document.
var ErrInvalidXPath = errors.New("cannot compile XPath")

func compileXPath(expr string, ns map[string]string) (*xpath3.Expression, error) {
	e, err := xpath3.NewCompiler().Compile(expr)
	if err == nil {
		err = e.Validate(ns)
	}
	if err != nil {
		return nil, fmt.Errorf("%w %q: %w", ErrInvalidXPath, expr, err)
	}
	return e, nil
}

// Compile each distinct artifact once per repository, including resources
// shared between the fallback and several invoice scenarios.
func (v *Validator) compile(c *Configuration, repo *repository) error {
	var jobs []func() error
	styles := make(map[string]func() (*compiledStyle, error))
	schemas := make(map[string]func() (*schema.Schema, error))
	addStyle := func(dst **compiledStyle, location string) {
		load := styles[location]
		if load == nil {
			load = sync.OnceValues(func() (*compiledStyle, error) { return repo.compileStyle(location) })
			styles[location] = load
		}
		jobs = append(jobs, func() error {
			var err error
			*dst, err = load()
			if err != nil {
				return fmt.Errorf("stylesheet %s: %w", location, err)
			}
			return nil
		})
	}
	for i := range c.Scenarios {
		d := &c.Scenarios[i]
		d.normalize()
		ns := map[string]string{}
		for _, n := range d.Namespaces {
			if _, exists := ns[n.Prefix]; exists {
				return fmt.Errorf("duplicate namespace prefix %q", n.Prefix)
			}
			ns[n.Prefix] = strings.TrimSpace(n.URI)
		}
		s := &compiledScenario{definition: d, repo: repo, evaluator: xpath3.NewEvaluator(0).Namespaces(ns).StrictPrefixes(), levels: map[string]string{}}
		var err error
		s.match, err = compileXPath(d.Match, ns)
		if err != nil {
			return err
		}
		if d.AcceptMatch != "" {
			s.accept, err = compileXPath(d.AcceptMatch, ns)
			if err != nil {
				return err
			}
		}
		s.scenarioXML, err = xml.Marshal(d)
		if err != nil {
			return err
		}
		files := make([]string, len(d.Schemas))
		for j, r := range d.Schemas {
			files[j] = r.Location
		}
		key := strings.Join(files, "\x00")
		load := schemas[key]
		if load == nil {
			load = sync.OnceValues(func() (*schema.Schema, error) { return repo.compileSchema(files) })
			schemas[key] = load
		}
		jobs = append(jobs, func() error {
			result, e := load()
			if e != nil {
				return fmt.Errorf("schema for %q: %w", d.Name, e)
			}
			s.schema = result
			return nil
		})
		s.rules = make([]*compiledStyle, len(d.Schematron))
		for j, r := range d.Schematron {
			addStyle(&s.rules[j], r.Resource.Location)
		}
		if d.Report != nil {
			addStyle(&s.report, d.Report.Resource.Location)
			for _, l := range d.Report.CustomLevels {
				for _, id := range strings.Fields(l.IDs) {
					s.levels[id] = l.Level
				}
			}
		}
		v.scenarios = append(v.scenarios, s)
	}
	fallback := &compiledScenario{repo: repo}
	addStyle(&fallback.report, c.Fallback.Location)
	if v.fallback == nil {
		v.fallback = fallback
	}
	failures := make([]error, len(jobs))
	parallel(len(jobs), func(i int) { failures[i] = jobs[i]() })
	for _, err := range failures {
		if err != nil {
			return err
		}
	}
	return nil
}

func parallel(n int, f func(int)) {
	if n == 1 {
		f(0)
		return
	}
	var group sync.WaitGroup
	workers := min(n, runtime.GOMAXPROCS(0))
	for start := range workers {
		group.Go(func() {
			for i := start; i < n; i += workers {
				f(i)
			}
		})
	}
	group.Wait()
}

func (v *Validator) selectScenario(ctx context.Context, doc *helium.Document) *compiledScenario {
	var match *compiledScenario
	for _, s := range v.scenarios {
		if ok, err := s.evaluator.EvaluateEBV(ctx, s.match, doc); err == nil && ok {
			if match != nil {
				return v.fallback
			}
			match = s
		}
	}
	if match == nil {
		return v.fallback
	}
	return match
}
