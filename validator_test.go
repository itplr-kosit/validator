package validator

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

const examples = "src/test/resources/examples/"
const simple = examples + "simple/"
const relative = simple + "scenarios-with-relative-paths.xml"

func loadTest(t testing.TB, configs ...Config) *Validator {
	t.Helper()
	if len(configs) == 0 {
		configs = []Config{{Scenarios: relative}}
	}
	v, err := Load(configs...)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func readTest(t testing.TB, file string) []byte {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestJavaDecisions(t *testing.T) {
	v := loadTest(t)
	// The Java Result API reports Schematron as valid if no rules ran.
	tests := []struct {
		file, scenario                                        string
		wellformed, schema, schematron, processed, acceptable bool
	}{
		{"foo-custom-level-error.xml", "NoAcceptMatch", true, true, false, true, false},
		{"foo-schematron-invalid.xml", "NoAcceptMatch", true, true, false, true, false},
		{"foo.xml", "NoAcceptMatch", true, true, true, true, true},
		{"no-xml.file", "", false, false, true, false, false},
		{"simple-not-wellformed.xml", "", false, false, true, false, false},
		{"simple-schema-invalid.xml", "Simple", true, false, true, true, false},
		{"simple-schematron-invalid.xml", "Simple", true, true, false, true, true},
		{"simple.xml", "Simple", true, true, true, true, true},
		{"unknown.xml", "", true, false, true, true, false},
		{"withManualReject.xml", "Simple", true, true, true, true, false},
	}
	for _, test := range tests {
		t.Run(test.file, func(t *testing.T) {
			t.Parallel()
			data := readTest(t, simple+"input/"+test.file)
			r := v.Check(test.file, data)
			if r.Scenario != test.scenario || r.IsWellformed() != test.wellformed || r.IsSchemaValid() != test.schema ||
				r.IsSchematronValid() != test.schematron || r.IsProcessingSuccessful() != test.processed ||
				r.IsAcceptable() != test.acceptable || (r.Recommendation == Reject) == test.acceptable {
				t.Fatalf("unexpected result for %s: %s", test.file, r.ReportInput)
			}
			if len(r.SchematronResults) > 0 && !test.schema {
				t.Fatal("rule evaluation after XSD failure")
			}
			if test.schema {
				if len(r.SchematronResults) != 1 || len(r.SchematronResults[0].Patterns) != 1 || len(r.SchematronResults[0].FiredRules) != 1 {
					t.Fatalf("expected one rule and pattern: %+v", r.SchematronResults)
				}
				if !test.schematron && len(r.FailedAsserts()) != 1 {
					t.Fatalf("messages: %+v", r.Schematron)
				}
			}
			sum := sha256.Sum256(data)
			if !bytes.Contains(r.ReportInput, []byte(base64.StdEncoding.EncodeToString(sum[:]))) {
				t.Fatal("SHA-256 mismatch")
			}
			if errs := v.reportSchema.Validate(r.ReportInput); len(errs) != 0 {
				t.Fatal(errs)
			}
			ok, err := r.Matches("/r:report/r:result/in:createReportInput/in:documentIdentification/in:documentReference = '"+test.file+"'",
				map[string]string{"r": "http://validator.kosit.de/test-report", "in": inputNS})
			if err != nil || !ok {
				t.Fatalf("report reference: %v\n%s", err, r.Report)
			}
			if _, err := parse(r.Report, ""); err != nil {
				t.Fatalf("unreadable report: %v", err)
			}
		})
	}
}

func TestCustomLevelAndRuntimeFailure(t *testing.T) {
	v := loadTest(t, Config{Scenarios: simple + "scenarios-with-errors.xml", Repository: simple + "repository"})
	r, err := v.CheckFile(simple + "input/foo-custom-level-error.xml")
	if err != nil {
		t.Fatal(err)
	}
	changed := r.CustomFailedAsserts()
	if len(changed) != 1 || changed[0].ID != "content-2" || changed[0].CustomLevel != "warning" || !r.IsAcceptable() || r.IsSchematronValid() {
		t.Fatalf("unexpected custom level or decision: %+v, %s", changed, r.Recommendation)
	}
	r, err = v.CheckFile(simple + "input/simple.xml")
	if err != nil {
		t.Fatal(err)
	}
	if r.IsProcessingSuccessful() || r.IsSchematronValid() || r.Recommendation != Undefined || len(r.ProcessingErrors) != 1 || !bytes.Contains(r.Report, []byte("Error signalled by application call on error()")) {
		t.Fatalf("unexpected failure: %v, %s", r.ProcessingErrors, r.Report)
	}
}

func TestAmbiguousSelectionAndBatch(t *testing.T) {
	v := loadTest(t, Config{Scenarios: relative}, Config{Scenarios: relative})
	in, err := ReadFile(simple + "input/simple.xml")
	if err != nil {
		t.Fatal(err)
	}
	if r := v.CheckInput(in); r.Scenario != "" || r.IsAcceptable() || !r.IsProcessingSuccessful() || r.IsSchemaValid() {
		t.Fatalf("multiple matches should fall back: %s", r.Report)
	}
	v = loadTest(t, FromFS(os.DirFS(simple), "scenarios-with-relative-paths.xml"))
	configs := v.Configurations()
	configs[0].Scenarios[0].Name = "changed"
	if v.Configurations()[0].Scenarios[0].Name != "Simple" {
		t.Fatal("configuration is mutable")
	}
	var inputs []Input
	for i := range 16 {
		item := in
		item.Name = fmt.Sprintf("a&b-%d.xml", i)
		inputs = append(inputs, item.WithDigest("SHA-512", sha512.New()))
	}
	for i, r := range v.CheckBatch(inputs) {
		if !r.IsAcceptable() || r.Name != inputs[i].Name || !bytes.Contains(r.Report, []byte("SHA-512")) ||
			!bytes.Contains(r.Report, []byte("a&amp;b-")) {
			t.Fatalf("input %d: %s", i, r.ReportInput)
		}
	}
}

func simpleDefinition() Configuration {
	return Configuration{
		Scenarios: []Scenario{{
			Name: "demo", Match: "exists(/s:simple)", Namespaces: []Namespace{{"s", "http://validator.kosit.de/test-sample"}},
			Schemas: []Resource{{"sample", "simple.xsd"}},
		}},
		Fallback: Resource{"other", "report.xsl"},
	}
}

func TestProgrammaticIdentityAndSchemaGate(t *testing.T) {
	d := simpleDefinition()
	d.Scenarios[0].AcceptMatch = "true()"
	v := loadTest(t, Config{Definition: &d, Repository: simple + "repository"})
	for _, valid := range []bool{true, false} {
		file := "simple.xml"
		if !valid {
			file = "simple-schema-invalid.xml"
		}
		data := readTest(t, simple+"input/"+file)
		r, err := v.CheckReader("test.xml", bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if r.IsAcceptable() != valid || !r.IsProcessingSuccessful() || r.Document.DocumentElement().URI() != inputNS {
			t.Fatalf("identity: %s", r.Report)
		}
	}
}

func TestDocumentAndURLInputs(t *testing.T) {
	v := loadTest(t)
	data := readTest(t, simple+"input/simple.xml")
	doc, err := parse(data, "example")
	if err != nil {
		t.Fatal(err)
	}
	in, err := ReadDocument("example", doc)
	if err != nil {
		t.Fatal(err)
	}
	if r := v.CheckInput(in); !r.IsAcceptable() || in.Algorithm != "NAME" || string(in.Digest) != "example" {
		t.Fatalf("document input %s", r.ReportInput)
	}
	if _, err := ReadDocument("missing", nil); err == nil {
		t.Fatal("accepted a nil document")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write(data)
	}))
	defer server.Close()
	u, err := url.Parse(server.URL + "/invoice%201.xml?v=2")
	if err != nil {
		t.Fatal(err)
	}
	in, err = ReadURL(u)
	if err != nil || in.Name != "/invoice%201.xml?v=2" || !bytes.Equal(in.Data, data) || !v.CheckInput(in).IsAcceptable() {
		t.Fatalf("URL input %q, %v", in.Name, err)
	}
	if _, err := ReadFile(u.String()); err == nil {
		t.Fatal("ReadFile allowed a remote URL")
	}
}

func TestLargeTextNode(t *testing.T) {
	if testing.Short() {
		t.Skip("large attachment")
	}
	d := simpleDefinition()
	v := loadTest(t, Config{Definition: &d, Repository: simple + "repository"})
	data := []byte(`<simple xmlns="http://validator.kosit.de/test-sample"><content>` +
		strings.Repeat("x", 11<<20) + `</content></simple>`)
	if r := v.Check("large.xml", data); !r.IsAcceptable() {
		t.Fatalf("large document: %v %v", r.ProcessingErrors, r.SchemaErrors)
	}
}

func TestBooleanPathTests(t *testing.T) {
	for expr, want := range map[string]string{
		"not(not(c:code))":                   "c:code",
		"not(not((a:line|b:line)/c:amount))": "(a:line|b:line)/c:amount",
		"not(not(c:code) or not(c:amount))":  "",
		"not(not(c:code[1]))":                "",
		"not(not(c:code()))":                 "",
	} {
		m := pathTest.FindStringSubmatch(expr)
		if (m == nil && want != "") || (m != nil && m[1] != want) {
			t.Errorf("path test for %q: %v, want %q", expr, m, want)
		}
	}
}

func TestConfigurationErrors(t *testing.T) {
	if _, err := Load(); err == nil {
		t.Fatal("missing configuration accepted")
	}
	for _, p := range []string{"invalid/scenarios.xml", "invalid/scenarios-illforned.xml", "versioning/scenarios-newfeature.xml", "versioning/scenarios-newversion.xml"} {
		if _, _, _, err := (Config{Scenarios: examples + p}).read(); err == nil {
			t.Errorf("%s unexpectedly loaded", p)
		}
	}
	for _, p := range []string{"versioning/scenarios-base.xml", "versioning/scenarios-increment.xml"} {
		if _, _, _, err := (Config{Scenarios: examples + p}).read(); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	for _, expr := range []string{"/bad:root", "(", "", "   "} {
		def := simpleDefinition()
		def.Scenarios[0].Match = expr
		if _, err := Load(Config{Definition: &def, Repository: simple + "repository"}); err == nil {
			t.Errorf("invalid match %q accepted", expr)
		}
	}
}

func TestNoDTD(t *testing.T) {
	v := loadTest(t)
	for _, data := range [][]byte{
		readTest(t, "src/test/resources/evil/xxe.xml"),
		[]byte(`<!DOCTYPE simple [<!ENTITY x "value">]><simple>&x;</simple>`),
		[]byte(`<!DOCTYPE simple><simple/>`),
	} {
		if r := v.Check("test.xml", data); r.IsWellformed() || r.IsAcceptable() || r.IsProcessingSuccessful() {
			t.Errorf("DTD accepted: %s", r.Report)
		}
	}
	if !v.Check("test", []byte(`<x><!-- <!DOCTYPE harmless> --></x>`)).IsWellformed() {
		t.Fatal("false DTD match in a comment")
	}
}

func TestRepositoryConfinement(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "repo")
	if err := os.Mkdir(base, 0755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(dir, "outside")
	if err := os.WriteFile(outside, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	repo, err := newRepository(Config{Repository: base}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{outside, "../outside", "%2e%2e/outside", "https://example.invalid/", "file://host/a"} {
		if _, err := repo.read(path); err == nil {
			t.Errorf("allowed %s", path)
		}
	}
	if err := os.Symlink(outside, filepath.Join(base, "link")); err == nil {
		if _, err := repo.read("link"); err == nil {
			t.Fatal("allowed symlink outside repository")
		}
	}
	repo.mode = StrictLocal
	if _, err := repo.read("../outside"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.read("https://example.invalid/"); err == nil {
		t.Fatal("strict local allowed remote URI")
	}
}

func TestResourcePolicy(t *testing.T) {
	files := fstest.MapFS{}
	for _, path := range []string{"simple.xsd", "report.xsl", "some.txt", "simple.xsl"} {
		files[path] = &fstest.MapFile{Data: readTest(t, simple+"repository/"+path)}
	}
	files["scenarios.xml"] = &fstest.MapFile{Data: readTest(t, simple+"scenarios.xml")}
	server := httptest.NewServer(http.FileServerFS(files))
	defer server.Close()
	if _, err := Load(Config{Scenarios: server.URL + "/scenarios.xml"}); err == nil {
		t.Fatal("default mode allowed HTTP")
	}
	v := loadTest(t, Config{Scenarios: server.URL + "/scenarios.xml", Mode: AllowRemote})
	if r := v.Check("simple.xml", readTest(t, simple+"input/simple.xml")); !r.IsAcceptable() {
		t.Fatalf("%v", r.ProcessingErrors)
	}
	for _, test := range []struct {
		name, body   string
		compileError bool
	}{
		{"include", `<xsl:include href="file:///not-allowed.xsl"/>`, true},
		{"read", `<xsl:template match="/"><xsl:value-of select="unparsed-text('file:///not-allowed.txt')"/></xsl:template>`, false},
		{"secondary", `<xsl:template match="/"><xsl:result-document href="unwanted.xml"><test/></xsl:result-document></xsl:template>`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			files["report.xsl"] = &fstest.MapFile{Data: []byte(`<xsl:stylesheet version="2.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">` + test.body + `</xsl:stylesheet>`)}
			v, err := Load(FromFS(files, "scenarios.xml"))
			if err != nil {
				if test.compileError {
					return
				}
				t.Fatal(err)
			}
			if test.compileError {
				t.Fatal("unauthorized stylesheet loaded")
			}
			if r := v.Check("input", []byte("<unknown/>")); r.IsProcessingSuccessful() {
				t.Fatalf("unexpected report %s", r.Report)
			}
		})
	}
}

func TestInstanceHintsAndGroupedMatch(t *testing.T) {
	files := fstest.MapFS{}
	if err := fs.WalkDir(os.DirFS(simple+"repository"), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			files[path] = &fstest.MapFile{Data: readTest(t, simple+"repository/"+path)}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	files["scenarios.xml"] = &fstest.MapFile{Data: readTest(t, simple+"scenarios.xml")}
	cfg := FromFS(files, "scenarios.xml")
	read := cfg.Resolve
	cfg.Resolve = func(uri string) ([]byte, error) {
		if strings.Contains(uri, "hint.xsd") {
			t.Error("resolved instance hint")
		}
		return read(uri)
	}
	v := loadTest(t, cfg)
	r := v.Check("instance.xml", []byte(`<simple xmlns="http://validator.kosit.de/test-sample" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:schemaLocation="http://validator.kosit.de/test-sample http://localhost/hint.xsd"><inner>a</inner><content/></simple>`))
	if !r.IsAcceptable() {
		t.Fatalf("schema hint: %s", r.ReportInput)
	}
	if got := expandPattern("(/a[$x]/b | /c[$x]/d)/e"); got != "/a[$x]/b/e | /c[$x]/d/e" {
		t.Error(got)
	}
	if got := expandPattern("(a|b)[1]/c"); got != "(a|b)[1]/c" {
		t.Error(got)
	}
}

func TestImportedNamespaceScope(t *testing.T) {
	files := fstest.MapFS{
		"main.xsl": {Data: []byte(`<xsl:stylesheet version="2.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:p="urn:custom">
			<xsl:import href="base.xsl"/>
			<xsl:param name="input-document"/>
			<xsl:template name="extra"><detail><xsl:value-of select="$input-document/p:root"/></detail></xsl:template>
		</xsl:stylesheet>`)},
		"base.xsl": {Data: []byte(`<xsl:stylesheet version="2.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
			<xsl:template match="/"><report><xsl:call-template name="extra"/></report></xsl:template>
		</xsl:stylesheet>`)},
		"simple.xsd": {Data: readTest(t, simple+"repository/simple.xsd")},
	}
	d := simpleDefinition()
	d.Fallback.Location = "main.xsl"
	v := loadTest(t, Config{Definition: &d, Repository: "embedded:///", Resolve: FromFS(files, "unused").Resolve})
	r := v.Check("custom.xml", []byte(`<p:root xmlns:p="urn:custom">hello</p:root>`))
	if !r.IsProcessingSuccessful() || !bytes.Contains(r.Report, []byte(`<report><detail xmlns:p="urn:custom">hello</detail></report>`)) {
		t.Fatalf("unexpected namespace scope: %s %v", r.Report, r.ProcessingErrors)
	}
}

func TestRoundtripConfiguration(t *testing.T) {
	v := loadTest(t)
	cfg := v.Configurations()[0]
	b, err := xml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := scenarioSchema()
	if err != nil {
		t.Fatal(err)
	}
	if issues := raw.Validate(b); len(issues) > 0 {
		t.Fatal(issues)
	}
	clone := loadTest(t, Config{Definition: &cfg, Repository: simple})
	if r := clone.Check("foo", readTest(t, simple+"input/foo.xml")); !r.IsAcceptable() {
		t.Fatalf("%v", r.ProcessingErrors)
	}
}

func BenchmarkLoad(b *testing.B) {
	for b.Loop() {
		loadTest(b)
	}
}

func BenchmarkCheck(b *testing.B) {
	v := loadTest(b)
	data := readTest(b, simple+"input/simple.xml")
	b.ReportAllocs()
	for b.Loop() {
		if !v.Check("simple.xml", data).IsAcceptable() {
			b.Fatal("unexpected rejection")
		}
	}
}

func TestParallelSchematron(t *testing.T) {
	d := simpleDefinition()
	rule := Schematron{Resource: Resource{"check", "check.xsl"}}
	d.Scenarios[0].Schematron = []Schematron{rule, rule}
	files := fstest.MapFS{
		"simple.xsd": {Data: readTest(t, simple+"repository/simple.xsd")},
		"report.xsl": {Data: readTest(t, simple+"repository/report.xsl")},
		"check.xsl": {Data: []byte(`<xsl:stylesheet version="2.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:v="http://purl.oclc.org/dsdl/svrl">
        <xsl:template match="/"><v:schematron-output><v:active-pattern/>
        <v:successful-report test="true()" location="/" id="ok"><v:text><xsl:value-of select="name(/*/*[1])"/></v:text></v:successful-report>
        </v:schematron-output></xsl:template></xsl:stylesheet>`)},
	}
	cfg := Config{Definition: &d, Repository: "embedded:///", Resolve: FromFS(files, "unused").Resolve}
	v := loadTest(t, cfg)
	input := []byte(`<s:simple xmlns:s="http://validator.kosit.de/test-sample"><s:content/></s:simple>`)
	for range 4 {
		r := v.Check("test.xml", input)
		if !r.IsAcceptable() || len(r.Schematron) != 2 || r.Schematron[0].Text != "s:content" || r.Schematron[1].Failed {
			t.Fatalf("unexpected result: %v %s", r.ProcessingErrors, r.Report)
		}
	}
}

func repositoryInputs(b testing.TB) (*Validator, []Input) {
	b.Helper()
	config, dir := os.Getenv("KOSIT_SCENARIOS"), os.Getenv("KOSIT_INPUTS")
	if config == "" || dir == "" {
		b.Skip("set KOSIT_SCENARIOS and KOSIT_INPUTS")
	}
	v := loadTest(b, Config{Scenarios: config, Repository: os.Getenv("KOSIT_REPOSITORY")})
	var inputs []Input
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.EqualFold(filepath.Ext(path), ".xml") {
			return nil
		}
		in, err := ReadFile(path)
		if err != nil {
			return err
		}
		inputs = append(inputs, in)
		return nil
	})
	if err != nil || len(inputs) == 0 {
		b.Fatalf("loading documents: %d found, error %v", len(inputs), err)
	}
	return v, inputs
}

// TestRepositoryBatch exercises shared schemas and stylesheets with real
// documents under the race detector. Each validation must produce a report,
// including documents that are deliberately rejected.
func TestRepositoryBatch(t *testing.T) {
	v, inputs := repositoryInputs(t)
	for len(inputs) > 0 {
		n := min(8, len(inputs))
		batch := inputs[:n]
		for i, r := range v.CheckBatch(batch) {
			if r.Name != batch[i].Name || len(r.Report) == 0 || len(r.ReportInput) == 0 {
				t.Errorf("missing or misplaced result for %q: %v", batch[i].Name, r.ProcessingErrors)
			}
		}
		inputs = inputs[n:]
	}
}

// BenchmarkRepository profiles a real deployment using its own scenarios
// and documents. The files are read once, outside the timed section.
func BenchmarkRepository(b *testing.B) {
	v, inputs := repositoryInputs(b)
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		r := v.CheckInput(inputs[i%len(inputs)])
		if !r.IsProcessingSuccessful() {
			b.Fatal(r.ProcessingErrors)
		}
		i++
	}
}
